#!/usr/bin/env bash
# GodseonSync Windows MSIX 패키징 스크립트.
#   scripts/pack-msix.sh [--stage-only]
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
STAGE_ONLY=0
if [ "${1:-}" = "--stage-only" ]; then
  STAGE_ONLY=1
fi

RAW_VER="${VERSION:-$(git -C "$ROOT_DIR" describe --tags --always 2>/dev/null || echo 0.0.0)}"
RAW_VER="${RAW_VER#v}"
NUM_VER="$(printf '%s' "$RAW_VER" | sed -E 's/^([0-9]+\.[0-9]+\.[0-9]+).*$/\1/')"
if ! printf '%s' "$NUM_VER" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "Invalid semver for MSIX: $RAW_VER" >&2
  exit 1
fi
MSIX_VER="${NUM_VER}.0"

IDENTITY_NAME="${MSSTORE_IDENTITY_NAME:-GodSeon.GodseonSync}"
PUBLISHER="${MSSTORE_PUBLISHER:-CN=FDAF052C-817C-4BBA-BD93-DF5BDCD10A92}"
PUBLISHER_DISPLAY_NAME="${MSSTORE_PUBLISHER_DISPLAY_NAME:-GodSeon}"

STAGE_DIR="$ROOT_DIR/build/msix-stage"
rm -rf "$STAGE_DIR"
mkdir -p "$STAGE_DIR/Assets"

if [ "$STAGE_ONLY" -eq 0 ]; then
  BIN_DIR="$ROOT_DIR/build/windows-amd64"
  if [ ! -f "$BIN_DIR/GodseonSync.exe" ]; then
    echo "App binary not found: $BIN_DIR/GodseonSync.exe" >&2
    exit 1
  fi
  cp "$BIN_DIR/GodseonSync.exe" "$STAGE_DIR/GodseonSync.exe"
  cp "$BIN_DIR/LICENSE.txt" "$STAGE_DIR/LICENSE.txt"
  cp "$BIN_DIR/THIRD_PARTY_LICENSES.txt" "$STAGE_DIR/THIRD_PARTY_LICENSES.txt"
fi

cp "$ROOT_DIR"/packaging/windows/assets/*.png "$STAGE_DIR/Assets/"

sed \
  -e "s|__IDENTITY_NAME__|${IDENTITY_NAME}|g" \
  -e "s|__PUBLISHER__|${PUBLISHER}|g" \
  -e "s|__PUBLISHER_DISPLAY_NAME__|${PUBLISHER_DISPLAY_NAME}|g" \
  -e "s|__VERSION__|${MSIX_VER}|g" \
  "$ROOT_DIR/packaging/windows/AppxManifest.xml" > "$STAGE_DIR/AppxManifest.xml"

if [ "$STAGE_ONLY" -eq 1 ]; then
  echo "Staged MSIX manifest ($MSIX_VER) at $STAGE_DIR"
  exit 0
fi

MAKEAPPX="${MAKEAPPX:-$(ls -1 "/c/Program Files (x86)/Windows Kits/10/bin"/10.*/x64/makeappx.exe 2>/dev/null | sort -V | tail -n 1 || true)}"
if [ -z "$MAKEAPPX" ] || [ ! -f "$MAKEAPPX" ]; then
  echo "makeappx.exe not found under Windows Kits 10" >&2
  exit 1
fi
MAKEPRI="${MAKEPRI:-$(dirname "$MAKEAPPX")/makepri.exe}"
if [ ! -f "$MAKEPRI" ]; then
  echo "makepri.exe not found next to makeappx.exe: $MAKEPRI" >&2
  exit 1
fi

mkdir -p "$ROOT_DIR/dist"
OUT_MSIX="$ROOT_DIR/dist/GodseonSync-${RAW_VER}-x64.msix"
STAGE_WIN="$(cygpath -w "$STAGE_DIR")"
OUT_WIN="$(cygpath -w "$OUT_MSIX")"
PRI_CFG="$ROOT_DIR/build/priconfig.xml"
PRI_CFG_WIN="$(cygpath -w "$PRI_CFG")"

# targetsize · altform-unplated / altform-lightunplated 타일 한정자를 resources.pri 로 인덱싱해
# Windows 11 작업표시줄·시작 메뉴에 시스템 강조색 사각형 플레이트가 깔리지 않게 한다.
MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*' "$MAKEPRI" createconfig /cf "$PRI_CFG_WIN" /dq ko-KR /o
MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*' "$MAKEPRI" new /pr "$STAGE_WIN" /cf "$PRI_CFG_WIN" /mn "$STAGE_WIN\\AppxManifest.xml" /of "$STAGE_WIN\\resources.pri" /o
rm -f "$PRI_CFG"

MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*' "$MAKEAPPX" pack /v /o /d "$STAGE_WIN" /p "$OUT_WIN"
echo "Packed MSIX: $OUT_MSIX"
