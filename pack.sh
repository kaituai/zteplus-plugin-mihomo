#!/usr/bin/env bash
set -euo pipefail
umask 077

# Official-style build & pack script (Linux / macOS / Git Bash with xz installed).
# Uses MetaCubeX/mihomo official linux-arm64 release + ZTEPlus cmd/rpkg (when ZTEPLUS_ROOT is set)
# and falls back to tools/pack_rpkg.py otherwise.

PLUGIN_DIR="$(cd "$(dirname "$0")" && pwd)"
OUT_PKG="${1:-${PLUGIN_DIR}/dist/mihomo-arm64.rpkg}"
MIHOMO_VERSION="${MIHOMO_VERSION:-v1.19.36}"
MIHOMO_GZ="mihomo-linux-arm64-${MIHOMO_VERSION}.gz"
MIHOMO_URL="https://github.com/MetaCubeX/mihomo/releases/download/${MIHOMO_VERSION}/${MIHOMO_GZ}"

export CGO_ENABLED=0 GOTELEMETRY=off

mkdir -p "${PLUGIN_DIR}/.cache" "${PLUGIN_DIR}/build"
cd "${PLUGIN_DIR}"

# 1. Fetch & cache upstream mihomo ARM64 binary
if [ ! -f ".cache/${MIHOMO_GZ}" ]; then
  echo "Downloading ${MIHOMO_URL} ..."
  if command -v curl >/dev/null 2>&1; then
    curl -fSL --retry 3 -o ".cache/${MIHOMO_GZ}" "${MIHOMO_URL}"
  else
    wget -O ".cache/${MIHOMO_GZ}" "${MIHOMO_URL}"
  fi
fi

MIHOMO_RAW=".cache/mihomo-${MIHOMO_VERSION}-arm64"
if [ ! -f "${MIHOMO_RAW}" ]; then
  gzip -dc ".cache/${MIHOMO_GZ}" > "${MIHOMO_RAW}.tmp"
  mv "${MIHOMO_RAW}.tmp" "${MIHOMO_RAW}"
  chmod 0755 "${MIHOMO_RAW}"
fi

# 2. Cross-compile companion (pure Go static ARM64 ELF, injecting buildID from manifest.json)
BUILD_ID="$(python3 -c 'import json; m=json.load(open("manifest.json", encoding="utf-8")); print(f"{m[\"version\"]}-r{m[\"revision\"]}")')"
GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false \
  -ldflags="-s -w -X main.buildID=${BUILD_ID}" -o build/companion-arm64 ./cmd/mihomo

# 3. Compress with bounded 2MiB dictionary (mandatory for router cgroup unpack memory limits)
xz -9e --lzma2=dict=2MiB --check=crc32 -c build/companion-arm64 > build/companion.xz
xz -9e --lzma2=dict=2MiB --check=crc32 -c "${MIHOMO_RAW}" > build/mihomo.xz

chmod 0755 bin/run.sh scripts/*.sh

# 4. Pack via official cmd/rpkg if ZTEPLUS_ROOT is provided; otherwise run pure-Python RPKG builder
if [ -n "${ZTEPLUS_ROOT:-}" ] && [ -d "${ZTEPLUS_ROOT}/src/zteplus/cmd/rpkg" ]; then
  scratch="$(mktemp -d)"
  trap 'rm -rf -- "${scratch}"' EXIT
  (cd "${ZTEPLUS_ROOT}/src/zteplus" && go build -trimpath -o "${scratch}/rpkg" ./cmd/rpkg)
  pack_args=(
    pack -manifest "${PLUGIN_DIR}/manifest.json" -format tar
    -asset "bin/run.sh=${PLUGIN_DIR}/bin/run.sh"
    -asset "scripts/down.sh=${PLUGIN_DIR}/scripts/down.sh"
    -asset "scripts/net_up.sh=${PLUGIN_DIR}/scripts/net_up.sh"
    -asset "scripts/net_down.sh=${PLUGIN_DIR}/scripts/net_down.sh"
    -asset "scripts/status.sh=${PLUGIN_DIR}/scripts/status.sh"
    -asset "ui-schema.json=${PLUGIN_DIR}/ui-schema.json"
    -asset "README.md=${PLUGIN_DIR}/README.md"
    -asset "bin/companion.xz=${PLUGIN_DIR}/build/companion.xz"
    -asset "bin/mihomo.xz=${PLUGIN_DIR}/build/mihomo.xz"
    -out "${OUT_PKG}"
  )
  if [ -n "${RPKG_KEY:-}" ]; then pack_args+=(-key "${RPKG_KEY}"); fi
  "${scratch}/rpkg" "${pack_args[@]}"
  "${scratch}/rpkg" verify -in "${OUT_PKG}" || true
else
  mkdir -p build/py_stage/bin build/py_stage/scripts
  cp manifest.json ui-schema.json README.md build/py_stage/
  cp bin/run.sh build/py_stage/bin/run.sh
  cp scripts/*.sh build/py_stage/scripts/
  # Delegate to pack_rpkg.py so file digests and signatures are computed identically
  python3 tools/pack_rpkg.py --out "${OUT_PKG}" ${RPKG_KEY:+--key "${RPKG_KEY}"}
fi

python3 -I tools/verify_rpkg.py --in "${OUT_PKG}" ${RPKG_PUB:+--pub "${RPKG_PUB}"}
echo "Built and verified: ${OUT_PKG}"
