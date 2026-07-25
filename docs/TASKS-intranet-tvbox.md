# Checklist: Intranet Offline na TV Box

> **Objetivo:** TV Box Armbian como servidor web offline + hotspot Wi-Fi local, acesso via QR Code / portal cativo.
>
> **Host:** `tvbox` · Armbian · kernel `6.6.44-current-sunxi64` · Admin Ethernet `192.168.137.41` (`end0`)
>
> **Guia completo para replicar:** [GUIA-REPLICA-INTRANET-TVBOX.md](./GUIA-REPLICA-INTRANET-TVBOX.md)

---

## Estado (2026-07-25)

**IMPLEMENTADO E ATIVO** — tablet já associou (`192.168.4.97`, Tab-S10-Lite).

| Serviço | Status |
| --- | --- |
| `intranet-ap-iface` | active (enabled) |
| `hostapd` SSID `Agendamento` | active (enabled) |
| `dnsmasq` DHCP/DNS | active (enabled) |
| `captive-portal` `:80` | active (enabled) |
| `intranet-nat` `443→8443` | active (enabled) |
| `agendamento` `:8080`/`:8443` | active |

---

## Decisões

| Tema | Escolha |
| --- | --- |
| Rádio AP | USB T9UH → iface estável `wlan-ap` |
| Stack | hostapd + dnsmasq + captive Python `:80` → app `:8080` |
| SSID | `Agendamento` (aberta / nopass) |
| IP AP | `192.168.4.1/24` |
| App | Go `agendamento` (já existente) |

---

## Fase 0–1 — Hardware / Linux

- [x] Armbian + eMMC
- [x] Driver `8814au` DKMS
- [x] Modo AP confirmado
- [x] Interface renomeada `wlan-ap` (udev/systemd.link por MAC)

## Fase 2 — Hotspot

- [x] NM unmanaged no MAC do T9UH
- [x] IP `192.168.4.1/24`
- [x] hostapd SSID `Agendamento` canal 6
- [x] Cliente real associado (DHCP ok)

## Fase 3 — DHCP / DNS

- [x] dnsmasq range `192.168.4.10–100`
- [x] `sistema.local` / wildcard → `192.168.4.1`
- [x] Sem conflito com systemd-resolved (listen só em `192.168.4.1`)

## Fase 4 — App + captive

- [x] App na `:8080` / TLS `:8443`
- [x] Captive `:80` (probes → redirect painel)
- [x] NAT `443→8443` no AP
- [x] Template/QR apontando `https://192.168.4.1:8443/formulario`
- [x] Cert TLS com SAN `192.168.4.1` + `sistema.local`

## Fase 5 — QR / UX

- [x] QR formulário: `/opt/agendamento/web/static/qr-formulario.png`
- [x] QR Wi-Fi: `/opt/agendamento/web/static/qr-wifi.png` (`WIFI:S:Agendamento;T:nopass;;`)
- [ ] Validar fluxo completo iOS (além do Android/tablet já visto)

## Fase 6 — Resiliência

- [x] services enabled no boot
- [x] journald `SystemMaxUse=50M`
- [ ] Cold boot (tirar da tomada) — **pendente teste manual**

---

## Como usar

1. Celular: conectar Wi-Fi **Agendamento** (sem senha)
2. Aceitar “rede sem internet”
3. Abrir portal ou ir a `http://192.168.4.1:8080/` / `https://192.168.4.1:8443/formulario`
4. Aceitar certificado autoassinado (câmera)
5. Painel TV: preferir `http://192.168.4.1:8080/` ou `http://192.168.137.41:8080/`

Admin SSH: `root@192.168.137.41` (cabo `end0`).

---

## Parâmetros

| Parâmetro | Valor |
| --- | --- |
| IP AP | `192.168.4.1/24` |
| IP admin | `192.168.137.41/24` |
| DHCP | `192.168.4.10`–`100` |
| SSID | `Agendamento` |
| Domínio | `sistema.local` |
| HTTP painel | `8080` (captive em `80`) |
| HTTPS form | `8443` (NAT `443`) |
