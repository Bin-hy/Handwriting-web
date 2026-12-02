use std::path::PathBuf;
use std::sync::Arc;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use anyhow::{anyhow, Context, Result};
use handwrite_sim::core::engine::export_pdf_with_warnings;
use handwrite_sim::core::models::HandwritingParams;
use redis::AsyncCommands;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use sha2::{Digest, Sha256};
use tokio::sync::Semaphore;
use tracing::{error, info, warn};

#[derive(Debug, Clone)]
struct Config {
    redis_url: String,
    job_stream: String,
    result_stream: String,
    group: String,
    consumer: String,
    concurrency: usize,
}

impl Config {
    fn from_env() -> Self {
        let hostname = hostname();
        let consumer = std::env::var("WORKER_NAME")
            .unwrap_or_else(|_| format!("{}-{}", hostname, std::process::id()));
        Self {
            redis_url: std::env::var("REDIS_URL")
                .unwrap_or_else(|_| "redis://127.0.0.1:6379".into()),
            job_stream: std::env::var("RENDER_JOB_STREAM")
                .unwrap_or_else(|_| "render:jobs".into()),
            result_stream: std::env::var("RENDER_RESULT_STREAM")
                .unwrap_or_else(|_| "render:results".into()),
            group: std::env::var("RENDER_CONSUMER_GROUP")
                .unwrap_or_else(|_| "render-workers".into()),
            consumer,
            concurrency: std::env::var("WORKER_CONCURRENCY")
                .ok()
                .and_then(|v| v.parse().ok())
                .unwrap_or(2),
        }
    }
}

#[derive(Debug, Deserialize)]
struct RenderAsset {
    kind: String,
    object_key: String,
    url: String,
    sha256: String,
}

#[derive(Debug, Deserialize)]
struct RenderJob {
    job_id: String,
    #[allow(dead_code)]
    product_id: String,
    seed: u64,
    pages: usize,
    attempt: i32,
    assets: Vec<RenderAsset>,
    params: Value,
    pdf_object_key: String,
    pdf_upload_url: String,
}

#[derive(Debug, Serialize)]
struct RenderResult {
    job_id: String,
    status: String,
    pdf_object_key: String,
    pdf_size_bytes: i64,
    worker_id: String,
    elapsed_ms: i64,
    error_code: String,
    error_message: String,
}

