$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
if (-not $Root) { $Root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path }
Set-Location $Root
go run ./gen/constants
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
