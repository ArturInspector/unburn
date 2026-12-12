#!/usr/bin/env bash
set -euo pipefail

APP_NAME="${UNBURN_FLY_APP:-unburn-market}"
REGION="${UNBURN_FLY_REGION:-sjc}"

if ! command -v flyctl >/dev/null 2>&1; then
  echo "Install Fly CLI first: curl -L https://fly.io/install.sh | sh"
  exit 1
fi

if ! flyctl status -a "$APP_NAME" >/dev/null 2>&1; then
  flyctl apps create "$APP_NAME"
fi

if ! flyctl volumes list -a "$APP_NAME" 2>/dev/null | grep -q unburn_market_data; then
  flyctl volumes create unburn_market_data --region "$REGION" --size 1 -a "$APP_NAME" --yes
fi

flyctl deploy --app "$APP_NAME" --ha=false

echo "Deployed: https://${APP_NAME}.fly.dev"
echo "Attach custom domain (e.g. w.ai): flyctl certs add w.ai -a ${APP_NAME}"
