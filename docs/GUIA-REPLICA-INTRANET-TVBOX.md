# Guia de replicação — Intranet offline (TV Box Armbian)

Documento para **replicar do zero** o ambiente de hotspot local + portal cativo + app Go na TV Box.

> **Nota sobre a aplicação:** a stack de rede (driver Wi‑Fi, hostapd, dnsmasq, captive portal, NAT, systemd) é estável. Os **endpoints/rotas do app Go podem mudar** — adapte URLs do QR, redirects do captive e portas conforme a versão atual do binário.

---

## 1. Arquitetura final

```
                    ┌─────────────────────────────────────────┐
  Celular/Tablet    │              TV Box (Armbian)             │
  Wi-Fi "Agendamento"│                                           │
         │          │  wlan-ap  192.168.4.1/24                  │
         │          │     │                                     │
         └──────────┼─────┤  hostapd (AP aberto)                │
                    │     │  dnsmasq (DHCP + DNS captive)       │
                    │     │                                     │
                    │     ├─ :80   captive-portal.py            │
                    │     │         └─ proxy/redirect → :8080   │
                    │     ├─ :8080 agendamento (HTTP painel)    │
                    │     └─ :8443 agendamento (HTTPS form)     │
                    │           ↑ NAT 443→8443 no wlan-ap       │
                    │                                           │
  PC admin (SSH)────┼── end0  192.168.137.41/24                 │
                    └─────────────────────────────────────────┘
```

| Papel | Interface | IP |
| --- | --- | --- |
| Hotspot offline | `wlan-ap` (USB Archer T9UH / RTL8814AU) | `192.168.4.1/24` |
| Admin / SSH | `end0` (Ethernet) | `192.168.137.41/24` (ou DHCP do PC) |

**Importante:** o adaptador USB **não** fica em cliente da rede doméstica ao mesmo tempo. Ele é só AP. Acesso administrativo é pelo cabo (`end0`).

---

## 2. Parâmetros de referência

| Parâmetro | Valor |
| --- | --- |
| SSID | `Agendamento` |
| Segurança Wi‑Fi | Aberta (`nopass`) |
| Canal | 6 (2.4 GHz) |
| IP do AP | `192.168.4.1/24` |
| DHCP | `192.168.4.10` – `192.168.4.100`, lease 12 h |
| DNS local | `sistema.local` → `192.168.4.1` + wildcard `address=/#/192.168.4.1` |
| App HTTP | `:8080` |
| App HTTPS | `:8443` |
| Captive HTTP | `:80` → app `:8080` |
| NAT | `443` → `8443` (só na iface AP) |
| MAC T9UH (exemplo) | `50:3e:aa:23:fc:b6` — **troque pelo MAC real** |

---

## 3. Pré-requisitos de hardware

1. TV Box com **Armbian** (Debian Bookworm / sunxi64 no setup original).
2. Adaptador USB **TP-Link Archer T9UH** (RTL8814AU) ou outro com modo **AP**.
3. Cabo Ethernet (ou tethering) para SSH durante a instalação.
4. Confirmar AP:

```bash
iw list | less
# Procurar: Supported interface modes → AP
```

---

## 4. Driver Wi‑Fi (RTL8814AU)

No host Armbian (kernel precisa casar com headers):

```bash
# Headers da MESMA versão do kernel em execução
uname -r
# Ex.: 6.6.44-current-sunxi64 → pacote Armbian:
#   linux-headers-current-sunxi64=24.8.4
# (use apt-cache show ... | grep Description para achar o match)

apt update
apt install -y --allow-downgrades linux-headers-current-sunxi64=<VERSAO_QUE_CASE_COM_uname>

# Conferir symlink
test -f /lib/modules/$(uname -r)/build/Makefile && echo HEADERS_OK

# Dependências + driver
apt install -y git build-essential dkms bc iw
git clone https://github.com/morrownr/8814au.git /usr/src/8814au
cd /usr/src/8814au
./install-driver.sh NoPrompt

# Preferir 8814au (evitar 88XXau roubar o USB)
printf '%s\n' 'blacklist 88XXau' 'blacklist rtl88XXau' > /etc/modprobe.d/blacklist-88XXau.conf
echo 8814au > /etc/modules-load.d/8814au.conf
modprobe -r 88XXau 2>/dev/null || true
modprobe 8814au
lsusb | grep -i 2357   # Archer T9UH
```

