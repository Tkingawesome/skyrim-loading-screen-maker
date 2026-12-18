#!/usr/bin/env sh
# Builds the Windows exe from Linux or macOS. Needs Go 1.23 or newer.
#   ./build.sh 1.0.0
#   ./build.sh dev      # runs the UI at http://127.0.0.1:8765 for development
set -e
if [ "$1" = "dev" ]; then exec go run . -addr 127.0.0.1:8765; fi
VERSION="${1:-0.0.0}"
go test ./...
go run ./tools/winres -version "$VERSION"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags "-H windowsgui -s -w -X main.version=$VERSION" -o dist/LoadingScreenMaker.exe .
echo "Built dist/LoadingScreenMaker.exe"
