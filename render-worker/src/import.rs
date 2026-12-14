use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};

use handwrite_sim::core::models::TextRegion;
use handwrite_sim_api::params::UiRegion;
use serde::Deserialize;
use serde_json::{json, Value};
use tracing::{info, warn};

use crate::protocol::{self, ProtocolError, VolumeJob};
use crate::JobFailure;

#[derive(Debug, Clone, Deserialize)]
pub struct ImportJob {
    pub job_id: String,
    #[allow(dead_code)]
    pub product_id: String,
    #[allow(dead_code)]
    pub attempt: i32,
    pub input_url: String,
    pub input_kind: String,
    pub extract_regions: bool,
    pub dpi: u32,
    pub max_pages: usize,
    pub page_upload_urls: Vec<String>,
    #[serde(default)]
    pub page_object_keys: Vec<String>,
}

pub enum Outcome {
    Succeeded(Value),
    Failed(JobFailure),
}

#[allow(async_fn_in_trait)]
pub trait StorageIo {
    async fn download(&self, url: &str) -> Result<Vec<u8>, String>;
    async fn upload(&self, url: &str, bytes: Vec<u8>) -> Result<(), String>;
}

pub struct HttpIo {
    client: reqwest::Client,
}

impl HttpIo {
    pub fn new(client: reqwest::Client) -> Self {
        Self { client }
    }
}

impl StorageIo for HttpIo {
    async fn download(&self, url: &str) -> Result<Vec<u8>, String> {
        let response = self
            .client
            .get(url)
            .send()
            .await
            .and_then(|r| r.error_for_status())
            .map_err(|e| e.to_string())?;
        let bytes = response.bytes().await.map_err(|e| e.to_string())?;
        Ok(bytes.to_vec())
    }

    async fn upload(&self, url: &str, bytes: Vec<u8>) -> Result<(), String> {
        self.client
            .put(url)
            .header("Content-Type", "image/png")
            .body(bytes)
            .send()
            .await
            .and_then(|r| r.error_for_status())
            .map(|_| ())
            .map_err(|e| e.to_string())
    }
}

pub async fn process(
    io: &impl StorageIo,
    work_root: &Path,
    job: &ImportJob,
    timeout: Duration,
    stage: &(dyn Fn(&str) + Send + Sync),
) -> Outcome {
    info!(job_id = %job.job_id, kind = %job.input_kind, "import job received");
    let dir = protocol::job_dir(work_root, &job.job_id);
    let result = process_inner(io, &dir, job, timeout, stage).await;
    if let Err(err) = protocol::remove_job_dir(&dir) {
        warn!(job_id = %job.job_id, error = %err, "cleanup import dir failed");
    }
    result
}

