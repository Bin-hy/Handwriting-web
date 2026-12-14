use std::fmt;
use std::io;
use std::path::{Path, PathBuf};
use std::time::SystemTime;

use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct VolumeJob {
    pub job_id: String,
    pub input_kind: String,
    pub extract_regions: bool,
    pub dpi: u32,
    pub max_pages: usize,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct VolumePage {
    pub file: String,
    pub width: u32,
    pub height: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct VolumeResult {
    pub status: String,
    #[serde(default)]
    pub pages: Vec<VolumePage>,
    #[serde(default)]
    pub regions: serde_json::Value,
    #[serde(default)]
    pub omml_count: i64,
    #[serde(default)]
    pub error_code: Option<String>,
    #[serde(default)]
    pub error_message: Option<String>,
}

#[derive(Debug)]
pub enum ProtocolError {
    NotReady,
    Invalid(String),
    Io(io::Error),
}

impl fmt::Display for ProtocolError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            ProtocolError::NotReady => write!(f, "result not ready"),
            ProtocolError::Invalid(msg) => write!(f, "invalid protocol file: {msg}"),
            ProtocolError::Io(err) => write!(f, "protocol io: {err}"),
        }
    }
}

impl std::error::Error for ProtocolError {}

impl From<io::Error> for ProtocolError {
    fn from(err: io::Error) -> Self {
        ProtocolError::Io(err)
    }
}

pub fn job_dir(root: &Path, job_id: &str) -> PathBuf {
    root.join("jobs").join(job_id)
}

pub fn write_job(dir: &Path, job: &VolumeJob) -> Result<(), ProtocolError> {
    write_json_atomic(&dir.join("job.json"), job)
}

pub fn read_result(dir: &Path) -> Result<VolumeResult, ProtocolError> {
    let path = dir.join("result.json");
    let raw = match std::fs::read(&path) {
        Ok(v) => v,
        Err(err) if err.kind() == io::ErrorKind::NotFound => return Err(ProtocolError::NotReady),
        Err(err) => return Err(ProtocolError::Io(err)),
    };
    serde_json::from_slice(&raw).map_err(|err| ProtocolError::Invalid(err.to_string()))
}

pub fn write_result(dir: &Path, result: &VolumeResult) -> Result<(), ProtocolError> {
    write_json_atomic(&dir.join("result.json"), result)
}

pub fn write_stage(dir: &Path, stage: &str) -> Result<(), ProtocolError> {
    let tmp = dir.join("stage.tmp");
    std::fs::write(&tmp, stage)?;
    std::fs::rename(&tmp, dir.join("stage"))?;
    Ok(())
}

pub fn read_stage(dir: &Path) -> Option<String> {
    std::fs::read_to_string(dir.join("stage"))
        .ok()
        .map(|v| v.trim().to_string())
}

pub fn remove_job_dir(dir: &Path) -> io::Result<()> {
    match std::fs::remove_dir_all(dir) {
        Ok(()) => Ok(()),
        Err(err) if err.kind() == io::ErrorKind::NotFound => Ok(()),
        Err(err) => Err(err),
    }
}

pub fn cleanup_stale(root: &Path, cutoff: SystemTime) {
    let jobs = root.join("jobs");
    let Ok(entries) = std::fs::read_dir(&jobs) else {
        return;
    };
    for entry in entries.flatten() {
        let path = entry.path();
        let modified = entry
            .metadata()
            .and_then(|m| m.modified())
            .unwrap_or(SystemTime::UNIX_EPOCH);
        if modified < cutoff {
            let _ = std::fs::remove_dir_all(&path);
        }
    }
}

fn write_json_atomic<T: Serialize>(path: &Path, value: &T) -> Result<(), ProtocolError> {
    let tmp = path.with_extension("json.tmp");
    let raw = serde_json::to_vec(value).map_err(|err| ProtocolError::Invalid(err.to_string()))?;
    std::fs::write(&tmp, raw)?;
    std::fs::rename(&tmp, path)?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::Duration;

    fn sample_job() -> VolumeJob {
        VolumeJob {
            job_id: "imp-1".into(),
            input_kind: "docx".into(),
            extract_regions: true,
            dpi: 200,
            max_pages: 100,
        }
    }

    #[test]
    fn job_round_trip() {
        let tmp = tempfile::tempdir().unwrap();
        write_job(tmp.path(), &sample_job()).unwrap();
        let raw = std::fs::read_to_string(tmp.path().join("job.json")).unwrap();
        let parsed: VolumeJob = serde_json::from_str(&raw).unwrap();
        assert_eq!(parsed.job_id, "imp-1");
        assert!(parsed.extract_regions);
        assert_eq!(parsed.dpi, 200);
        assert!(!tmp.path().join("job.json.tmp").exists());
    }

    #[test]
    fn result_round_trip() {
        let tmp = tempfile::tempdir().unwrap();
        let result = VolumeResult {
            status: "ok".into(),
            pages: vec![VolumePage {
                file: "pages/0.png".into(),
                width: 1654,
                height: 2339,
            }],
            regions: serde_json::json!([{ "text": "hi" }]),
            omml_count: 2,
            error_code: None,
            error_message: None,
        };
        write_result(tmp.path(), &result).unwrap();
        let parsed = read_result(tmp.path()).unwrap();
        assert_eq!(parsed.pages.len(), 1);
        assert_eq!(parsed.pages[0].height, 2339);
        assert_eq!(parsed.regions[0]["text"], "hi");
        assert_eq!(parsed.omml_count, 2);
    }

    #[test]
    fn missing_result_is_not_ready() {
        let tmp = tempfile::tempdir().unwrap();
        assert!(matches!(
            read_result(tmp.path()),
            Err(ProtocolError::NotReady)
        ));
    }

    #[test]
    fn corrupt_result_is_structured_error() {
        let tmp = tempfile::tempdir().unwrap();
        std::fs::write(tmp.path().join("result.json"), b"{\"status\":").unwrap();
        assert!(matches!(
            read_result(tmp.path()),
            Err(ProtocolError::Invalid(_))
        ));
    }

    #[test]
    fn stage_round_trip() {
        let tmp = tempfile::tempdir().unwrap();
        assert!(read_stage(tmp.path()).is_none());
        write_stage(tmp.path(), "rasterizing").unwrap();
        assert_eq!(read_stage(tmp.path()).as_deref(), Some("rasterizing"));
    }

    #[test]
    fn cleanup_removes_old_dirs() {
        let tmp = tempfile::tempdir().unwrap();
        let jobs = tmp.path().join("jobs");
        let old = jobs.join("old");
        std::fs::create_dir_all(&old).unwrap();
        let future = SystemTime::now() + Duration::from_secs(60);
        cleanup_stale(tmp.path(), future);
        assert!(!old.exists());
        let fresh = jobs.join("fresh");
        std::fs::create_dir_all(&fresh).unwrap();
        cleanup_stale(tmp.path(), SystemTime::now() - Duration::from_secs(3600));
        assert!(fresh.exists());
    }

    #[test]
    fn remove_job_dir_is_idempotent() {
        let tmp = tempfile::tempdir().unwrap();
        let dir = tmp.path().join("jobs").join("imp-9");
        std::fs::create_dir_all(&dir).unwrap();
        remove_job_dir(&dir).unwrap();
        assert!(!dir.exists());
        remove_job_dir(&dir).unwrap();
    }
}
