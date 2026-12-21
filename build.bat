@echo off
setlocal enabledelayedexpansion

echo ============================================================
echo   CloseBy v1.0.7 - Windows EXE Builder
echo ============================================================
echo.

where go >nul 2>nul
if errorlevel 1 (
    echo [ERROR] Go is not installed or not in PATH.
    echo Download Go 1.21+ from: https://go.dev/dl/
    echo After installing Go, reopen a terminal and run build.bat again.
    pause
    exit /b 1
)

for /f "tokens=*" %%v in ('go version') do echo [INFO] Found %%v

cd /d "%~dp0client"
if errorlevel 1 (
    echo [ERROR] Could not find client\ directory.
    pause
    exit /b 1
)

echo [INFO] Refreshing Go dependencies and generating go.sum...
echo [TIP]  Behind a corporate SSL proxy? Configure your corporate CA or run: set GOINSECURE=*
go get golang.org/x/sys@latest golang.org/x/net@latest github.com/gorilla/websocket@latest github.com/jchv/go-webview2@latest
if errorlevel 1 (
    echo [WARN] Could not upgrade modules online; continuing with go mod tidy...
)
go mod tidy
if errorlevel 1 (
    echo [ERROR] go mod tidy failed. Check internet/proxy access and retry.
    pause
    exit /b 1
)

echo [INFO] Closing any running closeby.exe instance so file is not locked...
taskkill /F /IM closeby.exe >nul 2>nul
ping 127.0.0.1 -n 2 >nul 2>nul

echo [INFO] Building closeby.exe (pure Go, no console window)...
set CGO_ENABLED=0
go build -trimpath -ldflags="-H=windowsgui -s -w" -o "..\closeby.exe" .
if errorlevel 1 (
    echo [WARN] Pure-Go build failed; retrying with CGO_ENABLED=1...
    set CGO_ENABLED=1
    go build -trimpath -ldflags="-H=windowsgui -s -w" -o "..\closeby.exe" .
    if errorlevel 1 (
        echo [ERROR] Build failed. Ensure Go 1.21+ is installed.
        pause
        exit /b 1
    )
)

echo.
echo [SUCCESS] Built: %~dp0closeby.exe
certutil -hashfile "%~dp0closeby.exe" SHA256
echo.
echo Share this exact closeby.exe (and SHA256 hash) with your friend.
pause
