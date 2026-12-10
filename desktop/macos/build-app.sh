#!/usr/bin/env bash
set -euo pipefail

# Builds native Unburn.app (SwiftUI MenuBarExtra + bundled local Go daemon) on macOS 13+.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/../.." && pwd)"
OUT_APP="${1:-$ROOT_DIR/dist/Unburn.app}"

echo "Building SwiftUI MenuBarExtra..."
cd "$SCRIPT_DIR"
swift build -c release
BIN_PATH="$(swift build -c release --show-bin-path)/UnburnMenuBar"

echo "Packaging $OUT_APP..."
rm -rf "$OUT_APP"
mkdir -p "$OUT_APP/Contents/MacOS" "$OUT_APP/Contents/Resources"
cp "$BIN_PATH" "$OUT_APP/Contents/MacOS/UnburnMenuBar"
cp "$SCRIPT_DIR/Info.plist" "$OUT_APP/Contents/Info.plist"

if [ -f "$ROOT_DIR/dist/unburn-darwin-arm64" ] && [ "$(uname -m)" = "arm64" ]; then
  cp "$ROOT_DIR/dist/unburn-darwin-arm64" "$OUT_APP/Contents/Resources/unburn"
  chmod +x "$OUT_APP/Contents/Resources/unburn"
elif [ -f "$ROOT_DIR/dist/unburn-darwin-amd64" ]; then
  cp "$ROOT_DIR/dist/unburn-darwin-amd64" "$OUT_APP/Contents/Resources/unburn"
  chmod +x "$OUT_APP/Contents/Resources/unburn"
fi

echo "Done: $OUT_APP"