#[tokio::main]
async fn main() -> Result<()> {
    tracing_subscriber::fmt()
        .with_env_filter(
            tracing_subscriber::EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| "render_worker=info".into()),
        )
        .init();

    let cfg = Config::from_env();
    info!(
        stream = %cfg.job_stream,
        group = %cfg.group,
        consumer = %cfg.consumer,
        concurrency = cfg.concurrency,
        "render worker starting"
    );

    let client = redis::Client::open(cfg.redis_url.clone())?;
    let mut conn = client.get_multiplexed_async_connection().await?;
    let _: redis::Value = redis::cmd("XGROUP")
        .arg("CREATE")
        .arg(&cfg.job_stream)
        .arg(&cfg.group)
        .arg("0")
        .arg("MKSTREAM")
        .query_async(&mut conn)
        .await
        .unwrap_or(redis::Value::Nil);

    let semaphore = Arc::new(Semaphore::new(cfg.concurrency));
    let cfg = Arc::new(cfg);

    let heartbeat_client = client.clone();
    let heartbeat_cfg = cfg.clone();
    tokio::spawn(async move {
        loop {
            if let Err(err) = publish_heartbeat(&heartbeat_client, &heartbeat_cfg).await {
                warn!(error = %err, "publish heartbeat failed");
            }
            tokio::time::sleep(Duration::from_secs(15)).await;
        }
    });

    loop {
        let messages = match read_batch(&mut conn, &cfg).await {
            Ok(m) => m,
            Err(err) => {
                warn!(error = %err, "read render jobs failed");
                tokio::time::sleep(Duration::from_secs(1)).await;
                continue;
            }
        };
        for (message_id, payload) in messages {
            let permit = semaphore.clone().acquire_owned().await?;
            let cfg = cfg.clone();
            let client = client.clone();
            tokio::spawn(async move {
                let _permit = permit;
                let job: RenderJob = match serde_json::from_str(&payload) {
                    Ok(j) => j,
                    Err(err) => {
                        error!(message_id = %message_id, error = %err, "invalid render job json");
                        return;
                    }
                };
                let job_id = job.job_id.clone();
                let pdf_key = job.pdf_object_key.clone();
                let started = Instant::now();
                let result = process_job(&client, &cfg, job).await;
                let elapsed = started.elapsed().as_millis() as i64;
                let failed = result.as_ref().err().map(|e| e.to_string());
                let output = match result {
                    Ok(size) => RenderResult {
                        job_id: job_id.clone(),
                        status: "succeeded".into(),
                        pdf_object_key: pdf_key.clone(),
                        pdf_size_bytes: size,
                        worker_id: cfg.consumer.clone(),
                        elapsed_ms: elapsed,
                        error_code: String::new(),
                        error_message: String::new(),
                    },
                    Err(err) => RenderResult {
                        job_id: job_id.clone(),
                        status: "failed".into(),
                        pdf_object_key: String::new(),
                        pdf_size_bytes: 0,
                        worker_id: cfg.consumer.clone(),
                        elapsed_ms: elapsed,
                        error_code: "RENDER_FAILED".into(),
                        error_message: err.to_string(),
                    },
                };
                if let Err(err) = publish_result(&client, &cfg, &output, &job_id).await {
                    error!(job_id = %job_id, error = %err, "publish result failed; leaving message pending");
                    return;
                }
                let mut conn = match client.get_multiplexed_async_connection().await {
                    Ok(c) => c,
                    Err(err) => {
                        error!(job_id = %job_id, error = %err, "redis connection for ack failed");
                        return;
                    }
                };
                let _: redis::Value = redis::cmd("XACK")
                    .arg(&cfg.job_stream)
                    .arg(&cfg.group)
                    .arg(&message_id)
                    .query_async(&mut conn)
                    .await
                    .unwrap_or(redis::Value::Nil);
                if let Some(err) = failed {
                    warn!(job_id = %job_id, error = %err, "render job failed");
                } else {
                    info!(job_id = %job_id, elapsed_ms = elapsed, "render job succeeded");
                }
            });
        }
    }
}

async fn read_batch(conn: &mut redis::aio::MultiplexedConnection, cfg: &Config) -> Result<Vec<(String, String)>> {
    let value: redis::Value = redis::cmd("XREADGROUP")
        .arg("GROUP")
        .arg(&cfg.group)
        .arg(&cfg.consumer)
        .arg("COUNT")
        .arg(10)
        .arg("BLOCK")
        .arg(5000)
        .arg("STREAMS")
        .arg(&cfg.job_stream)
        .arg(">")
        .query_async(conn)
        .await?;
    Ok(parse_stream_messages(value))
}

