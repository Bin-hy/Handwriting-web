use std::time::{Duration, SystemTime, UNIX_EPOCH};

use anyhow::Result;
use redis::AsyncCommands;
use serde::Serialize;
use tracing::warn;

pub mod assets;
pub mod import;
pub mod protocol;
pub mod render;
pub mod ui_params;

#[derive(Debug, Clone)]
pub struct StreamConfig {
    pub redis_url: String,
    pub stream: String,
    pub result_stream: String,
    pub group: String,
    pub consumer: String,
    pub concurrency: usize,
}

impl StreamConfig {
    pub fn render_from_env() -> Self {
        let consumer = consumer_name();
        Self {
            redis_url: std::env::var("REDIS_URL")
                .unwrap_or_else(|_| "redis://127.0.0.1:6379".into()),
            stream: std::env::var("RENDER_JOB_STREAM").unwrap_or_else(|_| "render:jobs".into()),
            result_stream: std::env::var("RENDER_RESULT_STREAM")
                .unwrap_or_else(|_| "render:results".into()),
            group: std::env::var("RENDER_CONSUMER_GROUP")
                .unwrap_or_else(|_| "render-workers".into()),
            consumer,
            concurrency: env_usize("WORKER_CONCURRENCY", 2),
        }
    }

    pub fn import_from_env() -> Self {
        let consumer = format!("{}-import", consumer_name());
        Self {
            redis_url: std::env::var("REDIS_URL")
                .unwrap_or_else(|_| "redis://127.0.0.1:6379".into()),
            stream: std::env::var("IMPORT_JOB_STREAM").unwrap_or_else(|_| "import:jobs".into()),
            result_stream: std::env::var("IMPORT_RESULT_STREAM")
                .unwrap_or_else(|_| "import:results".into()),
            group: std::env::var("IMPORT_CONSUMER_GROUP")
                .unwrap_or_else(|_| "import-workers".into()),
            consumer,
            concurrency: env_usize("IMPORT_CONCURRENCY", 1),
        }
    }
}

pub async fn ensure_group(client: &redis::Client, cfg: &StreamConfig) -> Result<()> {
    let mut conn = client.get_multiplexed_async_connection().await?;
    let _: redis::Value = redis::cmd("XGROUP")
        .arg("CREATE")
        .arg(&cfg.stream)
        .arg(&cfg.group)
        .arg("0")
        .arg("MKSTREAM")
        .query_async(&mut conn)
        .await
        .unwrap_or(redis::Value::Nil);
    Ok(())
}

pub async fn read_batch(
    conn: &mut redis::aio::MultiplexedConnection,
    cfg: &StreamConfig,
) -> Result<Vec<(String, String)>> {
    let value: redis::Value = redis::cmd("XREADGROUP")
        .arg("GROUP")
        .arg(&cfg.group)
        .arg(&cfg.consumer)
        .arg("COUNT")
        .arg(10)
        .arg("BLOCK")
        .arg(5000)
        .arg("STREAMS")
        .arg(&cfg.stream)
        .arg(">")
        .query_async(conn)
        .await?;
    Ok(parse_stream_messages(value))
}

pub async fn ack(client: &redis::Client, cfg: &StreamConfig, message_id: &str) -> Result<()> {
    let mut conn = client.get_multiplexed_async_connection().await?;
    let _: redis::Value = redis::cmd("XACK")
        .arg(&cfg.stream)
        .arg(&cfg.group)
        .arg(message_id)
        .query_async(&mut conn)
        .await
        .unwrap_or(redis::Value::Nil);
    Ok(())
}

pub async fn publish_json<T: Serialize>(
    client: &redis::Client,
    stream: &str,
    value: &T,
) -> Result<()> {
    let mut conn = client.get_multiplexed_async_connection().await?;
    let _: redis::Value = conn
        .xadd(stream, "*", &[("data", serde_json::to_string(value)?)])
        .await?;
    Ok(())
}

pub async fn publish_stage(
    client: &redis::Client,
    cfg: &StreamConfig,
    job_id: &str,
    stage: &str,
) -> Result<()> {
    let value = serde_json::json!({
        "job_id": job_id,
        "event": "stage",
        "stage": stage,
    });
    publish_json(client, &cfg.result_stream, &value).await
}

pub async fn publish_heartbeat(client: &redis::Client, consumer: &str) -> Result<()> {
    let mut conn = client.get_multiplexed_async_connection().await?;
    let ts = SystemTime::now().duration_since(UNIX_EPOCH)?.as_secs();
    let key = format!("worker:heartbeat:{consumer}");
    let _: redis::Value = redis::cmd("SET")
        .arg(key)
        .arg(ts)
        .arg("EX")
        .arg(60)
        .query_async(&mut conn)
        .await?;
    Ok(())
}

pub fn spawn_heartbeat(client: redis::Client, consumer: String) {
    tokio::spawn(async move {
        loop {
            if let Err(err) = publish_heartbeat(&client, &consumer).await {
                warn!(error = %err, "publish heartbeat failed");
            }
            tokio::time::sleep(Duration::from_secs(15)).await;
        }
    });
}

pub fn http_client(timeout: Duration) -> Result<reqwest::Client> {
    Ok(reqwest::Client::builder().timeout(timeout).build()?)
}

pub fn env_usize(name: &str, default: usize) -> usize {
    std::env::var(name)
        .ok()
        .and_then(|v| v.parse().ok())
        .unwrap_or(default)
}

pub fn env_u64(name: &str, default: u64) -> u64 {
    std::env::var(name)
        .ok()
        .and_then(|v| v.parse().ok())
        .unwrap_or(default)
}

fn consumer_name() -> String {
    std::env::var("WORKER_NAME")
        .unwrap_or_else(|_| format!("{}-{}", hostname(), std::process::id()))
}

fn hostname() -> String {
    std::env::var("HOSTNAME")
        .or_else(|_| std::env::var("COMPUTERNAME"))
        .unwrap_or_else(|_| "worker".into())
}

fn parse_stream_messages(value: redis::Value) -> Vec<(String, String)> {
    let mut out = Vec::new();
    let redis::Value::Array(streams) = value else {
        return out;
    };
    for stream in streams {
        let redis::Value::Array(parts) = stream else {
            continue;
        };
        if parts.len() != 2 {
            continue;
        }
        let redis::Value::Array(messages) = &parts[1] else {
            continue;
        };
        for message in messages {
            let redis::Value::Array(fields) = message else {
                continue;
            };
            if fields.len() != 2 {
                continue;
            }
            let id = as_string(&fields[0]);
            let redis::Value::Array(kv) = &fields[1] else {
                continue;
            };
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

#[derive(Debug, Clone)]
pub struct JobFailure {
    pub code: String,
    pub message: String,
}

impl JobFailure {
    pub fn new(code: &str, message: impl Into<String>) -> Self {
        Self {
            code: code.to_string(),
            message: message.into(),
        }
    }

    pub fn render(err: impl std::fmt::Display) -> Self {
        Self::new("RENDER_FAILED", err.to_string())
    }
}

impl std::fmt::Display for JobFailure {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{}: {}", self.code, self.message)
    }
}

impl std::error::Error for JobFailure {}
