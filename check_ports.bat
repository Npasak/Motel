@echo off
chcp 65001 >nul
title Check Open Ports (Motel)
powershell -NoProfile -ExecutionPolicy Bypass -Command "$s = ([System.IO.File]::ReadAllLines('%~f0', [System.Text.Encoding]::UTF8) | Select-Object -Skip 7) -join \"`n\"; Invoke-Expression $s"
echo.
pause
exit /b
$OutputEncoding = [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
Write-Host "============================================================" -ForegroundColor DarkCyan
Write-Host "  ตรวจสอบ IP และ Port ที่เปิดใน Windows Firewall (ไม่ต้องใช้ Admin)" -ForegroundColor Cyan
Write-Host "============================================================" -ForegroundColor DarkCyan
Write-Host ""

Write-Host "[1] IPv4 Address ของเครื่องนี้ (สำหรับให้เครื่องอื่นเชื่อมต่อ):" -ForegroundColor Cyan
$ips = Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue |
  Where-Object { $_.IPAddress -ne "127.0.0.1" -and $_.IPAddress -notlike "169.254.*" }
if ($ips) {
  $ips | ForEach-Object { Write-Host ("    - " + $_.IPAddress + " (" + $_.InterfaceAlias + ")") }
} else {
  Write-Host "    (ไม่พบ IPv4 เครือข่าย)" -ForegroundColor Yellow
}
Write-Host ""

$listening = @()
netstat -ano | Select-String "LISTENING" | ForEach-Object {
  if ($_ -match ":(\d+)\s") { $listening += [int]$matches[1] }
}
$listening = $listening | Select-Object -Unique

Write-Host "[2] ตรวจสอบสิทธิ์ของ monk-stay.exe ใน Firewall:" -ForegroundColor Cyan
$raw = (netsh advfirewall firewall show rule name=all dir=in) -join "`n"
$blocks = $raw -split "(?=Rule Name:)"
$monkRules = $blocks | Where-Object {
  $_ -match "Enabled:\s+Yes" -and $_ -match "Action:\s+Allow" -and $_ -match "monk-stay\.exe"
}
if ($monkRules) {
  Write-Host "    [OK] พบ Rule อนุญาต monk-stay.exe แล้ว (ใช้พอร์ต 8080 ได้เลย)" -ForegroundColor Green
} else {
  Write-Host "    [!] ยังไม่พบ Rule ของ monk-stay.exe" -ForegroundColor Yellow
}
Write-Host ""

Write-Host "[3] Port TCP ขาเข้าที่เปิดให้ทุกโปรแกรม (Program = Any):" -ForegroundColor Cyan
$openPorts = @()
foreach ($b in $blocks) {
  if ($b -match "Enabled:\s+Yes" -and $b -match "Action:\s+Allow" -and $b -match "Protocol:\s+TCP" -and $b -match "LocalPort:\s+([0-9,\-]+)") {
    $prog = if ($b -match "Program:\s*(.+)") { $matches[1].Trim() } else { "" }
    if (-not $prog -or $prog -eq "Any") {
      $name = if ($b -match "Rule Name:\s*(.+)") { $matches[1].Trim() } else { "-" }
      $portStr = if ($b -match "LocalPort:\s*(.+)") { $matches[1].Trim() } else { "" }
      $status = "ตรวจสอบเอง"
      if ($portStr -match "^\d+$") {
        $pNum = [int]$portStr
        $status = if ($listening -contains $pNum) { "ไม่ว่าง (มีโปรแกรมใช้อยู่)" } else { "ว่าง (ลองใช้ได้)" }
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
  Write-Host "    (ไม่พบ Port ที่เปิดแบบ Any Program)" -ForegroundColor Yellow
}

Write-Host "------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "วิธีใช้ Port ที่ว่าง: สร้างไฟล์ .bat พิมพ์ 2 บรรทัดนี้:" -ForegroundColor Gray
Write-Host "  set MOTEL_PORT=เลขพอร์ต" -ForegroundColor Gray
Write-Host '  start "" monk-stay.exe' -ForegroundColor Gray