async fn process_job(client: &redis::Client, cfg: &Config, job: RenderJob) -> Result<i64> {
    info!(job_id = %job.job_id, pages = job.pages, attempt = job.attempt, "render job received");
    let _ = publish_rendering(client, cfg, &job.job_id).await;
    let temp = tempfile::tempdir().context("create temp dir")?;
    let http = reqwest::Client::builder()
        .timeout(Duration::from_secs(120))
        .build()?;

    let mut fonts: Vec<PathBuf> = Vec::new();
    let mut backgrounds: Vec<PathBuf> = Vec::new();
    for (index, asset) in job.assets.iter().enumerate() {
        let bytes = http
            .get(&asset.url)
            .send()
            .await
            .with_context(|| format!("download asset {}", asset.object_key))?
            .error_for_status()
            .with_context(|| format!("download asset status {}", asset.object_key))?
            .bytes()
            .await?;
        let digest = hex::encode(Sha256::digest(&bytes));
        if !asset.sha256.is_empty() && digest != asset.sha256.to_lowercase() {
            return Err(anyhow!("asset checksum mismatch: {}", asset.object_key));
        }
        let name = asset
            .object_key
            .rsplit('/')
            .next()
            .filter(|v| !v.is_empty())
            .map(|v| v.to_string())
            .unwrap_or_else(|| format!("asset-{index}"));
        let path = temp.path().join(format!("{index}-{name}"));
        tokio::fs::write(&path, &bytes).await?;
        if asset.kind == "font" {
            fonts.push(path);
        } else {
            backgrounds.push(path);
        }
    }

    let mut params: HandwritingParams =
        serde_json::from_value(job.params.clone()).context("parse HandwritingParams")?;
    if let Some(font) = fonts.first() {
        params.font_path = font.to_string_lossy().into_owned();
    }
    if let Some(first) = backgrounds.first() {
        params.background_path = first.to_string_lossy().into_owned();
        params.background_pages = backgrounds
            .iter()
            .skip(1)
            .map(|p| p.to_string_lossy().into_owned())
            .collect();
    }

    let out_path = temp.path().join("output.pdf");
    let warnings = export_pdf_with_warnings(&params, &out_path, job.seed)
        .map_err(|e| anyhow!("render pdf: {e}"))?;
    if !warnings.is_empty() {
        warn!(job_id = %job.job_id, warnings = warnings.len(), "math warnings");
    }
    let pdf = tokio::fs::read(&out_path).await?;
    let size = pdf.len() as i64;
    http.put(&job.pdf_upload_url)
        .header("Content-Type", "application/pdf")
        .body(pdf)
        .send()
        .await
        .context("upload pdf")?
        .error_for_status()
        .context("upload pdf status")?;

    Ok(size)
}

async fn publish_heartbeat(client: &redis::Client, cfg: &Config) -> Result<()> {
    let mut conn = client.get_multiplexed_async_connection().await?;
    let ts = SystemTime::now().duration_since(UNIX_EPOCH)?.as_secs();
    let key = format!("worker:heartbeat:{}", cfg.consumer);
    let _: redis::Value = redis::cmd("SET")
        .arg(key)
        .arg(ts)
        .arg("EX")
        .arg(60)
        .query_async(&mut conn)
        .await?;
    Ok(())
}

async fn publish_rendering(client: &redis::Client, cfg: &Config, job_id: &str) -> Result<()> {    let result = serde_json::json!({
        "job_id": job_id,
        "status": "rendering",
        "worker_id": cfg.consumer,
    });
    let mut conn = client.get_multiplexed_async_connection().await?;
    let _: redis::Value = conn
        .xadd(&cfg.result_stream, "*", &[("data", result.to_string())])
        .await?;
    Ok(())
}

async fn publish_result(client: &redis::Client, cfg: &Config, result: &RenderResult, job_id: &str) -> Result<()> {
    let _ = job_id;
    let mut conn = client.get_multiplexed_async_connection().await?;
    let _: redis::Value = conn
        .xadd(&cfg.result_stream, "*", &[("data", serde_json::to_string(result)?)])
        .await?;
    Ok(())
}

fn parse_stream_messages(value: redis::Value) -> Vec<(String, String)> {
    let mut out = Vec::new();
    let redis::Value::Array(streams) = value else {
        return out;
    };
    for stream in streams {
        let redis::Value::Array(parts) = stream else { continue };
        if parts.len() != 2 {
            continue;
        }
        let redis::Value::Array(messages) = &parts[1] else { continue };
        for message in messages {
            let redis::Value::Array(fields) = message else { continue };
            if fields.len() != 2 {
                continue;
            }
            let id = as_string(&fields[0]);
            let redis::Value::Array(kv) = &fields[1] else { continue };
            let mut data = None;
            let mut i = 0;
            while i + 1 < kv.len() {
                if as_string(&kv[i]) == "data" {
                    data = Some(as_string(&kv[i + 1]));
                }
                i += 2;
            }
            if let Some(payload) = data {
                out.push((id, payload));
            }
        }
    }
    out
}

fn as_string(value: &redis::Value) -> String {
    redis::from_redis_value::<String>(value).unwrap_or_default()
}

fn hostname() -> String {
    std::env::var("HOSTNAME")
        .or_else(|_| std::env::var("COMPUTERNAME"))
        .unwrap_or_else(|_| "worker".into())
}
