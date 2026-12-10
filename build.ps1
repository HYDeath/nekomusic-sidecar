$ErrorActionPreference = "Stop"
$out = Join-Path $PSScriptRoot "..\src\main\resources\natives\music"
New-Item -ItemType Directory -Force -Path $out | Out-Null
Push-Location $PSScriptRoot
try {
    go mod tidy
    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    go build -trimpath -ldflags "-s -w" -o (Join-Path $out "nekomusic-windows-amd64.exe") .
    $env:GOOS = "linux"
    $env:GOARCH = "amd64"
    go build -trimpath -ldflags "-s -w" -o (Join-Path $out "nekomusic-linux-amd64") .
    Copy-Item -Force (Join-Path $PSScriptRoot "LICENSE") (Join-Path $out "LICENSE")
    Write-Host "built windows+linux amd64 into $out"
} finally {
    Pop-Location
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
}