**Pin de kernel:** não faça `apt upgrade` cego do `linux-image`/`linux-headers` sem rebuild do DKMS.

---

## 5. Pacotes da stack de rede

```bash
apt install -y hostapd dnsmasq iptables python3 qrencode openssl
systemctl unmask hostapd
```

---

## 6. Nome estável da interface (`wlan-ap`)

Descubra o MAC:

```bash
ip link
# ou: cat /sys/class/net/<iface>/address
```

Crie `/etc/systemd/network/10-wlan-ap.link` (ajuste o MAC):

```ini
[Match]
MACAddress=50:3e:aa:23:fc:b6

[Link]
Name=wlan-ap
```

NetworkManager — não gerenciar o rádio AP (`/etc/NetworkManager/conf.d/99-unmanage-wlan-ap.conf`):

```ini
[keyfile]
unmanaged-devices=mac:50:3e:aa:23:fc:b6
```

```bash
systemctl reload NetworkManager
# Remover perfis Wi‑Fi cliente que possam reassumir o USB:
nmcli -t -f NAME,TYPE connection show
# nmcli connection delete id <nome>
```

---

## 7. Script e serviço da iface AP

### `/usr/local/sbin/intranet-ap-iface.sh`

```bash
#!/bin/bash
set -euo pipefail
MAC="50:3e:aa:23:fc:b6"   # AJUSTAR
NAME="wlan-ap"
IP="192.168.4.1"

IFACE=$(ip -o link | awk -v m="$MAC" 'BEGIN{IGNORECASE=1} tolower($0) ~ tolower(m) {gsub(":", "", $2); print $2; exit}')
if [ -z "${IFACE:-}" ]; then
  echo "Wi-Fi AP interface with MAC $MAC not found" >&2
  exit 1
fi

if [ "$IFACE" != "$NAME" ]; then
  ip link set "$IFACE" down || true
  ip link set "$IFACE" name "$NAME" 2>/dev/null || NAME="$IFACE"
  IFACE="$NAME"
fi

nmcli device set "$IFACE" managed no 2>/dev/null || true
ip link set "$IFACE" down || true
ip addr flush dev "$IFACE" || true
ip addr add "$IP/24" dev "$IFACE"
ip link set "$IFACE" up

# Mantém configs alinhadas ao nome real
[ -f /etc/hostapd/hostapd.conf ] && sed -i "s/^interface=.*/interface=$IFACE/" /etc/hostapd/hostapd.conf
[ -f /etc/dnsmasq.d/intranet.conf ] && sed -i "s/^interface=.*/interface=$IFACE/" /etc/dnsmasq.d/intranet.conf

echo "AP iface $IFACE ready at $IP/24"
```

```bash
chmod +x /usr/local/sbin/intranet-ap-iface.sh
```

### `/etc/systemd/system/intranet-ap-iface.service`

```ini
[Unit]
Description=Configure intranet Wi-Fi AP interface
Before=hostapd.service dnsmasq.service
After=network-pre.target systemd-udevd.service
Wants=network-pre.target

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/intranet-ap-iface.sh
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
```

---

## 8. hostapd

### `/etc/hostapd/hostapd.conf`

```ini
interface=wlan-ap
driver=nl80211
ssid=Agendamento
country_code=BR
hw_mode=g
channel=6
ieee80211n=1
wmm_enabled=1
macaddr_acl=0
auth_algs=1
ignore_broadcast_ssid=0
```

### `/etc/default/hostapd`

```bash
DAEMON_CONF="/etc/hostapd/hostapd.conf"
```

### `/etc/systemd/system/hostapd.service.d/override.conf`

```ini
[Unit]
After=intranet-ap-iface.service
Requires=intranet-ap-iface.service

[Service]
ExecStartPre=/bin/sleep 1
```

---

## 9. dnsmasq (DHCP + DNS captive)

### `/etc/dnsmasq.d/intranet.conf`

