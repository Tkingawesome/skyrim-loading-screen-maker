# Builds LoadingScreenMaker.exe on Windows. Needs Go 1.23 or newer: https://go.dev/dl/
param([string]$Version = (Get-Content VERSION -Raw).Trim())
$ErrorActionPreference = "Stop"
go test ./...
go run ./tools/winres -version $Version
$env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=$Version" -o dist/LoadingScreenMaker.exe .
Write-Host "Built dist\LoadingScreenMaker.exe"
