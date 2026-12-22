@echo off
title Motel - Start Server on Custom Port
set "PORT=8888"
set /p "PORT=Enter Port to start (press Enter for 8888): "
if "%PORT%"=="" set "PORT=8888"
set "MOTEL_PORT=%PORT%"
echo Starting monk-stay.exe on port %MOTEL_PORT% ...
start "" "%~dp0monk-stay.exe"