async fn process_inner(
    io: &impl StorageIo,
    dir: &Path,
    job: &ImportJob,
    timeout: Duration,
    stage: &(dyn Fn(&str) + Send + Sync),
) -> Outcome {
    let input = match io.download(&job.input_url).await {
        Ok(v) => v,
        Err(err) => {
            return Outcome::Failed(JobFailure::new(
                "CONVERT_FAILED",
                format!("download input: {err}"),
            ))
        }
    };
    if job.input_kind == "docx" {
        stage("converting");
    }
    if let Err(err) = std::fs::create_dir_all(dir) {
        return Outcome::Failed(JobFailure::new(
            "CONVERT_FAILED",
            format!("create work dir: {err}"),
        ));
    }
    let ext = if job.input_kind == "docx" {
        "docx"
    } else {
        "pdf"
    };
    let input_path = dir.join(format!("input.{ext}"));
    if let Err(err) = std::fs::write(&input_path, input) {
        return Outcome::Failed(JobFailure::new(
            "CONVERT_FAILED",
            format!("write input: {err}"),
        ));
    }
    let volume_job = VolumeJob {
        job_id: job.job_id.clone(),
        input_kind: job.input_kind.clone(),
        extract_regions: job.extract_regions,
        dpi: job.dpi,
        max_pages: job.max_pages,
    };
    if let Err(err) = protocol::write_job(dir, &volume_job) {
        return Outcome::Failed(JobFailure::new(
            "CONVERT_FAILED",
            format!("write job.json: {err}"),
        ));
    }

    let result = match wait_result(dir, timeout, stage).await {
        Ok(r) => r,
        Err(failure) => return Outcome::Failed(failure),
    };
    if result.status != "ok" {
        return Outcome::Failed(JobFailure::new(
            result.error_code.as_deref().unwrap_or("CONVERT_FAILED"),
            result
                .error_message
                .unwrap_or_else(|| "rasterizer failed".into()),
        ));
    }
    if result.pages.is_empty() {
        return Outcome::Failed(JobFailure::new("CONVERT_FAILED", "no pages produced"));
    }
    if result.pages.len() > job.max_pages {
        return Outcome::Failed(JobFailure::new(
            "TOO_MANY_PAGES",
            format!(
                "pages {} exceed limit {}",
                result.pages.len(),
                job.max_pages
            ),
        ));
    }
    if job.page_upload_urls.len() < result.pages.len() {
        return Outcome::Failed(JobFailure::new(
            "CONVERT_FAILED",
            "not enough page upload urls",
        ));
    }

    let mut uploaded = Vec::with_capacity(result.pages.len());
    for (index, page) in result.pages.iter().enumerate() {
        if !safe_relative(&page.file) {
            return Outcome::Failed(JobFailure::new(
                "CONVERT_FAILED",
                format!("unsafe page path: {}", page.file),
            ));
        }
        let bytes = match std::fs::read(dir.join(&page.file)) {
            Ok(v) => v,
            Err(err) => {
                return Outcome::Failed(JobFailure::new(
                    "CONVERT_FAILED",
                    format!("read page {}: {err}", page.file),
                ))
            }
        };
        if let Err(err) = io.upload(&job.page_upload_urls[index], bytes).await {
            return Outcome::Failed(JobFailure::new(
                "CONVERT_FAILED",
                format!("upload page {}: {err}", index),
            ));
        }
        let key = job.page_object_keys.get(index).cloned().unwrap_or_default();
        uploaded.push(json!({
            "object_key": key,
            "width": page.width,
            "height": page.height,
        }));
    }

    let regions = convert_regions(&result.regions);
    Outcome::Succeeded(json!({
        "job_id": job.job_id,
        "status": "succeeded",
        "pages": uploaded,
        "regions": regions,
        "omml_count": result.omml_count,
    }))
}

async fn wait_result(
    dir: &Path,
    timeout: Duration,
    stage: &(dyn Fn(&str) + Send + Sync),
) -> Result<protocol::VolumeResult, JobFailure> {
    let deadline = Instant::now() + timeout;
    let mut last_stage: Option<String> = None;
    loop {
        match protocol::read_result(dir) {
            Ok(result) => return Ok(result),
            Err(ProtocolError::NotReady) => {}
            Err(err) => {
                return Err(JobFailure::new("CONVERT_FAILED", err.to_string()));
            }
        }
        if let Some(current) = protocol::read_stage(dir) {
            if last_stage.as_deref() != Some(current.as_str()) {
                stage(&current);
                last_stage = Some(current);
            }
        }
        if Instant::now() >= deadline {
            return Err(JobFailure::new(
                "CONVERT_TIMEOUT",
                "rasterizer did not finish in time",
            ));
        }
        tokio::time::sleep(Duration::from_millis(250)).await;
    }
}

fn convert_regions(raw: &Value) -> Value {
    match serde_json::from_value::<Vec<TextRegion>>(raw.clone()) {
        Ok(regions) => {
            let ui: Vec<UiRegion> = regions.iter().map(UiRegion::from).collect();
            serde_json::to_value(ui).unwrap_or(Value::Array(Vec::new()))
        }
        Err(_) => raw.clone(),
    }
}

