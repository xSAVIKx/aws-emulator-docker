#!/usr/bin/env bash
# Check that the facts in the docs are still true for the published image.
# Usage: scripts/check-doc-facts.sh [image]     (default: ghcr.io/xsavikx/aws-emulator)
#
# Upstream releases often, so a fact can become wrong without a change in this
# repository. When a check fails, correct the docs that the message names.
set -euo pipefail

IMAGE="${1:-ghcr.io/xsavikx/aws-emulator}"
PORT="${PORT:-19296}"
WORK="${WORK:-$(mktemp -d)}"
RUN_DIR="$WORK/.aws/emulator/$PORT"
NAME="aws-emulator-facts-$$"
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# With rootless Docker, container root maps to the host user.
if docker info -f '{{.SecurityOptions}}' 2>/dev/null | grep -q rootless; then
  USER_SPEC=0:0
else
  USER_SPEC="$(id -u):$(id -g)"
fi
cleanup() {
  docker rm -f "$NAME" >/dev/null 2>&1 || true
  rm -rf "$WORK/.aws"
}
trap cleanup EXIT

failed=0
check() { # check <fact> <documented> <measured> <docs to correct>
  if [ "$2" = "$3" ]; then
    echo "OK: $1: $3"
  else
    echo "FAIL: $1: the docs say '$2', the image has '$3'. Correct: $4" >&2
    failed=1
  fi
}

# Pull the three variants at the same time.
pids=()
for tag in latest debian distroless; do
  docker pull -q "$IMAGE:$tag" >/dev/null & pids+=("$!")
done
for pid in "${pids[@]}"; do wait "$pid"; done
docker run --rm "$IMAGE:latest" --version | head -1
check "exposed port" "9297/tcp" \
  "$(docker image inspect -f '{{range $p, $_ := .Config.ExposedPorts}}{{$p}}{{end}}' "$IMAGE:latest")" "all quick starts"

mkdir -p "$WORK/.aws/emulator"
docker run -d --name "$NAME" --memory=2g --memory-swap=2g --user "$USER_SPEC" \
  -p "127.0.0.1:$PORT:$PORT" -e HOME="$WORK" -e EMULATOR_TELEMETRY=off \
  -v "$WORK/.aws/emulator:$WORK/.aws/emulator" "$IMAGE:latest" -p "$PORT" >/dev/null
for _ in $(seq 300); do
  curl -sf --cacert "$RUN_DIR/ca.pem" "https://127.0.0.1:$PORT/__admin/health" >/dev/null 2>&1 && break
  sleep 0.2
done
[ -s "$RUN_DIR/emulator_credentials" ] || { echo "FAIL: the emulator did not start" >&2; docker logs "$NAME" | tail -20 >&2; exit 1; }

key=$(awk -F' *= *' '$1=="aws_access_key_id"{print $2}' "$RUN_DIR/emulator_credentials")
secret=$(awk -F' *= *' '$1=="aws_secret_access_key"{print $2}' "$RUN_DIR/emulator_credentials")
url=$(curl -sf --cacert "$RUN_DIR/ca.pem" --aws-sigv4 "aws:amz:us-east-1:sqs" --user "$key:$secret" \
  -H 'Content-Type: application/x-amz-json-1.0' -H 'X-Amz-Target: AmazonSQS.CreateQueue' \
  -d '{"QueueName":"doc-facts"}' "https://127.0.0.1:$PORT/" | jq -r .QueueUrl)
# The host changes between emulator versions, in both directions. The docs name these three
# forms. Another form is a new fact.
case "$url" in
  "https://127.0.0.1:$PORT/000000000000/doc-facts" | \
  "https://sqs.us-east-1.localhost:$PORT/000000000000/doc-facts" | \
  "https://sqs.us-east-1.amazonaws.com/000000000000/doc-facts") known="$url" ;;
  *) known="one of the three documented forms" ;;
esac
check "SQS queue URL" "$known" "$url" \
  "the SQS texts in site/index.html, site/llms.txt and examples/typescript/README.md"

names=$(openssl s_client -connect "127.0.0.1:$PORT" </dev/null 2>/dev/null \
  | openssl x509 -noout -ext subjectAltName | grep -oE '(DNS|IP Address):[^, ]+' | LC_ALL=C sort | paste -sd' ')
check "certificate names of the emulator" "DNS:localhost IP Address:0:0:0:0:0:0:0:1 IP Address:127.0.0.1" "$names" \
  "'names only' in README.md, site/index.html and site/llms.txt"

# The size changes a little with each release. More than 5 percent is a wrong fact.
size() { # size <tag> <text in the README table>
  local doc bytes real
  doc=$(grep -F "| This project, $2" README.md | grep -oE '[0-9.]+ GB' | cut -d' ' -f1)
  bytes=$(docker history --human=false --format '{{.Size}}' "$IMAGE:$1" | awk '{s += $1} END {printf "%.0f", s}')
  real=$(awk -v b="$bytes" 'BEGIN {printf "%.2f", b / 1e9}')
  if awk -v d="$doc" -v r="$real" 'BEGIN {x = (r - d) / d; exit !(x <= 0.05 && x >= -0.05)}'; then
    echo "OK: size of $1: $real GB (the docs say $doc GB)"
  else
    echo "FAIL: size of $1: the docs say $doc GB, the image has $real GB. Correct: README.md and site/llms.txt" >&2
    failed=1
  fi
}
# The sizes in the docs are for linux/amd64.
if [ "$(docker image inspect -f '{{.Architecture}}' "$IMAGE:latest")" = amd64 ]; then
  size latest "Amazon Linux"
  size debian "Debian"
  size distroless "distroless"
fi

[ "$failed" -eq 0 ] || exit 1
echo "PASS"
