#!/usr/bin/env bash
# Downloads the pinned third-party parts into .tools/ and models/ and checks their SHA-256.
# Nothing is installed system-wide. DOGGOFON_PLATFORM is darwin-arm64 (default) or linux-amd64 / linux-arm64 (container).
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .tools models

GO2RTC=1.11.0 # also in licenses.sh
ORT=1.32.0

case "${DOGGOFON_PLATFORM:-darwin-arm64}" in
darwin-arm64)
  G=go2rtc_darwin_arm64 GSUM=9f05e7997efe15305b4287894925d0c422a3b98b685f741be711f265d509dbaf
  O=osx-arm64 OSUM=8ddca23f532b9d4fbb279ba9b08dab6c0ac94fdc9aec2eb44a1db7049216c043
  LIB=libonnxruntime.$ORT.dylib LIBOUT=libonnxruntime.dylib ;;
linux-amd64)
  G=go2rtc_linux_amd64 GSUM=74935ae97526ed80380acb4e494f9f9799e7921f2bfd7393d0562df590f2b5ed
  O=linux-x64 OSUM=bb169b7e374731730d2ae406fb39de7be4b315f413a9132efe896261c31bb503
  LIB=libonnxruntime.so.$ORT LIBOUT=libonnxruntime.so ;;
linux-arm64)
  G=go2rtc_linux_arm64 GSUM=c0d8a9398ec4e2b2ebf0c3de8b0e86545e2bc29bdd9344a41ecd05866ae063c1
  O=linux-aarch64 OSUM=81a46251dd90da4122f4b9ceb4433f836fbc79ee1eddffca7c09033af81a1939
  LIB=libonnxruntime.so.$ORT LIBOUT=libonnxruntime.so ;;
*) echo "unknown DOGGOFON_PLATFORM" >&2; exit 1 ;;
esac

# macOS has shasum, slim Linux images only sha256sum.
check() { if command -v sha256sum >/dev/null; then sha256sum -c -; else shasum -a 256 -c -; fi >/dev/null 2>&1; }

fetch() { # url sha256 target
  if [ -f "$3" ] && echo "$2  $3" | check; then return; fi
  echo "fetching $(basename "$3")"
  curl -fsSL -o "$3.part" "$1"
  echo "$2  $3.part" | check || { echo "checksum mismatch: $1" >&2; rm -f "$3.part"; exit 1; }
  mv "$3.part" "$3"
}

fetch "https://github.com/AlexxIT/go2rtc/releases/download/v$GO2RTC/$G.tar.gz" \
  $GSUM .tools/go2rtc.tgz
fetch "https://github.com/microsoft/onnxruntime/releases/download/v$ORT/onnxruntime-$O-$ORT.tgz" \
  $OSUM .tools/onnxruntime.tgz
# Google's YAMNet (Apache-2.0), converted to ONNX.
fetch "https://huggingface.co/audiomagic/yamnet-onnx/resolve/main/yamnet.onnx" \
  d3835ffbbd4a1bb3e777f0ca217b5007907f5171dd5d17c4236b95b2af8f908e models/yamnet.onnx
# Megvii's YOLOX-Tiny (Apache-2.0), finds dogs and people.
fetch "https://github.com/Megvii-BaseDetection/YOLOX/releases/download/0.1.1rc0/yolox_tiny.onnx" \
  427cc366d34e27ff7a03e2899b5e3671425c262ea2291f88bb942bc1cc70b0f7 models/yolox_tiny.onnx

tar xzf .tools/go2rtc.tgz -C .tools && mv ".tools/$G" .tools/go2rtc
tar xzf .tools/onnxruntime.tgz -C .tools --strip-components=2 "onnxruntime-$O-$ORT/lib/$LIB"
mv ".tools/$LIB" ".tools/$LIBOUT"

# ThroughTek's library for Furbo cameras, which only exists for amd64; only with DOGGOFON_FURBO=1, see NOTICE.
if [ "${DOGGOFON_PLATFORM:-}" = linux-amd64 ] && [ "${DOGGOFON_FURBO:-0}" = 1 ]; then
  fetch "https://raw.githubusercontent.com/mrlt8/docker-wyze-bridge/bf893749b748f142199c9bce14fac44f8a661d6e/app/lib/lib.amd64" \
    f7ec63dcb589e1b6bf0b8921af80d9d29ea0ddc4b2437170cbec28b08faa516e .tools/libIOTCAPIs_ALL.so
fi
echo "ready"
