@echo off
REM PrivaSpec - one-click Windows rebuild
REM Copyright (c) 2026 Naveen P S - MIT License
REM Requires Go 1.22+ from https://go.dev/dl/ (no other dependencies, no CGO).
cd /d "%~dp0"
where go >nul 2>nul || (echo Go is not installed. Get it from https://go.dev/dl/ & pause & exit /b 1)
set CGO_ENABLED=0
go test ./... || (echo Tests failed & pause & exit /b 1)
go build -trimpath -ldflags="-s -w" -o PrivaSpec.exe . || (echo Build failed & pause & exit /b 1)
echo.
echo Built PrivaSpec.exe - double-click it to start the GUI.
pause
