@echo off
cd /d "%~dp0"
set PATH=%LOCALAPPDATA%\go\bin;%PATH%
if not exist "%LOCALAPPDATA%\go\bin\go.exe" (
  if exist "C:\Program Files\Go\bin\go.exe" set PATH=C:\Program Files\Go\bin;%PATH%
)
echo Iniciando servidor de agendamento...
go run .
pause