```conf
interface=wlan-ap
bind-interfaces
listen-address=192.168.4.1
except-interface=lo
except-interface=end0

dhcp-range=192.168.4.10,192.168.4.100,255.255.255.0,12h
dhcp-option=3,192.168.4.1
dhcp-option=6,192.168.4.1

domain=local
address=/sistema.local/192.168.4.1
address=/agendamento.local/192.168.4.1
# Captive: qualquer nome → TV Box
address=/#/192.168.4.1

no-resolv
bogus-priv
domain-needed
```

Garantir include no principal (se ainda não existir):

```bash
grep -q '^conf-dir=' /etc/dnsmasq.conf || echo 'conf-dir=/etc/dnsmasq.d/,*.conf' >> /etc/dnsmasq.conf
```

### `/etc/systemd/system/dnsmasq.service.d/override.conf`

```ini
[Unit]
After=intranet-ap-iface.service hostapd.service
Requires=intranet-ap-iface.service

[Service]
ExecStartPre=/bin/sleep 2
```

`systemd-resolved` pode continuar em `127.0.0.53`; o dnsmasq escuta só em `192.168.4.1:53`.

---

## 10. Captive portal (porta 80)

Gateway Python: probes Android/Apple/Windows → redirect para o painel; demais paths → proxy para `127.0.0.1:8080`.

### `/usr/local/sbin/captive-portal.py`

```python
#!/usr/bin/env python3
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import urllib.request
import urllib.error
import sys

UPSTREAM = "http://127.0.0.1:8080"
# Ajuste LANDING se a home do app mudar de path/porta
LANDING = "http://192.168.4.1:8080/"

PROBE_PATHS = {
    "/generate_204", "/gen_204", "/generate204",
    "/hotspot-detect.html", "/library/test/success.html",
    "/connecttest.txt", "/ncsi.txt", "/redirect",
    "/canonical.html", "/success.txt",
    "/kindle-wifi/wifidp.html",
}

HOP_BY_HOP = {
    "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
    "te", "trailers", "transfer-encoding", "upgrade", "host", "content-length",
}


class NoRedirect(urllib.request.HTTPRedirectHandler):
    """Não seguir redirects: o cliente precisa receber Location e Set-Cookie."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


_OPENER = urllib.request.build_opener(NoRedirect)


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        sys.stderr.write("%s - %s\n" % (self.address_string(), fmt % args))

    def _is_probe(self):
        path = self.path.split("?", 1)[0]
        if path in PROBE_PATHS:
            return True
        host = (self.headers.get("Host") or "").lower()
        if any(x in host for x in (
            "connectivitycheck", "clients3.google", "clients.google",
            "captive.apple", "www.msftconnecttest", "www.msftncsi",
            "detectportal.firefox", "network-test.debian",
        )):
            return True
        return False

    def _redirect_landing(self):
        body = (
            b"<html><head><meta http-equiv=\"refresh\" content=\"0;url="
            + LANDING.encode()
            + b"\"></head><body><a href=\""
            + LANDING.encode()
            + b"\">Abrir Agendamento</a></body></html>"
        )
        self.send_response(302)
        self.send_header("Location", LANDING)
        self.send_header("Cache-Control", "no-cache, no-store, must-revalidate")
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _send_upstream(self, code, headers, payload):
        self.send_response(code)
        for k, v in headers.items():
            if k.lower() in HOP_BY_HOP:
                continue
            self.send_header(k, v)
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(payload)

    def _proxy(self):
        url = UPSTREAM + self.path
        data = None
        if self.command in ("POST", "PUT", "PATCH"):
            length = int(self.headers.get("Content-Length") or 0)
            data = self.rfile.read(length) if length else None
        headers = {k: v for k, v in self.headers.items() if k.lower() not in HOP_BY_HOP}
        req = urllib.request.Request(url, data=data, headers=headers, method=self.command)
        try:
            # Não usar urlopen direto: ele segue 302/303 e perde Set-Cookie do login.
            with _OPENER.open(req, timeout=30) as resp:
                payload = resp.read()
                self._send_upstream(resp.status, resp.headers, payload)
        except urllib.error.HTTPError as e:
            payload = e.read()
            self._send_upstream(e.code, e.headers, payload)
        except Exception as e:
            msg = ("Upstream error: %s" % e).encode()
            self.send_response(502)
            self.send_header("Content-Type", "text/plain; charset=utf-8")
            self.send_header("Content-Length", str(len(msg)))
            self.end_headers()
            self.wfile.write(msg)

    def do_GET(self):
        if self._is_probe():
            return self._redirect_landing()
        return self._proxy()

    def do_HEAD(self):
        return self.do_GET()

    def do_POST(self):
        return self._proxy()

    def do_PUT(self):
        return self._proxy()

    def do_DELETE(self):
        return self._proxy()

    def do_OPTIONS(self):
        return self._proxy()


if __name__ == "__main__":
    server = ThreadingHTTPServer(("0.0.0.0", 80), Handler)
    print("captive-portal listening on :80 ->", UPSTREAM, flush=True)
    server.serve_forever()
```

