use std::sync::Arc;
use std::time::{Duration, Instant};

use anyhow::Result;
use render_worker::render::{self, RenderJob};
use render_worker::{
    ack, ensure_group, publish_json, read_batch, spawn_heartbeat, StreamConfig,
};
use serde::Serialize;
use tokio::sync::Semaphore;
use tracing::{error, info, warn};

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

    let render_cfg = Arc::new(StreamConfig::render_from_env());
    info!(
        render_stream = %render_cfg.stream,
        consumer = %render_cfg.consumer,
        "render worker starting"
    );

    let client = redis::Client::open(render_cfg.redis_url.clone())?;
    spawn_heartbeat(client.clone(), render_cfg.consumer.clone());
    run_render(client, render_cfg).await
}

async fn run_render(client: redis::Client, cfg: Arc<StreamConfig>) -> Result<()> {
    ensure_group(&client, &cfg).await?;
    let mut conn = client.get_multiplexed_async_connection().await?;
    let semaphore = Arc::new(Semaphore::new(cfg.concurrency));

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
                let object_key = job.pdf_object_key.clone();
                let started = Instant::now();
                render::log_attempt(job.attempt);
                let result = render::process_job(job).await;
                let elapsed = started.elapsed().as_millis() as i64;
                let output = match result {
                    Ok(size) => RenderResult {
                        job_id: job_id.clone(),
                        status: "succeeded".into(),
                        pdf_object_key: object_key,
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
                        error_code: err.code.clone(),
                        error_message: err.message.clone(),
                    },
                };
                if let Err(err) = publish_json(&client, &cfg.result_stream, &output).await {
                    error!(job_id = %job_id, error = %err, "publish render result failed; leaving message pending");
                    return;
                }
                if let Err(err) = ack(&client, &cfg, &message_id).await {
                    error!(job_id = %job_id, error = %err, "ack render job failed");
                    return;
                }
                if output.status == "succeeded" {
                    info!(job_id = %job_id, elapsed_ms = elapsed, "render job succeeded");
                } else {
                    warn!(job_id = %job_id, error = %output.error_message, "render job failed");
                }
            });
        }
    }
}
