use std::io::Write;
use std::path::{Path, PathBuf};

use handwrite_sim::core::engine::{export as export_images, export_pdf};
use handwrite_sim::core::models::HandwritingParams;
use handwrite_sim_api::params::UiParams;
use serde::Deserialize;
use serde_json::Value;
use tracing::{info, warn};

use crate::assets::{self, RenderAsset};
use crate::{http_client, JobFailure};

#[derive(Debug, Deserialize)]
pub struct RenderJob {
    pub job_id: String,
    #[allow(dead_code)]
    pub product_id: String,
    pub seed: u64,
    pub pages: usize,
    pub attempt: i32,
    #[serde(default)]
    pub assets: Vec<RenderAsset>,
    pub params: Value,
    #[serde(default)]
    pub format: String,
    #[serde(default)]
    pub params_format: String,
    pub pdf_object_key: String,
    pub pdf_upload_url: String,
}

pub fn format_of(job: &RenderJob) -> &str {
    if job.format.is_empty() {
        "pdf"
    } else {
        &job.format
    }
}

pub fn params_format_of(job: &RenderJob) -> &str {
    if job.params_format.is_empty() {
        "handwriting"
    } else {
        &job.params_format
    }
}

pub async fn process_job(job: RenderJob) -> Result<i64, JobFailure> {
    info!(job_id = %job.job_id, pages = job.pages, attempt = job.attempt, "render job received");
    let temp = tempfile::tempdir().map_err(JobFailure::render)?;
    let http = http_client(std::time::Duration::from_secs(120)).map_err(JobFailure::render)?;
    let downloaded = assets::download(&http, temp.path(), &job.assets).await?;

    let mut raw = job.params.clone();
    assets::rewrite_asset_paths(&mut raw, &downloaded.uri_map)?;
    if downloaded.uri_map.is_empty() {
        let camel = params_format_of(&job) == "ui";
        let (font, bg, pages) = if camel {
            ("fontPath", "backgroundPath", "backgroundPages")
        } else {
            ("font_path", "background_path", "background_pages")
        };
        assets::apply_legacy_paths(&mut raw, font, bg, pages, &downloaded);
    }

    let params = build_params(raw, params_format_of(&job))?;
    let format = format_of(&job);
    let out_path = temp.path().join(if format == "png_zip" {
        "output.zip"
    } else {
        "output.pdf"
    });
    match format {
        "pdf" => render_pdf(&params, &out_path, job.seed)?,
        "png_zip" => render_png_zip(&params, &out_path, job.seed, temp.path())?,
        other => {
            return Err(JobFailure::new(
                "INVALID_FORMAT",
                format!("unsupported export format: {other}"),
            ))
        }
    }

    let bytes = tokio::fs::read(&out_path)
        .await
        .map_err(|e| JobFailure::render(format!("read output: {e}")))?;
    let size = bytes.len() as i64;
    let content_type = if format == "png_zip" {
        "application/zip"
    } else {
        "application/pdf"
    };
    http.put(&job.pdf_upload_url)
        .header("Content-Type", content_type)
        .body(bytes)
        .send()
        .await
        .and_then(|r| r.error_for_status())
        .map_err(|e| JobFailure::render(format!("upload output: {e}")))?;

    info!(job_id = %job.job_id, size, format, "render job finished");
    Ok(size)
}

pub fn build_params(raw: Value, params_format: &str) -> Result<HandwritingParams, JobFailure> {
    if params_format == "ui" {
        let ui: UiParams = serde_json::from_value(raw)
            .map_err(|e| JobFailure::new("INVALID_PARAMS", e.to_string()))?;
        ui.to_handwriting_params()
            .map_err(|e| JobFailure::new("INVALID_PARAMS", e))
    } else {
        serde_json::from_value(raw).map_err(|e| JobFailure::new("INVALID_PARAMS", e.to_string()))
    }
}

