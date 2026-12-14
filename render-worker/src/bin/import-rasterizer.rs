use std::io::Read;
use std::path::{Path, PathBuf};
use std::time::{Duration, Instant, SystemTime};

use anyhow::Result;
use handwrite_sim::core::doc_render::document_to_page_images_opt;
use render_worker::protocol::{self, VolumeJob, VolumePage, VolumeResult};
use serde_json::{json, Value};
use tracing::{error, info, warn};

fn main() -> Result<()> {
    let self_check_only = std::env::args().any(|a| a == "--self-check");
    if self_check_only {
        match self_check() {
            Ok(()) => {
                println!("OK");
                return Ok(());
            }
            Err(err) => {
                eprintln!("SELF-CHECK FAILED: {err}");
                std::process::exit(1);
            }
        }
    }

    tracing_subscriber::fmt()
        .with_env_filter(
            tracing_subscriber::EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| "import_rasterizer=info".into()),
        )
        .init();

    let root = PathBuf::from(std::env::var("IMPORT_WORK_DIR").unwrap_or_else(|_| "/work".into()));
    info!(root = %root.display(), "import rasterizer starting");

    let available = match self_check() {
        Ok(()) => true,
        Err(err) => {
            warn!(error = %err, "rasterizer self-check failed; jobs will report PDFIUM_UNAVAILABLE");
            false
        }
    };

    protocol::cleanup_stale(&root, SystemTime::now() - Duration::from_secs(3600));
    let mut last_cleanup = Instant::now();

    loop {
        sweep(&root, available);
        if last_cleanup.elapsed() > Duration::from_secs(60) {
            protocol::cleanup_stale(&root, SystemTime::now() - Duration::from_secs(3600));
            last_cleanup = Instant::now();
        }
        std::thread::sleep(Duration::from_millis(500));
    }
}

fn sweep(root: &Path, available: bool) {
    let jobs = root.join("jobs");
    let Ok(entries) = std::fs::read_dir(&jobs) else {
        return;
    };
    let mut dirs: Vec<PathBuf> = entries
        .flatten()
        .map(|e| e.path())
        .filter(|p| p.is_dir())
        .collect();
    dirs.sort();
    for dir in dirs {
        if dir.join("result.json").exists() || !dir.join("job.json").exists() {
            continue;
        }
        let result = std::panic::catch_unwind(|| process_job(&dir, available));
        if result.is_err() {
            let job_id = dir
                .file_name()
                .map(|v| v.to_string_lossy().into_owned())
                .unwrap_or_default();
            let _ = write_error(&dir, "CONVERT_FAILED", "rasterizer panicked");
            error!(job_id = %job_id, "rasterizer panicked");
        }
    }
}

fn process_job(dir: &Path, available: bool) {
    let job_id = dir
        .file_name()
        .map(|v| v.to_string_lossy().into_owned())
        .unwrap_or_default();
    let job: VolumeJob = match std::fs::read(dir.join("job.json"))
        .map_err(|e| e.to_string())
        .and_then(|raw| serde_json::from_slice(&raw).map_err(|e| e.to_string()))
    {
        Ok(job) => job,
        Err(err) => {
            let _ = write_error(dir, "CONVERT_FAILED", &format!("invalid job.json: {err}"));
            return;
        }
    };
    if !available {
        let _ = write_error(dir, "PDFIUM_UNAVAILABLE", "pdfium self-check failed");
        return;
    }
    let input = dir.join(format!("input.{}", job.input_kind));
    if !input.is_file() {
        let _ = write_error(dir, "CONVERT_FAILED", "input file missing");
        return;
    }
    let _ = protocol::write_stage(dir, "rasterizing");
    info!(job_id = %job_id, "rasterizing");

    let raw_dir = dir.join("raw");
    let rendered =
        document_to_page_images_opt(&input, &raw_dir, job.dpi.max(72), job.extract_regions);
    let (paths, regions) = match rendered {
        Ok(v) => v,
        Err(err) => {
            let _ = write_error(dir, "CONVERT_FAILED", &err.to_string());
            return;
        }
    };
    if job.extract_regions {
        let _ = protocol::write_stage(dir, "extracting");
    }

    let pages_dir = dir.join("pages");
    if let Err(err) = std::fs::create_dir_all(&pages_dir) {
        let _ = write_error(dir, "CONVERT_FAILED", &format!("create pages dir: {err}"));
        return;
    }
    let mut pages = Vec::with_capacity(paths.len());
    for (index, src) in paths.iter().enumerate() {
        let name = format!("pages/{index}.png");
        let dest = dir.join(&name);
        if std::fs::rename(src, &dest).is_err() {
            if let Err(err) = std::fs::copy(src, &dest) {
                let _ = write_error(dir, "CONVERT_FAILED", &format!("move page: {err}"));
                return;
            }
        }
        let (width, height) = image::image_dimensions(&dest).unwrap_or((0, 0));
        pages.push(VolumePage {
            file: name,
            width,
            height,
        });
    }

    let regions_json = if job.extract_regions {
        serde_json::to_value(&regions).unwrap_or(Value::Array(Vec::new()))
    } else {
        json!([])
    };
    let omml_count = if job.input_kind == "docx" {
        count_omml(&input)
    } else {
        0
    };
    let result = VolumeResult {
        status: "ok".into(),
        pages,
        regions: regions_json,
        omml_count,
        error_code: None,
        error_message: None,
    };
    if let Err(err) = protocol::write_result(dir, &result) {
        error!(job_id = %job_id, error = %err, "write result failed");
        return;
    }
    let _ = std::fs::remove_dir_all(&raw_dir);
    info!(job_id = %job_id, pages = result.pages.len(), omml_count, "rasterized");
}

