# Cross-compile PagePack single binaries (Windows PowerShell).
# Usage: .\scripts\build.ps1
$ErrorActionPreference = "Stop"
Set-Location (Join-Path $PSScriptRoot "..")
New-Item -ItemType Directory -Force dist | Out-Null
# Windows exe icon: generate .syso resources (pure Go, tools/genicon).
foreach ($arch in @("amd64","arm64")) {
  go run ./tools/genicon -syso $arch -o "pagepack_windows_$arch.syso"
  if ($LASTEXITCODE -ne 0) { throw "genicon failed: $arch" }
}
foreach ($target in @("windows/amd64","windows/arm64","darwin/amd64","darwin/arm64","linux/amd64","linux/arm64")) {
  $os, $arch = $target.Split("/")
  $out = "dist/pagepack-$os-$arch"
  $flags = "-s -w"
  if ($os -eq "windows") { $out += ".exe"; $flags = "-s -w -H windowsgui" }
  Write-Host "building $out"
  $env:CGO_ENABLED = "0"; $env:GOOS = $os; $env:GOARCH = $arch
  go build -trimpath -ldflags $flags -o $out .
  if ($LASTEXITCODE -ne 0) { throw "build failed: $target" }
}
Write-Host "done: dist/"
Remove-Item -Force -ErrorAction SilentlyContinue pagepack_windows_*.syso
