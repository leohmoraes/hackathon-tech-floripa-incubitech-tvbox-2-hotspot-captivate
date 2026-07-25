#!/usr/bin/env bash
# Compila linux/arm64 a partir de Linux/macOS
set -euo pipefail
cd "$(dirname "$0")"
OUT=dist/linux-arm64
mkdir -p "$OUT/web"
export CGO_ENABLED=0 GOOS=linux GOARCH=arm64
go build -trimpath -ldflags="-s -w" -o "$OUT/agendamento" .
cp -a web/. "$OUT/web/"
cp deploy/agendamento.service deploy/instalar.sh "$OUT/"
chmod +x "$OUT/agendamento" "$OUT/instalar.sh"
echo "Pacote: $OUT"
