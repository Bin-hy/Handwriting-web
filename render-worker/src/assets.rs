use std::collections::HashMap;
use std::path::{Path, PathBuf};

use serde::Deserialize;
use serde_json::Value;
use sha2::{Digest, Sha256};

use crate::JobFailure;

#[derive(Debug, Clone, Deserialize)]
pub struct RenderAsset {
    pub kind: String,
    pub object_key: String,
    pub url: String,
    #[serde(default)]
    pub sha256: String,
    #[serde(default)]
    pub uri: String,
}

#[derive(Debug, Default)]
pub struct DownloadedAssets {
    pub fonts: Vec<PathBuf>,
    pub backgrounds: Vec<PathBuf>,
    pub uri_map: HashMap<String, PathBuf>,
}

pub async fn download(
    http: &reqwest::Client,
    dir: &Path,
    assets: &[RenderAsset],
) -> Result<DownloadedAssets, JobFailure> {
    let mut out = DownloadedAssets::default();
    for (index, asset) in assets.iter().enumerate() {
        let bytes = http
            .get(&asset.url)
            .send()
            .await
            .and_then(|r| r.error_for_status())
            .map_err(|e| {
                JobFailure::new(
                    "ASSETS_NOT_FOUND",
                    format!("download asset {}: {e}", asset.object_key),
                )
            })?
            .bytes()
            .await
            .map_err(|e| {
                JobFailure::new(
                    "ASSETS_NOT_FOUND",
                    format!("read asset {}: {e}", asset.object_key),
                )
            })?;
        let digest = hex::encode(Sha256::digest(&bytes));
        if !asset.sha256.is_empty() && digest != asset.sha256.to_lowercase() {
            return Err(JobFailure::new(
                "ASSETS_NOT_FOUND",
                format!("asset checksum mismatch: {}", asset.object_key),
            ));
        }
        let name = asset
            .object_key
            .rsplit('/')
            .next()
            .filter(|v| !v.is_empty())
            .map(|v| v.to_string())
            .unwrap_or_else(|| format!("asset-{index}"));
        let path = dir.join(format!("{index}-{name}"));
        tokio::fs::write(&path, &bytes)
            .await
            .map_err(|e| JobFailure::new("RENDER_FAILED", format!("write asset: {e}")))?;
        if asset.kind == "font" {
            out.fonts.push(path.clone());
        } else {
            out.backgrounds.push(path.clone());
        }
        if !asset.uri.is_empty() {
            out.uri_map.insert(asset.uri.clone(), path);
        }
    }
    Ok(out)
}

pub fn rewrite_asset_paths(
    value: &mut Value,
    uri_map: &HashMap<String, PathBuf>,
) -> Result<(), JobFailure> {
    if uri_map.is_empty() {
        return Ok(());
    }
    rewrite_node(value, uri_map)
}

fn rewrite_node(value: &mut Value, uri_map: &HashMap<String, PathBuf>) -> Result<(), JobFailure> {
    match value {
        Value::Object(map) => {
            for (key, child) in map.iter_mut() {
                match key.as_str() {
                    "fontPath" | "font_path" | "backgroundPath" | "background_path" => {
                        rewrite_single(child, uri_map)?;
                    }
                    "backgroundPages" | "background_pages" => {
                        if let Value::Array(items) = child {
                            for item in items {
                                rewrite_single(item, uri_map)?;
                            }
                        }
                    }
                    _ => rewrite_node(child, uri_map)?,
                }
            }
            Ok(())
        }
        Value::Array(items) => {
            for item in items {
                rewrite_node(item, uri_map)?;
            }
            Ok(())
        }
        _ => Ok(()),
    }
}

fn rewrite_single(value: &mut Value, uri_map: &HashMap<String, PathBuf>) -> Result<(), JobFailure> {
    let Some(uri) = value.as_str() else {
        return Ok(());
    };
    if uri.is_empty() {
        return Ok(());
    }
    let path = uri_map.get(uri).ok_or_else(|| {
        JobFailure::new("ASSETS_NOT_FOUND", format!("asset uri not bound: {uri}"))
    })?;
    *value = Value::String(path.to_string_lossy().into_owned());
    Ok(())
}

pub fn apply_legacy_paths(
    params: &mut Value,
    font_key: &str,
    background_key: &str,
    background_pages_key: &str,
    downloaded: &DownloadedAssets,
) {
    let Some(map) = params.as_object_mut() else {
        return;
    };
    if let Some(font) = downloaded.fonts.first() {
        map.insert(
            font_key.to_string(),
            Value::String(font.to_string_lossy().into_owned()),
        );
    }
    if let Some(first) = downloaded.backgrounds.first() {
        map.insert(
            background_key.to_string(),
            Value::String(first.to_string_lossy().into_owned()),
        );
        let pages: Vec<Value> = downloaded
            .backgrounds
            .iter()
            .skip(1)
            .map(|p| Value::String(p.to_string_lossy().into_owned()))
            .collect();
        map.insert(background_pages_key.to_string(), Value::Array(pages));
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn map() -> HashMap<String, PathBuf> {
        let mut m = HashMap::new();
        m.insert(
            "asset://font/body".to_string(),
            PathBuf::from("/tmp/body.ttf"),
        );
        m.insert("asset://image/p1".to_string(), PathBuf::from("/tmp/p1.png"));
        m.insert("asset://image/p2".to_string(), PathBuf::from("/tmp/p2.png"));
        m
    }

    #[test]
    fn rewrites_all_path_kinds() {
        let mut value = json!({
            "fontPath": "asset://font/body",
            "backgroundPath": "asset://image/p1",
            "backgroundPages": ["asset://image/p2"],
            "roles": [{ "fontPath": "asset://font/body" }],
            "paragraphs": [{ "runs": [{ "style": { "fontPath": "asset://font/body" } }] }],
            "regions": [{ "fontPath": "asset://font/body", "paragraphs": [] }, { "fontPath": "" }]
        });
        rewrite_asset_paths(&mut value, &map()).unwrap();
        assert_eq!(value["fontPath"], "/tmp/body.ttf");
        assert_eq!(value["backgroundPath"], "/tmp/p1.png");
        assert_eq!(value["backgroundPages"][0], "/tmp/p2.png");
        assert_eq!(value["roles"][0]["fontPath"], "/tmp/body.ttf");
        assert_eq!(
            value["paragraphs"][0]["runs"][0]["style"]["fontPath"],
            "/tmp/body.ttf"
        );
        assert_eq!(value["regions"][0]["fontPath"], "/tmp/body.ttf");
        assert_eq!(value["regions"][1]["fontPath"], "");
    }

    #[test]
    fn rewrites_snake_case() {
        let mut value = json!({
            "font_path": "asset://font/body",
            "background_path": "asset://image/p1",
            "background_pages": ["asset://image/p2"]
        });
        rewrite_asset_paths(&mut value, &map()).unwrap();
        assert_eq!(value["font_path"], "/tmp/body.ttf");
        assert_eq!(value["background_pages"][0], "/tmp/p2.png");
    }

    #[test]
    fn rejects_unbound_uri() {
        let mut value = json!({ "fontPath": "asset://font/missing" });
        let err = rewrite_asset_paths(&mut value, &map()).unwrap_err();
        assert_eq!(err.code, "ASSETS_NOT_FOUND");
    }
}
