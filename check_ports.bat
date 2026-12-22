@echo off
title Motel - Check Open Ports
powershell -NoProfile -ExecutionPolicy Bypass -Command "$s = ([System.IO.File]::ReadAllLines('%~f0', [System.Text.Encoding]::UTF8) | Select-Object -Skip 6) -join \"`n\"; Invoke-Expression $s"
echo.
pause
exit /b
Write-Host "============================================================" -ForegroundColor DarkCyan
Write-Host "  Motel - Check LAN IP & Open Firewall Ports (No Admin)" -ForegroundColor Cyan
Write-Host "============================================================" -ForegroundColor DarkCyan
Write-Host ""

Write-Host "[1] IPv4 Address (for other PCs in LAN to connect):" -ForegroundColor Cyan
$ips = Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue |
  Where-Object { $_.IPAddress -ne "127.0.0.1" -and $_.IPAddress -notlike "169.254.*" }
if ($ips) {
  $ips | ForEach-Object { Write-Host ("    - " + $_.IPAddress + " (" + $_.InterfaceAlias + ")") }
} else {
  Write-Host "    (No network IPv4 found)" -ForegroundColor Yellow
}
Write-Host ""

$listening = @()
netstat -ano | Select-String "LISTENING" | ForEach-Object {
  if ($_ -match ":(\d+)\s") { $listening += [int]$matches[1] }
}
$listening = $listening | Select-Object -Unique

Write-Host "[2] Firewall Rule for monk-stay.exe:" -ForegroundColor Cyan
$raw = (netsh advfirewall firewall show rule name=all dir=in) -join "`n"
$blocks = $raw -split "(?=Rule Name:)"
$monkRules = $blocks | Where-Object {
  $_ -match "Enabled:\s+Yes" -and $_ -match "Action:\s+Allow" -and $_ -match "monk-stay\.exe"
}
if ($monkRules) {
  Write-Host "    [OK] monk-stay.exe is ALREADY allowed (Port 8080 is ready)" -ForegroundColor Green
} else {
  Write-Host "    [!] No Allow rule found for monk-stay.exe yet" -ForegroundColor Yellow
}
Write-Host ""

Write-Host "[3] Open Inbound TCP Ports (Program = Any):" -ForegroundColor Cyan
$openPorts = @()
foreach ($b in $blocks) {
  if ($b -match "Enabled:\s+Yes" -and $b -match "Action:\s+Allow" -and $b -match "Protocol:\s+TCP" -and $b -match "LocalPort:\s+([0-9,\-]+)") {
    $prog = if ($b -match "Program:\s*(.+)") { $matches[1].Trim() } else { "" }
    if (-not $prog -or $prog -eq "Any") {
      $name = if ($b -match "Rule Name:\s*(.+)") { $matches[1].Trim() } else { "-" }
      $portStr = if ($b -match "LocalPort:\s*(.+)") { $matches[1].Trim() } else { "" }
      $status = "Check manually"
      if ($portStr -match "^\d+$") {
        $pNum = [int]$portStr
        $status = if ($listening -contains $pNum) { "IN USE" } else { "FREE (Can use)" }
      }
      $openPorts += [PSCustomObject]@{
        Port   = $portStr
        Status = $status
        Rule   = $name
      }
    }
  }
}

if ($openPorts.Count -gt 0) {
  $openPorts | Format-Table -AutoSize
} else {
  Write-Host "    (No open TCP ports with Program = Any found)" -ForegroundColor Yellow
}

Write-Host "------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "How to run monk-stay.exe on a FREE port:" -ForegroundColor Gray
Write-Host "  Create start_custom.bat next to monk-stay.exe with:" -ForegroundColor Gray
Write-Host "    set MOTEL_PORT=<FREE_PORT>" -ForegroundColor Gray
Write-Host '    start "" monk-stay.exe' -ForegroundColor Gray