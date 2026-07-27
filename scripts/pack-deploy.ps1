# Pack a desensitized one-click deploy zip.
# Chinese docs live in deploy/*.txt (UTF-8); this script uses ASCII-only paths
# so Windows PowerShell 5.1 will not corrupt filenames.
$ErrorActionPreference = 'Stop'
$utf8NoBom = New-Object System.Text.UTF8Encoding $false
$utf8Bom = New-Object System.Text.UTF8Encoding $true

$root = Split-Path -Parent $PSScriptRoot
if (-not (Test-Path (Join-Path $root 'go.mod'))) {
  $root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
}
$pkgName = 'claude-sepa-ui-deploy'
$pkgDir = Join-Path $root "release\$pkgName"
$zipPath = Join-Path $root "release\$pkgName.zip"
$deploySrc = Join-Path $root 'deploy'

if (Test-Path $pkgDir) { Remove-Item $pkgDir -Recurse -Force }
New-Item -ItemType Directory -Path (Join-Path $pkgDir 'data\exports') -Force | Out-Null

Push-Location $root
go build -ldflags="-s -w" -o (Join-Path $pkgDir 'claude-sepa-ui.exe') ./cmd/claude-sepa-ui
if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
Pop-Location

function Write-Utf8File([string]$Path, [string]$Content, [bool]$Bom = $false) {
  $enc = if ($Bom) { $utf8Bom } else { $utf8NoBom }
  [System.IO.File]::WriteAllText($Path, $Content, $enc)
}

Write-Utf8File (Join-Path $pkgDir 'data\proxy_template.json') @'
{
  "template": "socks5://USER-region-Rand-sid-{sid}-t-120:PASSWORD@host.example.com:3000"
}
'@

Write-Utf8File (Join-Path $pkgDir 'data\ms_accounts.json') '{ "items": [] }'
Write-Utf8File (Join-Path $pkgDir 'data\jobs.json') '{ "items": [] }'
Write-Utf8File (Join-Path $pkgDir 'data\proxy_pool.json') '{ "items": [] }'
Write-Utf8File (Join-Path $pkgDir 'data\iban_pool.json') '{ "items": [] }'
Write-Utf8File (Join-Path $pkgDir 'data\sub2api.json') @'
{
  "url": "",
  "apiKey": "",
  "email": "",
  "password": "",
  "group": "2",
  "autoExport": true,
  "autoExportSk": false,
  "autoPush": false,
  "concurrency": 10
}
'@

Copy-Item -LiteralPath (Join-Path $deploySrc 'start.bat') -Destination (Join-Path $pkgDir 'start.bat') -Force
Copy-Item -LiteralPath (Join-Path $deploySrc 'README.txt') -Destination (Join-Path $pkgDir 'README.txt') -Force
Copy-Item -LiteralPath (Join-Path $deploySrc 'accounts.example.txt') -Destination (Join-Path $pkgDir 'data\accounts.example.txt') -Force

if (Test-Path $zipPath) { Remove-Item $zipPath -Force }
Compress-Archive -Path $pkgDir -DestinationPath $zipPath -Force

$bad = @('sxt856689', 'mm4hzgop', 'haha44', 'sk-ant-sid02-CyD8', 'murielaiko8021', 'rr854336')
$hits = @()
Get-ChildItem $pkgDir -Recurse -File | ForEach-Object {
  if ($_.Extension -match '\.(exe|zip)$') { return }
  $t = [System.IO.File]::ReadAllText($_.FullName)
  foreach ($b in $bad) {
    if ($t.Contains($b)) { $hits += "$($_.FullName): $b" }
  }
}
if ($hits.Count -gt 0) {
  Write-Host 'SANITIZE_FAIL'
  $hits | ForEach-Object { Write-Host $_ }
  exit 1
}

# Verify README copied (avoid non-ASCII literals in this .ps1 for Windows PS 5.1)
$readmeText = [System.IO.File]::ReadAllText((Join-Path $pkgDir 'README.txt'), $utf8NoBom)
if ($readmeText -notmatch 'Claude SEPA UI' -or $readmeText -notmatch 'start\.bat') {
  throw 'README.txt content check failed'
}

Write-Host 'SANITIZE_OK'
Write-Host "PKG_DIR=$pkgDir"
Write-Host "ZIP=$zipPath"
Get-Item (Join-Path $pkgDir 'claude-sepa-ui.exe') | Format-List FullName, Length, LastWriteTime
Get-Item $zipPath | Format-List FullName, Length, LastWriteTime
