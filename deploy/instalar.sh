#!/usr/bin/env bash
# Instala o pacote na TV Box Armbian (rode com sudo)
set -euo pipefail

SRC="$(cd "$(dirname "$0")" && pwd)"
DEST=/opt/agendamento

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Execute com sudo: sudo bash instalar.sh"
  exit 1
fi

ARCH="$(uname -m)"
if [[ "$ARCH" != "aarch64" && "$ARCH" != "arm64" ]]; then
  echo "Aviso: arquitetura atual é $ARCH (esperado aarch64/arm64)."
fi

id agendamento &>/dev/null || useradd --system --home "$DEST" --shell /usr/sbin/nologin agendamento

mkdir -p "$DEST/data" "$DEST/uploads" "$DEST/web"
install -m 755 "$SRC/agendamento" "$DEST/agendamento"
cp -a "$SRC/web/." "$DEST/web/"
chown -R agendamento:agendamento "$DEST"

install -m 644 "$SRC/agendamento.service" /etc/systemd/system/agendamento.service
systemctl daemon-reload
systemctl enable agendamento.service
systemctl restart agendamento.service

# Firewall (se ufw estiver ativo)
if command -v ufw >/dev/null && ufw status | grep -q "Status: active"; then
  ufw allow 8080/tcp || true
  ufw allow 8443/tcp || true
fi

IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
echo ""
echo "Instalado em $DEST"
echo "Status: systemctl status agendamento"
echo "Painel TV: http://${IP:-IP}:8080"
echo "Formulário (câmera): https://${IP:-IP}:8443/formulario"
echo "Staff: http://${IP:-IP}:8080/funcionarias"
echo ""
echo "Altere a senha em /etc/systemd/system/agendamento.service (STAFF_PASSWORD)"
echo "depois: sudo systemctl daemon-reload && sudo systemctl restart agendamento"
