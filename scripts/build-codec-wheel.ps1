param(
    [string]$Python = "python"
)

$ErrorActionPreference = "Stop"

$Root = Resolve-Path (Join-Path $PSScriptRoot "..")
$PyRoot = Join-Path $Root "python"
$PkgDir = Join-Path $PyRoot "eegdb_codec"
$Wheelhouse = Join-Path $Root "dist/python"

New-Item -ItemType Directory -Force -Path $PkgDir, $Wheelhouse | Out-Null

function Test-PythonImport([string]$ModuleName) {
    $oldErrorActionPreference = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        & $Python -c "import $ModuleName" *> $null
        return $LASTEXITCODE -eq 0
    } finally {
        $ErrorActionPreference = $oldErrorActionPreference
    }
}

if ($IsWindows -or $env:OS -eq "Windows_NT") {
    $LibName = "eegdbcodec.dll"
} elseif ($IsMacOS) {
    $LibName = "libeegdbcodec.dylib"
} else {
    $LibName = "libeegdbcodec.so"
}

Write-Host "Building native codec: $(Join-Path $PkgDir $LibName)"
$env:GOCACHE = if ($env:GOCACHE) { $env:GOCACHE } else { Join-Path ([System.IO.Path]::GetTempPath()) "eegdb-gocache" }
$env:CGO_ENABLED = "1"

foreach ($name in @(
    "libeegdbcodec.so",
    "libeegdbcodec.dylib",
    "libeegdbcodec.dll",
    "eegdbcodec.dll",
    "libeegdbcodec.h",
    "eegdbcodec.h"
)) {
    $path = Join-Path $PkgDir $name
    if (Test-Path $path) {
        Remove-Item -Force $path
    }
}

& go build -buildvcs=false -buildmode=c-shared -o (Join-Path $PkgDir $LibName) ./cmd/eegdb-codec

foreach ($name in @("libeegdbcodec.h", "eegdbcodec.h")) {
    $path = Join-Path $PkgDir $name
    if (Test-Path $path) {
        Remove-Item -Force $path
    }
}

Write-Host "Building wheel into $Wheelhouse"
Push-Location $PyRoot
try {
    if (Test-PythonImport "build") {
        & $Python -m build --wheel --outdir $Wheelhouse
    } elseif (Test-PythonImport "wheel") {
        & $Python -m pip wheel --no-deps --no-build-isolation --wheel-dir $Wheelhouse .
    } else {
        & $Python (Join-Path $Root "scripts/build-codec-wheel.py") $PyRoot $Wheelhouse
    }
} finally {
    Pop-Location
}

Write-Host "Wheel output:"
Get-ChildItem (Join-Path $Wheelhouse "eegdb_codec-*.whl") | ForEach-Object { $_.FullName }