pub fn render_pdf(
    params: &HandwritingParams,
    out_path: &Path,
    seed: u64,
) -> Result<(), JobFailure> {
    export_pdf(params, out_path, seed).map_err(JobFailure::render)
}

pub fn render_png_zip(
    params: &HandwritingParams,
    out_path: &Path,
    seed: u64,
    work_dir: &Path,
) -> Result<(), JobFailure> {
    let pages_dir = work_dir.join("png-pages");
    let files = export_images(params, &pages_dir, seed).map_err(JobFailure::render)?;
    if files.is_empty() {
        return Err(JobFailure::render("no pages rendered"));
    }
    zip_pages(&files, out_path)
}

pub fn zip_pages(files: &[PathBuf], out_path: &Path) -> Result<(), JobFailure> {
    let mut sorted: Vec<&PathBuf> = files.iter().collect();
    sorted.sort_by_key(|p| page_index(p));
    let file = std::fs::File::create(out_path).map_err(JobFailure::render)?;
    let mut writer = zip::ZipWriter::new(file);
    let options =
        zip::write::SimpleFileOptions::default().compression_method(zip::CompressionMethod::Stored);
    for (index, path) in sorted.iter().enumerate() {
        let data = std::fs::read(path).map_err(JobFailure::render)?;
        let name = format!("page-{:03}.png", index + 1);
        writer
            .start_file(name, options)
            .map_err(JobFailure::render)?;
        writer.write_all(&data).map_err(JobFailure::render)?;
    }
    writer.finish().map_err(JobFailure::render)?;
    Ok(())
}

fn page_index(path: &Path) -> u64 {
    path.file_stem()
        .and_then(|s| s.to_string_lossy().parse().ok())
        .unwrap_or(u64::MAX)
}

pub fn log_attempt(attempt: i32) {
    if attempt > 0 {
        warn!(attempt, "retrying render job");
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn png_bytes(width: u32, height: u32) -> Vec<u8> {
        let mut buf = Vec::new();
        let img = image::RgbaImage::from_pixel(width, height, image::Rgba([200, 10, 10, 255]));
        image::DynamicImage::ImageRgba8(img)
            .write_to(&mut std::io::Cursor::new(&mut buf), image::ImageFormat::Png)
            .unwrap();
        buf
    }

    #[test]
    fn zip_three_pages_named_in_order() {
        let tmp = tempfile::tempdir().unwrap();
        let mut files = Vec::new();
        for index in [2u32, 0, 1] {
            let path = tmp.path().join(format!("{index}.png"));
            std::fs::write(&path, png_bytes(8, 6)).unwrap();
            files.push(path);
        }
        let out = tmp.path().join("out.zip");
        zip_pages(&files, &out).unwrap();

        let reader = std::fs::File::open(&out).unwrap();
        let mut archive = zip::ZipArchive::new(reader).unwrap();
        assert_eq!(archive.len(), 3);
        for index in 0..3 {
            let mut entry = archive.by_index(index).unwrap();
            assert_eq!(entry.name(), format!("page-{:03}.png", index + 1));
            let mut data = Vec::new();
            std::io::Read::read_to_end(&mut entry, &mut data).unwrap();
            let img = image::load_from_memory(&data).unwrap();
            assert_eq!((img.width(), img.height()), (8, 6));
        }
    }

    #[test]
    fn ui_params_become_handwriting_params() {
        let raw = serde_json::json!({
            "fontPath": "/tmp/body.ttf",
            "text": "hello",
            "fontSize": 32.0
        });
        let params = build_params(raw, "ui").unwrap();
        assert_eq!(params.font_path, "/tmp/body.ttf");
        assert_eq!(params.text, "hello");
    }

    #[test]
    fn invalid_ui_params_are_rejected() {
        let raw = serde_json::json!({ "fill": "not-a-color", "fontPath": "/tmp/f.ttf" });
        let err = build_params(raw, "ui").unwrap_err();
        assert_eq!(err.code, "INVALID_PARAMS");
    }
}
