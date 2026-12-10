#!/usr/bin/env sh
set -eu

REPO="ArturInspector/unburn"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported arch: $ARCH"; exit 1 ;;
esac

BIN_DIR="$HOME/.local/bin"
mkdir -p "$BIN_DIR"
TARGET="$BIN_DIR/unburn"
URL="https://github.com/$REPO/releases/latest/download/unburn-${OS}-${ARCH}"

echo "🔥 Installing UNBURN ($OS/$ARCH)..."
if curl -fsSL "$URL" -o "$TARGET" 2>/dev/null && [ -s "$TARGET" ]; then
  chmod +x "$TARGET"
else
  echo "No prebuilt release found yet — building locally from source..."
  TMP_DIR="$(mktemp -d)"
  trap 'rm -rf "$TMP_DIR"' EXIT
  git clone --depth 1 "https://github.com/$REPO.git" "$TMP_DIR/unburn"
  mkdir -p "$HOME/.unburn/extension"
  cp -R "$TMP_DIR/unburn/extension/." "$HOME/.unburn/extension/"
  export PATH="$HOME/.local/go/bin:/usr/local/go/bin:/opt/homebrew/bin:$PATH"
  (cd "$TMP_DIR/unburn" && CGO_ENABLED=0 go build -ldflags="-s -w" -o "$TARGET" ./cmd/unburn)
  chmod +x "$TARGET"
fi

"$TARGET" install
"$TARGET" audit
echo ""
echo "Dashboard: http://127.0.0.1:4242"
echo "Chrome/Brave Extension folder: $HOME/.unburn/extension"
