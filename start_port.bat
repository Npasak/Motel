@echo off
title Motel - Start Server on Custom Port
set "PORT=8888"
set /p "PORT=Enter Port to start (press Enter for 8888): "
if "%PORT%"=="" set "PORT=8888"
set "MOTEL_PORT=%PORT%"
taskkill /F /IM monk-stay.exe >nul 2>&1
ping -n 2 127.0.0.1 >nul
echo Starting monk-stay.exe on port %MOTEL_PORT% ...
start "" "%~dp0monk-stay.exe"