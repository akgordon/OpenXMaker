#Requires -Version 5.1
$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot
if (-not $env:OPENXMAKER_PRIVATE_FIXTURES) {
    $archive = Join-Path (Split-Path -Parent $repo) "research\repo-archive"
    if (Test-Path $archive) {
        $env:OPENXMAKER_PRIVATE_FIXTURES = $archive
    }
}
Push-Location $repo
try {
    go test -tags private ./... -count=1
    if ($LASTEXITCODE -ne 0) { throw "private go test failed" }
} finally {
    Pop-Location
}
