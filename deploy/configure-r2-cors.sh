#!/usr/bin/env bash
set -euo pipefail

ENV_FILE="${1:-deploy/.env}"
if [ ! -f "$ENV_FILE" ]; then
  echo "env file not found: $ENV_FILE" >&2
  exit 1
fi

get_env() {
  local key="$1" value
  value="$(grep -E "^${key}=" "$ENV_FILE" | tail -n 1 | cut -d= -f2- || true)"
  value="${value%$'\r'}"
  if [[ "$value" == \"*\" && "$value" == *\" ]]; then
    value="${value:1:${#value}-2}"
  elif [[ "$value" == \'*\' && "$value" == *\' ]]; then
    value="${value:1:${#value}-2}"
  fi
  printf '%s' "$value"
}

trim() {
  local s="$1"
  s="${s#"${s%%[![:space:]]*}"}"
  s="${s%"${s##*[![:space:]]}"}"
  printf '%s' "$s"
}

declare -A seen_origins=()
origins=()
add_origin() {
  local origin
  origin="$(trim "$1")"
  if [ -z "$origin" ] || [ -n "${seen_origins[$origin]:-}" ]; then
    return 0
  fi
  seen_origins["$origin"]=1
  origins+=("$origin")
}

add_origin "$(get_env ALLOWED_ORIGIN)"
IFS=',' read -r -a handwriting_origins <<< "$(get_env HANDWRITING_ALLOWED_ORIGINS)"
for origin in ${handwriting_origins[@]+"${handwriting_origins[@]}"}; do
  add_origin "$origin"
done
add_origin "http://localhost:5173"

cors_payload="$(CORS_ORIGINS="$(printf '%s\n' "${origins[@]}")" python3 - <<'PY'
import json
import os

origins = [line.strip() for line in os.environ["CORS_ORIGINS"].splitlines() if line.strip()]
print(json.dumps({
    "rules": [{
        "allowed": {
            "origins": origins,
            "methods": ["PUT", "GET", "HEAD"],
            "headers": ["Content-Type", "Range"],
        },
        "exposeHeaders": ["ETag"],
        "maxAgeSeconds": 3600,
    }]
}))
PY
)"

token="$(get_env CLOUDFLARE_API_TOKEN)"
configured=""

configure_bucket() {
  local label="$1" bucket="$2" endpoint="$3"
  if [ -z "$bucket" ]; then
    return 0
  fi
  case " $configured " in
    *" $bucket "*) return 0 ;;
  esac
  configured="$configured $bucket"

  local host="${endpoint#http://}"
  host="${host#https://}"
  host="${host%%/*}"
  if [ -z "$host" ] || [[ "$host" != *.r2.cloudflarestorage.com ]]; then
    echo "Skip R2 CORS for $label bucket '$bucket': endpoint '$host' is not R2" >&2
    return 0
  fi
  if [ -z "$token" ]; then
    echo "CLOUDFLARE_API_TOKEN is required in $ENV_FILE to configure R2 CORS" >&2
    return 1
  fi

  local account_id="${host%.r2.cloudflarestorage.com}"
  local url="https://api.cloudflare.com/client/v4/accounts/${account_id}/r2/buckets/${bucket}/cors"
  local response http_code body
  if ! response="$(curl -sS -w $'\n%{http_code}' -X PUT \
    -H "Authorization: Bearer ${token}" \
    -H "Content-Type: application/json" \
    --data "$cors_payload" \
    "$url")"; then
    echo "Cloudflare API request failed for $label bucket '$bucket'" >&2
    return 1
  fi
  http_code="${response##*$'\n'}"
  body="${response%$'\n'*}"
  if ! RESPONSE_BODY="$body" HTTP_CODE="$http_code" python3 -c '
import json
import os
import sys

try:
    data = json.loads(os.environ["RESPONSE_BODY"])
except Exception:
    sys.exit(1)
ok = bool(data.get("success")) and 200 <= int(os.environ["HTTP_CODE"]) < 300
sys.exit(0 if ok else 1)
'; then
    echo "Failed to configure R2 CORS for $label bucket '$bucket' (HTTP $http_code): $body" >&2
    return 1
  fi
  echo "Configured R2 CORS for $label bucket '$bucket'"
}

configure_bucket "private" "$(get_env S3_BUCKET)" "$(get_env S3_ENDPOINT)"
configure_bucket "font" "$(get_env FONT_S3_BUCKET)" "$(get_env FONT_S3_ENDPOINT)"
