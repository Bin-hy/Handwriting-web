#!/usr/bin/env python3
"""校验内置字体清单与静态资源的一致性。

检查项：
1. 每个 /fonts/ 字体条目在 web/public/fonts 下存在，size 与 SHA-256 一致，?v= 与哈希前 8 位一致。
2. 每个字体条目的 previewUrl 对应 builtin 目录下的样张文件存在。
3. 每个 preset 的 JSON 文件存在，fontId/backgroundId 能在清单中找到。
"""
import hashlib
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
BUILTIN = ROOT / "backend/internal/handwriting/assets/builtin"
MANIFEST = BUILTIN / "manifest.json"


def main() -> int:
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
    fonts = manifest.get("fonts", [])
    backgrounds = {b["id"] for b in manifest.get("backgrounds", [])}
    font_ids = {f["id"] for f in fonts}
    errors = 0
    static_count = 0

    for font in fonts:
        fid = font["id"]
        file_url = font.get("fileUrl", "")
        if file_url.startswith("/fonts/"):
            static_count += 1
            rel, _, query = file_url[len("/fonts/"):].partition("?")
            path = ROOT / "web/public/fonts" / rel
            if not path.exists():
                print(f"MISSING font file: {fid} -> {path}")
                errors += 1
            else:
                data = path.read_bytes()
                if len(data) != font["size"]:
                    print(f"SIZE mismatch: {fid} manifest={font['size']} actual={len(data)}")
                    errors += 1
                sha = hashlib.sha256(data).hexdigest()
                if sha != font["sha256"].lower():
                    print(f"SHA256 mismatch: {fid} manifest={font['sha256']} actual={sha}")
                    errors += 1
                if query != f"v={sha[:8]}":
                    print(f"VERSION mismatch: {fid} query={query!r} want=v={sha[:8]}")
                    errors += 1
                else:
                    print(f"OK {fid} {len(data)} bytes")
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

    if static_count != 10:
        print(f"static font count = {static_count}, want 10")
        errors += 1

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