fn safe_relative(file: &str) -> bool {
    let path = PathBuf::from(file);
    !path.is_absolute()
        && !path
            .components()
            .any(|c| matches!(c, std::path::Component::ParentDir))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Mutex;

    #[derive(Default)]
    struct FakeIo {
        input: Vec<u8>,
        uploads: Mutex<Vec<String>>,
    }

    impl StorageIo for FakeIo {
        async fn download(&self, _url: &str) -> Result<Vec<u8>, String> {
            Ok(self.input.clone())
        }

        async fn upload(&self, url: &str, _bytes: Vec<u8>) -> Result<(), String> {
            self.uploads.lock().unwrap().push(url.to_string());
            Ok(())
        }
    }

    fn job(urls: usize) -> ImportJob {
        ImportJob {
            job_id: "imp-test".into(),
            product_id: "p".into(),
            attempt: 0,
            input_url: "https://s3/input".into(),
            input_kind: "pdf".into(),
            extract_regions: false,
            dpi: 200,
            max_pages: 100,
            page_upload_urls: (0..urls).map(|i| format!("https://s3/page-{i}")).collect(),
            page_object_keys: (0..urls).map(|i| format!("pages/{i}.png")).collect(),
        }
    }

    fn png() -> Vec<u8> {
        let mut buf = Vec::new();
        let img = image::RgbaImage::from_pixel(4, 4, image::Rgba([0, 0, 0, 255]));
        image::DynamicImage::ImageRgba8(img)
            .write_to(&mut std::io::Cursor::new(&mut buf), image::ImageFormat::Png)
            .unwrap();
        buf
    }

    async fn fake_rasterizer(dir: PathBuf, pages: usize) {
        loop {
            if dir.join("job.json").exists() {
                break;
            }
            tokio::time::sleep(Duration::from_millis(10)).await;
        }
        std::fs::create_dir_all(dir.join("pages")).unwrap();
        let mut list = Vec::new();
        for index in 0..pages {
            let name = format!("pages/{index}.png");
            std::fs::write(dir.join(&name), png()).unwrap();
            list.push(json!({ "file": name, "width": 4, "height": 4 }));
        }
        let result = protocol::VolumeResult {
            status: "ok".into(),
            pages: serde_json::from_value(Value::Array(list)).unwrap(),
            regions: json!([{ "x": 1, "y": 2, "w": 3, "h": 4, "text": "hello", "roleId": 0 }]),
            omml_count: 0,
            error_code: None,
            error_message: None,
        };
        protocol::write_result(&dir, &result).unwrap();
    }

    #[tokio::test]
    async fn success_uploads_each_page_and_cleans_up() {
        let tmp = tempfile::tempdir().unwrap();
        let root = tmp.path().to_path_buf();
        let mut io = FakeIo::default();
        io.input = b"%PDF-1.4".to_vec();
        let job = job(3);
        let dir = protocol::job_dir(&root, &job.job_id);
        let spawned = dir.clone();
        let producer = tokio::spawn(async move { fake_rasterizer(spawned, 3).await });

        let outcome = process(&io, &root, &job, Duration::from_secs(5), &|_| {}).await;
        producer.await.unwrap();
        assert!(!dir.exists());
        assert_eq!(io.uploads.lock().unwrap().len(), 3);
        match outcome {
            Outcome::Succeeded(value) => {
                assert_eq!(value["status"], "succeeded");
                assert_eq!(value["pages"].as_array().unwrap().len(), 3);
                assert_eq!(value["pages"][0]["object_key"], "pages/0.png");
                assert_eq!(value["regions"][0]["text"], "hello");
            }
            Outcome::Failed(f) => panic!("unexpected failure: {f}"),
        }
    }

    #[tokio::test]
    async fn timeout_fails_and_removes_dir() {
        let tmp = tempfile::tempdir().unwrap();
        let io = FakeIo::default();
        let job = job(1);
        let dir = protocol::job_dir(tmp.path(), &job.job_id);
        let outcome = process(&io, tmp.path(), &job, Duration::from_millis(50), &|_| {}).await;
        assert!(!dir.exists());
        match outcome {
            Outcome::Failed(f) => assert_eq!(f.code, "CONVERT_TIMEOUT"),
            Outcome::Succeeded(_) => panic!("expected timeout"),
        }
    }

    #[tokio::test]
    async fn rasterizer_error_is_passed_through() {
        let tmp = tempfile::tempdir().unwrap();
        let root = tmp.path().to_path_buf();
        let io = FakeIo::default();
        let job = job(1);
        let dir = protocol::job_dir(&root, &job.job_id);
        let spawned = dir.clone();
        let producer = tokio::spawn(async move {
            while !spawned.join("job.json").exists() {
                tokio::time::sleep(Duration::from_millis(10)).await;
            }
            let result = protocol::VolumeResult {
                status: "error".into(),
                pages: Vec::new(),
                regions: Value::Null,
                omml_count: 0,
                error_code: Some("CONVERT_FAILED".into()),
                error_message: Some("corrupt pdf".into()),
            };
            protocol::write_result(&spawned, &result).unwrap();
        });
        let outcome = process(&io, &root, &job, Duration::from_secs(5), &|_| {}).await;
        producer.await.unwrap();
        match outcome {
            Outcome::Failed(f) => {
                assert_eq!(f.code, "CONVERT_FAILED");
                assert!(f.message.contains("corrupt pdf"));
            }
            Outcome::Succeeded(_) => panic!("expected failure"),
        }
    }

    #[test]
    fn rejects_unsafe_page_paths() {
        assert!(safe_relative("pages/0.png"));
        assert!(!safe_relative("../secret"));
        assert!(!safe_relative("/etc/passwd"));
    }
}
