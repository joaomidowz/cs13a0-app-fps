#!/usr/bin/env bash
# Gera dist/CS13A0 Client.exe a partir de Linux, macOS ou Windows (Git Bash).
# Precisa do Go 1.22+ e do rsrc:  go install github.com/akavel/rsrc@v0.10.2
set -euo pipefail
cd "$(dirname "$0")"

# Ícone e manifesto (escala de tela, sem pedir administrador) embutidos no .exe.
rsrc -arch amd64 -manifest build/app.manifest -ico build/icon.ico -o rsrc_windows_amd64.syso

go test ./...
GOOS=windows GOARCH=amd64 go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o "dist/CS13A0 Client.exe" .
ls -la dist
