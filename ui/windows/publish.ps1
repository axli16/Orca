# Builds orcad.exe and the WPF app into ui/windows/dist. Exits non-zero on failure.
$ErrorActionPreference = 'Stop'
$here = $PSScriptRoot
$dist = Join-Path $here 'dist'

New-Item -ItemType Directory -Force $dist | Out-Null
Push-Location (Join-Path $here '..\..\orcad')
try { go build -o (Join-Path $dist 'orcad.exe') ./cmd/orcad } finally { Pop-Location }
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

dotnet publish (Join-Path $here 'Orca.App') -c Release -r win-x64 --self-contained false -o $dist
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
