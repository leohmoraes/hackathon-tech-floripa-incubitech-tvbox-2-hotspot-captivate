# Compila binário linux/arm64 para TV Box Armbian (sem CGO — SQLite puro Go)
$ErrorActionPreference = "Stop"
$env:PATH = "$env:LOCALAPPDATA\go\bin;C:\Program Files\Go\bin;$env:PATH"

$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $Root

$OutDir = Join-Path $Root "dist\linux-arm64"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
New-Item -ItemType Directory -Force -Path (Join-Path $OutDir "web") | Out-Null

Write-Host "Compilando linux/arm64 (CGO_ENABLED=0)..."
$env:CGO_ENABLED = "0"
$env:GOOS = "linux"
$env:GOARCH = "arm64"
go build -trimpath -ldflags="-s -w" -o (Join-Path $OutDir "agendamento") .

Copy-Item -Recurse -Force (Join-Path $Root "web\*") (Join-Path $OutDir "web\")
Copy-Item -Force (Join-Path $Root "deploy\agendamento.service") (Join-Path $OutDir "agendamento.service")
Copy-Item -Force (Join-Path $Root "deploy\instalar.sh") (Join-Path $OutDir "instalar.sh")

# Evita CRLF no script shell (Armbian)
$instalar = Get-Content (Join-Path $OutDir "instalar.sh") -Raw
$instalar = $instalar -replace "`r`n", "`n"
[IO.File]::WriteAllText((Join-Path $OutDir "instalar.sh"), $instalar)

Write-Host ""
Write-Host "Pacote pronto: $OutDir"
Write-Host "Conteudo: agendamento (binario) + web/ + agendamento.service + instalar.sh"
Write-Host ""
Write-Host "Na TV Box:"
Write-Host "  scp -r dist\linux-arm64 usuario@IP-TVBOX:/tmp/agendamento"
Write-Host "  ssh usuario@IP-TVBOX 'sudo bash /tmp/agendamento/instalar.sh'"
