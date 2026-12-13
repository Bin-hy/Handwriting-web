#!/usr/bin/env python3
"""校验内置字体清单与资源的一致性。

字体文件不再随 Web 构建产物分发，清单里保留 `/fonts/` 相对路径，
由 Go API 在 `FONT_CDN_BASE` 配置下重写为 CDN 绝对 URL。

检查项：
1. 每个 `/fonts/` 条目带 `?v=<sha256 前 8 位>`；若 web-assets/fonts
   （或 web/public/fonts）存在本地副本，再校验 size/SHA-256。
2. 每个字体条目的 previewUrl 对应 builtin 目录下的样张文件存在。
3. 每个 preset 的 JSON 文件存在，fontId/backgroundId 能在清单中找到。
"""
import hashlib
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
BUILTIN = ROOT / "backend/internal/handwriting/assets/builtin"
MANIFEST = BUILTIN / "manifest.json"
LOCAL_FONT_DIRS = (ROOT / "web-assets/fonts", ROOT / "web/public/fonts")

SHA256_RE = re.compile(r"^[0-9a-f]{64}$")


def find_local(rel: str) -> Path | None:
    for base in LOCAL_FONT_DIRS:
        path = base / rel
        if path.exists():
            return path
    return None


def main() -> int:
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
    fonts = manifest.get("fonts", [])
    backgrounds = {b["id"] for b in manifest.get("backgrounds", [])}
    font_ids = {f["id"] for f in fonts}
    errors = 0
    static_count = 0
    checked_bytes = 0

    for font in fonts:
        fid = font["id"]
        file_url = font.get("fileUrl", "")
        if file_url.startswith("/api/assets/files/"):
            # 旧版内嵌字体仍由 Go API 提供，不参与 CDN 校验。
            continue
        if not file_url.startswith("/fonts/"):
            print(f"UNEXPECTED fileUrl: {fid} -> {file_url!r}")
            errors += 1
            continue

        static_count += 1
        rel, _, query = file_url[len("/fonts/"):].partition("?")
        declared_sha = str(font.get("sha256", "")).lower()
        if not SHA256_RE.match(declared_sha):
            print(f"BAD sha256: {fid} -> {declared_sha!r}")
            errors += 1
            continue
        if query != f"v={declared_sha[:8]}":
            print(f"VERSION mismatch: {fid} query={query!r} want=v={declared_sha[:8]}")
            errors += 1

        preview_url = font.get("previewUrl", "")
        prefix = "/api/assets/files/"
        if preview_url.startswith(prefix):
            preview = BUILTIN / preview_url[len(prefix):]
            if not preview.exists():
                print(f"MISSING preview: {fid} -> {preview}")
                errors += 1
        else:
            print(f"UNEXPECTED previewUrl: {fid} -> {preview_url!r}")
            errors += 1

        local = find_local(rel)
        if local is None:
            continue
        data = local.read_bytes()
        checked_bytes += 1
        if len(data) != font["size"]:
            print(f"SIZE mismatch: {fid} manifest={font['size']} actual={len(data)}")
            errors += 1
        sha = hashlib.sha256(data).hexdigest()
        if sha != declared_sha:
            print(f"SHA256 mismatch: {fid} manifest={declared_sha} actual={sha}")
            errors += 1
        else:
            print(f"OK {fid} {len(data)} bytes")

    if static_count != 10:
        print(f"static font count = {static_count}, want 10")
        errors += 1
    if checked_bytes == 0:
        print("note: 本地无字体副本，跳过 size/SHA 校验（web-assets/fonts 可选）")

    for preset in manifest.get("presets", []):
        pid = preset["id"]
        prefix = "/api/assets/files/"
        url = preset.get("url", "")
        if not url.startswith(prefix):
            print(f"UNEXPECTED preset url: {pid} -> {url!r}")
            errors += 1
            continue
        path = BUILTIN / url[len(prefix):]
        if not path.exists():
            print(f"MISSING preset: {pid} -> {path}")
            errors += 1
        font_id = preset.get("fontId")
        if font_id and font_id not in font_ids:
            print(f"UNKNOWN fontId: {pid} -> {font_id}")
            errors += 1
        background_id = preset.get("backgroundId")
        if background_id and background_id not in backgrounds:
            print(f"UNKNOWN backgroundId: {pid} -> {background_id}")
            errors += 1

    print(f"fonts={len(fonts)} presets={len(manifest.get('presets', []))} errors={errors}")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