```bash
chmod +x /usr/local/sbin/captive-portal.py
```

### `/etc/systemd/system/captive-portal.service`

```ini
[Unit]
Description=Captive portal gateway (port 80 -> app:8080)
After=network.target agendamento.service
Wants=agendamento.service

[Service]
Type=simple
ExecStart=/usr/bin/python3 /usr/local/sbin/captive-portal.py
Restart=always
RestartSec=2
MemoryMax=64M

[Install]
WantedBy=multi-user.target
```

Se o unit do app **não** se chamar `agendamento.service`, ajuste `After=` / `Wants=`.

---

## 11. NAT HTTPS (`443` → `8443`)

### `/usr/local/sbin/intranet-nat.sh`

```bash
#!/bin/bash
set -euo pipefail
MAC="50:3e:aa:23:fc:b6"   # AJUSTAR
IFACE=$(ip -o link | awk -v m="$MAC" 'BEGIN{IGNORECASE=1} tolower($0) ~ tolower(m) {gsub(":", "", $2); print $2; exit}')
iptables -t nat -C PREROUTING -i "$IFACE" -p tcp --dport 443 -j REDIRECT --to-ports 8443 2>/dev/null \
  || iptables -t nat -A PREROUTING -i "$IFACE" -p tcp --dport 443 -j REDIRECT --to-ports 8443
echo "NAT 443->8443 on $IFACE"
```

```bash
chmod +x /usr/local/sbin/intranet-nat.sh
```

### `/etc/systemd/system/intranet-nat.service`

```ini
[Unit]
Description=Intranet NAT redirects for captive AP
After=intranet-ap-iface.service
Requires=intranet-ap-iface.service

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/intranet-nat.sh
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
```

---

## 12. Aplicação Go (referência — endpoints podem mudar)

Layout típico:

- Binário / dados: `/opt/agendamento/`
- Unit: `/etc/systemd/system/agendamento.service`
- Variáveis comuns: `PORT=8080`, `TLS_PORT=8443`, `APP_DIR=...`, `STAFF_PASSWORD=...`

Exemplo de unit (adapte paths/envs à versão atual):

```ini
[Unit]
Description=Servidor de Agendamento (posto / TV Box)
After=network-online.target intranet-ap-iface.service
Wants=network-online.target intranet-ap-iface.service

[Service]
Type=simple
User=agendamento
Group=agendamento
WorkingDirectory=/opt/agendamento
ExecStart=/opt/agendamento/agendamento
Restart=always
RestartSec=3
Environment=PORT=8080
Environment=TLS_PORT=8443
Environment=APP_DIR=/opt/agendamento
Environment=PUBLIC_HTTPS_URL=https://192.168.4.1
LimitNOFILE=4096
MemoryMax=256M

[Install]
WantedBy=multi-user.target
```

### URLs / QR (ajustar se os paths mudarem)

Na implantação original:

| Uso | URL |
| --- | --- |
| Painel / QR na TV | `http://192.168.4.1:8080/` |
| Formulário (câmera / HTTPS) | `https://192.168.4.1:8443/formulario` |
| Portal cativo | `http://192.168.4.1/` ou `http://sistema.local/` |

O app **detecta o IP pela primeira interface privada** (costuma cair no `end0` = `192.168.137.41`, que o celular do hotspot não alcança). Fixe o endereço com `PUBLIC_HTTPS_URL=https://192.168.4.1` na unit: ela alimenta o botão do painel, o QR gerado pelo app e o destino do redirect. Como o NAT `443→8443` já está ativo na iface do AP, a URL pode ir sem porta.