fn write_error(dir: &Path, code: &str, message: &str) -> Result<(), protocol::ProtocolError> {
    let result = VolumeResult {
        status: "error".into(),
        pages: Vec::new(),
        regions: json!([]),
        omml_count: 0,
        error_code: Some(code.to_string()),
        error_message: Some(message.to_string()),
    };
    protocol::write_result(dir, &result)
}

fn count_omml(path: &Path) -> i64 {
    let Ok(file) = std::fs::File::open(path) else {
        return 0;
    };
    let Ok(mut archive) = zip::ZipArchive::new(file) else {
        return 0;
    };
    let Ok(mut entry) = archive.by_name("word/document.xml") else {
        return 0;
    };
    let mut xml = String::new();
    if entry.read_to_string(&mut xml).is_err() {
        return 0;
    }
    count_omml_xml(&xml)
}

fn count_omml_xml(xml: &str) -> i64 {
    let mut count = 0;
    let mut rest = xml;
    while let Some(pos) = rest.find("<m:oMath") {
        let tail = &rest[pos + "<m:oMath".len()..];
        // oMathPara 是包裹容器，只统计 leaf 公式节点
        if !tail.starts_with("Para") {
            count += 1;
        }
        rest = tail;
    }
    count
}

pub fn self_check() -> Result<(), String> {
    let tmp = tempfile::tempdir().map_err(|e| e.to_string())?;
    let pdf = tmp.path().join("self-check.pdf");
    let mut doc = printpdf::PdfDocument::new("self-check");
    doc.with_pages(vec![printpdf::PdfPage::new(
        printpdf::Mm(10.0),
        printpdf::Mm(10.0),
        Vec::new(),
    )]);
    let mut warnings = Vec::new();
    let bytes = doc.save(&printpdf::PdfSaveOptions::default(), &mut warnings);
    std::fs::write(&pdf, bytes).map_err(|e| e.to_string())?;
    let (pages, _) = document_to_page_images_opt(&pdf, &tmp.path().join("out"), 72, false)
        .map_err(|e| e.to_string())?;
    if pages.is_empty() {
        return Err("no pages rasterized".into());
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn docx_with_body(body: &str) -> tempfile::NamedTempFile {
        let file = tempfile::NamedTempFile::new().unwrap();
        {
            let mut writer = zip::ZipWriter::new(file.reopen().unwrap());
            let options = zip::write::SimpleFileOptions::default();
            writer.start_file("word/document.xml", options).unwrap();
            std::io::Write::write_all(&mut writer, body.as_bytes()).unwrap();
            writer.finish().unwrap();
        }
        file
    }

    #[test]
    fn counts_omml_elements() {
        let file = docx_with_body(
            "<w:document><m:oMath><m:r/></m:oMath><m:oMathPara><m:oMath/></m:oMathPara></w:document>",
        );
        assert_eq!(count_omml(file.path()), 2);
    }

    #[test]
    fn missing_document_xml_counts_zero() {
        let file = tempfile::NamedTempFile::new().unwrap();
        assert_eq!(count_omml(file.path()), 0);
    }

    #[test]
    fn error_result_is_written() {
        let tmp = tempfile::tempdir().unwrap();
        write_error(tmp.path(), "CONVERT_FAILED", "boom").unwrap();
        let result = protocol::read_result(tmp.path()).unwrap();
        assert_eq!(result.status, "error");
        assert_eq!(result.error_code.as_deref(), Some("CONVERT_FAILED"));
        assert_eq!(result.error_message.as_deref(), Some("boom"));
    }

    #[test]
    #[ignore = "requires pdfium runtime library"]
    fn self_check_rasterizes_blank_pdf() {
        self_check().unwrap();
    }
}
