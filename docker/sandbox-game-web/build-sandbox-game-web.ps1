#Requires -Version 5.1
<#
.SYNOPSIS
  Builds the aranea-sandbox-game-web Chromium QA image.
.DESCRIPTION
  Checks the Docker daemon and runs docker build. It does not start Docker Desktop.
  The default image is aranea-sandbox-game-web:local; APT/NPM mirrors are optional.
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File build-sandbox-game-web.ps1
  powershell -ExecutionPolicy Bypass -File build-sandbox-game-web.ps1 -Tag local
  powershell -ExecutionPolicy Bypass -File build-sandbox-game-web.ps1 -AptMirror '' -NpmRegistry ''
#>
param(
  [string]$Tag = 'local',
  # Empty values use upstream defaults; pass a mirror URL to override either.
  [string]$AptMirror = '',
  [string]$NpmRegistry = ''
)
$ErrorActionPreference = 'Stop'

# PS5.1 + EAP=Stop turns native stderr into NativeCommandError. Merge native
# output and use LASTEXITCODE as the sole success/failure signal.
function Invoke-Native {
  $exe = $args[0]
  $rest = @()
  if ($args.Count -gt 1) { $rest = $args[1..($args.Count - 1)] }
  $prev = $ErrorActionPreference
  $ErrorActionPreference = 'Continue'
  try {
    & $exe @rest 2>&1 | ForEach-Object { Write-Host "$_" }
    return $LASTEXITCODE
  } finally {
    $ErrorActionPreference = $prev
  }
}

function Test-DockerDaemon { cmd /c 'docker info >nul 2>&1'; return ($LASTEXITCODE -eq 0) }

if (-not (Test-DockerDaemon)) {
  throw 'Docker daemon is not running. Start Docker Desktop and retry.'
}

$image = "aranea-sandbox-game-web:$Tag"
Write-Host "Building $image (APT_MIRROR=$AptMirror, NPM_REGISTRY=$NpmRegistry) ..." -ForegroundColor Cyan
$rc = Invoke-Native docker build -t $image --build-arg "APT_MIRROR=$AptMirror" --build-arg "NPM_REGISTRY=$NpmRegistry" $PSScriptRoot
if ($rc -ne 0) { throw "docker build failed ($rc)" }
Write-Host "Completed: $image" -ForegroundColor Green