O app também redireciona `/formulario` de HTTP para essa URL (`FORCE_HTTPS_FORM=true`, padrão). O `LANDING` do captive deve continuar em **HTTP** — o mini‑browser do portal cativo não deixa aceitar certificado autoassinado e trava a tela. O salto para HTTPS acontece só quando o usuário toca no botão do formulário.

Gerar QRs (exemplo):

```bash
qrencode -o /opt/agendamento/web/static/qr-wifi.png -s 8 -m 2 \
  'WIFI:S:Agendamento;T:nopass;;'

# Ajuste o path do formulário se a app mudou o endpoint
qrencode -o /opt/agendamento/web/static/qr-formulario.png -s 8 -m 2 \
  'https://192.168.4.1:8443/formulario'
```

### Certificado TLS (SAN)

```bash
CERTDIR=/opt/agendamento/data/certs
mkdir -p "$CERTDIR"
cat > /tmp/san.cnf << 'EOF'
[req]
default_bits = 2048
prompt = no
default_md = sha256
distinguished_name = dn
x509_extensions = v3_req
[dn]
CN = 192.168.4.1
O = Agendamento Local
C = BR
[v3_req]
subjectAltName = @alt_names
basicConstraints = CA:FALSE
keyUsage = digitalSignature, keyEncipherment
extendedKeyUsage = serverAuth
[alt_names]
IP.1 = 192.168.4.1
IP.2 = 192.168.137.41
DNS.1 = sistema.local
DNS.2 = agendamento.local
DNS.3 = localhost
EOF
openssl req -x509 -nodes -newkey rsa:2048 \
  -keyout "$CERTDIR/key.pem" -out "$CERTDIR/cert.pem" \
  -days 3650 -config /tmp/san.cnf
chown -R agendamento:agendamento "$CERTDIR"
# Reinicie o serviço do app após trocar o cert
```

Celulares precisam **aceitar o aviso de certificado** (self‑signed) para liberar a câmera.

Atualize também `LANDING` em `captive-portal.py` se a home mudar.

---

## 13. Logs e boot

```bash
mkdir -p /etc/systemd/journald.conf.d
cat > /etc/systemd/journald.conf.d/size.conf << 'EOF'
[Journal]
SystemMaxUse=50M
RuntimeMaxUse=20M
EOF
systemctl restart systemd-journald
```

Ativar tudo:

```bash
systemctl daemon-reload
systemctl enable --now intranet-ap-iface hostapd dnsmasq captive-portal intranet-nat agendamento
```

Ordem esperada no boot: `intranet-ap-iface` → `hostapd` → `dnsmasq` → `agendamento` → `captive-portal` / `intranet-nat`.

### Relógio offline (`fake-hwclock`)

O RTC do SoC (`sun6i-rtc`) **não guarda hora** sem bateria: no cold boot volta para 1970. Sem internet no hotspot, o NTP não corrige.

Pacote Debian `fake-hwclock` já restaura a última hora salva no boot e grava no shutdown limpo. Há também `/etc/cron.hourly/fake-hwclock`. Para não perder horas demais em queda brusca de energia, grave a cada 5 minutos:

```ini
# /etc/systemd/system/fake-hwclock-save.service
[Unit]
Description=Save system clock via fake-hwclock
Documentation=man:fake-hwclock(8)

[Service]
Type=oneshot
ExecStart=/sbin/fake-hwclock save
```

```ini
# /etc/systemd/system/fake-hwclock-save.timer
[Unit]
Description=Save system clock every 5 minutes (TV Box without battery RTC)

[Timer]
OnBootSec=2min
OnUnitActiveSec=5min
AccuracySec=30s
Persistent=true
Unit=fake-hwclock-save.service

[Install]
WantedBy=timers.target
```

```bash
systemctl daemon-reload
systemctl enable --now fake-hwclock-save.timer
# Conferir: systemctl list-timers fake-hwclock-save.timer
# Arquivo: /etc/fake-hwclock.data
```

Limite: após dias desligada, a hora volta para a **última gravação** (pode atrasar). Com o cabo de admin e ICS no PC, o NTP corrige enquanto houver internet.

---

## 14. Checklist de validação

