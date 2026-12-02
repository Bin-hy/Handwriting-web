#!/usr/bin/env bash
set -euo pipefail

ADMIN_BASE="${ADMIN_BASE:-http://127.0.0.1:18081}"
API_BASE="${API_BASE:-http://127.0.0.1:18082}"
ADMIN_USER="${ADMIN_USER:-root}"
ADMIN_PASS="${ADMIN_PASS:-correct horse battery staple}"
FONT_PATH="${FONT_PATH:-/System/Library/Fonts/Geneva.ttf}"

for cmd in curl jq python3; do
  command -v "$cmd" >/dev/null || { echo "missing $cmd"; exit 1; }
done
[[ -f "$FONT_PATH" ]] || { echo "font not found: $FONT_PATH (set FONT_PATH)"; exit 1; }

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "[1/7] login"
curl -sS -c "$tmp/cookies" -X POST "$ADMIN_BASE/admin/api/v1/auth/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$ADMIN_USER\",\"password\":\"$ADMIN_PASS\"}" >"$tmp/login.json"
csrf="$(jq -r .csrf_token "$tmp/login.json")"
[[ "$csrf" != "null" ]] || { echo "login failed"; cat "$tmp/login.json"; exit 1; }

echo "[2/7] resolve product/template/sku"
products="$(curl -sS -b "$tmp/cookies" "$ADMIN_BASE/admin/api/v1/products")"
pid="${PRODUCT_ID:-$(echo "$products" | jq -r '.items[0].id')}"
[[ "$pid" != "null" ]] || { echo "no product; create one in admin first"; exit 1; }
tpl="$(curl -sS -b "$tmp/cookies" "$ADMIN_BASE/admin/api/v1/key-templates?product_id=$pid")"
tplid="$(echo "$tpl" | jq -r '.items[0].id')"
skus="$(curl -sS -b "$tmp/cookies" "$ADMIN_BASE/admin/api/v1/products/$pid/skus")"
skuid="$(echo "$skus" | jq -r '.items[0].id')"
[[ "$tplid" != "null" && "$skuid" != "null" ]] || { echo "template or sku missing"; exit 1; }

echo "[3/7] reauth + generate one key"
reauth="$(curl -sS -b "$tmp/cookies" -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' \
  -X POST "$ADMIN_BASE/admin/api/v1/auth/reauth" -d "{\"password\":\"$ADMIN_PASS\"}")"
rt="$(echo "$reauth" | jq -r .reauth_token)"
batch="$(curl -sS -b "$tmp/cookies" -H "X-CSRF-Token: $csrf" -H "X-Reauth-Token: $rt" \
  -H 'Content-Type: application/json' -X POST "$ADMIN_BASE/admin/api/v1/key-batches" \
  -d "{\"product_id\":\"$pid\",\"sku_id\":\"$skuid\",\"template_id\":\"$tplid\",\"quantity\":1,\"note\":\"e2e\"}")"
key="$(echo "$batch" | jq -r '.sample[0]')"
[[ "$key" != "null" ]] || { echo "generate key failed"; echo "$batch"; exit 1; }
echo "    key=$key"

echo "[4/7] upload font + background"
python3 - "$tmp/page.png" <<'PY'
import struct, sys, zlib
w, h = 800, 1000
raw = b''.join(b'\x00' + b'\xf7\xf7\xf2' * w for _ in range(h))
def chunk(t, d):
    return struct.pack('>I', len(d)) + t + d + struct.pack('>I', zlib.crc32(t + d) & 0xffffffff)
png = b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 2, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(raw)) + chunk(b'IEND', b'')
open(sys.argv[1], 'wb').write(png)
PY
font_json="$(curl -sS -X POST "$API_BASE/api/v1/assets" -F kind=font -F "file=@$FONT_PATH")"
bg_json="$(curl -sS -X POST "$API_BASE/api/v1/assets" -F kind=background -F "file=@$tmp/page.png")"
fid="$(echo "$font_json" | jq -r .asset_id)"
bid="$(echo "$bg_json" | jq -r .asset_id)"
[[ "$fid" != "null" && "$bid" != "null" ]] || { echo "asset upload failed"; echo "$font_json"; echo "$bg_json"; exit 1; }

echo "[5/7] submit export"
params='{"font_path":"","background_path":"","background_pages":[],"text":"Hello handwriting","paragraphs":[],"fill":[0,0,0],"font_size":36,"word_spacing":5,"line_spacing":48,"left_margin":30,"right_margin":30,"top_margin":30,"bottom_margin":30,"word_spacing_sigma":2,"line_spacing_sigma":2,"font_size_sigma":2,"perturb_x_sigma":2,"perturb_y_sigma":2,"perturb_theta_sigma":0.05,"end_chars":"，。","start_chars":""}'
req="$(jq -nc --arg k "$key" --arg f "$fid" --arg b "$bid" --argjson p "$params" \
  '{key:$k,idempotency_key:("e2e-" + (now|tostring)),pages:1,seed:42,params:$p,asset_ids:[$f,$b]}')"
job="$(curl -sS -X POST "$API_BASE/api/v1/exports" -H 'Content-Type: application/json' -d "$req")"
job_id="$(echo "$job" | jq -r .job_id)"
[[ "$job_id" != "null" ]] || { echo "create export failed"; echo "$job"; exit 1; }
echo "    job=$job_id"

echo "[6/7] wait for worker"
for _ in $(seq 1 60); do
  status_json="$(curl -sS "$API_BASE/api/v1/exports/$job_id")"
  status="$(echo "$status_json" | jq -r .status)"
  if [[ "$status" == "succeeded" ]]; then
    url="$(echo "$status_json" | jq -r .download_url)"
    curl -sS -o "$tmp/out.pdf" "$url"
    head -c 5 "$tmp/out.pdf" | grep -q '%PDF' || { echo "downloaded file is not a PDF"; exit 1; }
    echo "    pdf=$(wc -c <"$tmp/out.pdf") bytes"
    break
  fi
  if [[ "$status" == "failed" ]]; then
    echo "export failed: $(echo "$status_json" | jq -r .error_message)"
    exit 1
  fi
  sleep 1
done
[[ "${status:-}" == "succeeded" ]] || { echo "timeout waiting for export"; exit 1; }

echo "[7/7] verify key consumed"
validate="$(curl -sS -X POST "$API_BASE/api/v1/keys/validate" -H 'Content-Type: application/json' \
  -d "{\"key\":\"$key\",\"pages\":1}")"
valid="$(echo "$validate" | jq -r .valid)"
[[ "$valid" == "false" ]] || { echo "one-time key should be exhausted"; echo "$validate"; exit 1; }

echo "E2E PASS"
