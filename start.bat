@echo off
cd /d "%~dp0"
if not exist .venv\Scripts\pythonw.exe (
  python -m venv .venv || goto :err
  .venv\Scripts\python -m pip install -r requirements.txt || goto :err
)
start "" .venv\Scripts\pythonw.exe -m vrmkit %1
exit /b
:err
echo Setup failed. Python 3.10+ is required.
pause