```bash
systemctl is-active intranet-ap-iface hostapd dnsmasq captive-portal intranet-nat agendamento
iw dev                    # type AP, ssid Agendamento
ip -br addr show wlan-ap  # 192.168.4.1/24
ss -tlnp | grep -E ':80|:8080|:8443|:53'
curl -sI http://127.0.0.1/generate_204   # 302 → LANDING
curl -sI http://127.0.0.1:8080/          # 200 (ou path atual da home)
```

No celular:

1. Ver SSID **Agendamento** e conectar (sem senha).
2. Aceitar “rede sem internet”.
3. Abrir portal / `http://192.168.4.1:8080/` (ou URL atual).
4. Abrir formulário HTTPS e aceitar certificado.
5. **Cold boot:** desligar da tomada, ligar, conferir serviços e associação Wi‑Fi.

---

## 15. Troubleshooting rápido

| Sintoma | O que checar |
| --- | --- |
| Sem SSID | `journalctl -u hostapd -e`; iface `wlan-ap` up; driver `lsmod \| grep 8814` |
| Associa sem IP | `journalctl -u dnsmasq -e`; `listen-address=192.168.4.1` |
| DNS porta 53 busy | dnsmasq deve escutar só no IP do AP, não em `0.0.0.0` |
| NM “rouba” o USB | `unmanaged-devices` + apagar conexões `802-11-wireless` |
| Portal não abre | `captive-portal` ativo; `LANDING`/`UPSTREAM` corretos |
| QR aponta IP errado | App detecta `end0`; definir `PUBLIC_HTTPS_URL=https://192.168.4.1` na unit |
| Câmera bloqueada | HTTPS + aceitar cert; SAN com `192.168.4.1`. O formulário cai no botão da câmera nativa quando o `getUserMedia` falha |
| Portal cativo trava em tela branca | `LANDING` apontando para HTTPS autoassinado; volte o `LANDING` para `http://192.168.4.1:8080/` |
| Login `/adm` pelo `:80` não entra (senha correta) | Proxy do captive seguindo redirect e perdendo `Set-Cookie`; use o `NoRedirect` no `captive-portal.py` (ou acesse `http://192.168.4.1:8080/adm`) |
| Data/hora errada após cold boot | RTC sem bateria; conferir `fake-hwclock` + timer `fake-hwclock-save.timer`; com cabo admin + ICS o NTP sincroniza |
| Kernel upgrade quebrou Wi‑Fi | Reinstalar headers casados + `./install-driver.sh NoPrompt` |

---

## 16. Arquivos criados (mapa)

| Caminho | Função |
| --- | --- |
| `/etc/systemd/network/10-wlan-ap.link` | Nome estável `wlan-ap` |
| `/etc/NetworkManager/conf.d/99-unmanage-wlan-ap.conf` | NM ignora o USB AP |
| `/usr/local/sbin/intranet-ap-iface.sh` | IP `192.168.4.1` |
| `/etc/systemd/system/intranet-ap-iface.service` | oneshot no boot |
| `/etc/hostapd/hostapd.conf` | Hotspot |
| `/etc/dnsmasq.d/intranet.conf` | DHCP + DNS captive |
| `/usr/local/sbin/captive-portal.py` | Gateway `:80` |
| `/etc/systemd/system/captive-portal.service` | Serviço captive |
| `/usr/local/sbin/intranet-nat.sh` | `443→8443` |
| `/etc/systemd/system/intranet-nat.service` | NAT no boot |
| `/etc/systemd/system/fake-hwclock-save.service` | Grava hora atual em `/etc/fake-hwclock.data` |
| `/etc/systemd/system/fake-hwclock-save.timer` | Dispara a gravação a cada 5 min |
| `/etc/modprobe.d/blacklist-88XXau.conf` | Evita driver errado |
| `/etc/modules-load.d/8814au.conf` | Autoload módulo |
| `/etc/systemd/journald.conf.d/size.conf` | Limite de logs |

---

## 17. O que NÃO faz parte deste guia (app)

- Lógica de negócio, banco, staff, uploads.
- Paths HTTP/HTTPS **específicos** após evoluções do binário Go.
- Build/CI do app.

Ao atualizar o app: redecontinua igual; revise só `LANDING`/`UPSTREAM`, QRs, template da home e portas do unit systemd.
