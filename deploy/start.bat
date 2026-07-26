@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo ========================================
echo  Claude SEPA UI
echo  Open: http://127.0.0.1:8787/
echo  Data: %~dp0data
echo  Close this window to stop the server
echo ========================================
claude-sepa-ui.exe -addr 127.0.0.1:8787 -data data -open
pause
