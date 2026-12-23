# This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
# If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.
#
# Builds ..\out\RawPhotosSync-Windows.zip. Needs the .NET 10 SDK and Go.
# -Version and -Releases are for testing updates: an older version that looks elsewhere for new ones.
param([string]$Version, [string]$Releases, [string]$Out = "$PSScriptRoot\..\out")
$ErrorActionPreference = 'Stop'
if (!$Version) { $Version = (Get-Content "$PSScriptRoot\..\VERSION").Trim() }
function Check { if ($LASTEXITCODE) { throw "failed with $LASTEXITCODE" } }

$flags = "-s -w -X main.version=$Version"
if ($Releases) { $flags += " -X main.releasesURL=$Releases" }
$env:CGO_ENABLED = '0'; $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
Push-Location "$PSScriptRoot\..\core"
try { go build -trimpath -ldflags $flags -o "$PSScriptRoot\obj\sync-core.exe" .; Check } finally { Pop-Location }

$publish = "$PSScriptRoot\bin\publish"
if (Test-Path $publish) { Remove-Item $publish -Recurse }
dotnet publish "$PSScriptRoot\RawPhotosSync.csproj" -c Release -p:Platform=x64 -p:Version=$Version -o $publish; Check
New-Item $Out -ItemType Directory -Force | Out-Null
Rename-Item "$publish\RawPhotosSync.exe" 'Raw Photos Sync.exe'
Compress-Archive "$publish\Raw Photos Sync.exe" "$Out\RawPhotosSync-Windows.zip" -Force
Get-ChildItem $publish, $Out | Select-Object Name, Length
