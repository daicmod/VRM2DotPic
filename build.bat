@echo off
cd /d "%~dp0"
go build -trimpath -ldflags "-s -w" -o vrmdot.exe . || goto :err
go build -trimpath -ldflags "-s -w -H windowsgui -X main.gui=1" -o VRMViewer.exe . || goto :err
echo OK: VRMViewer.exe, vrmdot.exe
exit /b
:err
echo Build failed. Go 1.22 or later is required: https://go.dev/dl/
pause
exit /b 1
