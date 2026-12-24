#Requires -Version 5.1
$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot
$frontend = Join-Path $repo "cmd\openxmaker-desktop\frontend"
$desktop = Join-Path $repo "cmd\openxmaker-desktop"
$binding = Join-Path $frontend "wailsjs\go\main\App.d.ts"

function Assert-ExitCode([string]$step) {
    if ($LASTEXITCODE -ne 0) {
        throw "$step failed"
    }
}

Push-Location $frontend
try {
    npm ci
    Assert-ExitCode "frontend npm ci"
    node --experimental-strip-types --test src/camera_present.test.ts
    Assert-ExitCode "frontend camera tests"
    npm run build
    Assert-ExitCode "frontend build"
} finally {
    Pop-Location
}

Push-Location $desktop
try {
    wails generate module
    Assert-ExitCode "wails generate module"
} finally {
    Pop-Location
}

if (-not (Test-Path $binding)) {
    throw "generated Wails bindings are missing: $binding"
}

Push-Location $repo
try {
    go test ./... -count=1
    Assert-ExitCode "public go test"
    go vet ./...
    Assert-ExitCode "public go vet"
} finally {
    Pop-Location
}
