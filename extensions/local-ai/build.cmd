@echo off
setlocal
pushd "%~dp0" || exit /b 1
uv run --locked pyinstaller --noconfirm --onedir --name local-ai --add-data ".venv/Lib/site-packages/jieba/dict.txt:jieba" engine.py
if errorlevel 1 goto fail

for /f "delims=" %%a in ('uv run --locked python -c "import platform; print(platform.machine().lower())"') do set "arch=%%a"
set "target="
if /i "%arch%"=="amd64" set "target=windows-amd64"
if /i "%arch%"=="arm64" set "target=windows-arm64"
if not defined target exit /b 1

set "res=..\..\app\backend\resources\%target%\local-ai"
if exist "%res%" rmdir /s /q "%res%"
mkdir "%res%" || exit /b 1
xcopy "dist\local-ai\*" "%res%\" /E /I /Y /Q >nul
if errorlevel 1 exit /b %errorlevel%
popd
exit /b 0

:fail
set "result=%errorlevel%"
popd
exit /b %result%
