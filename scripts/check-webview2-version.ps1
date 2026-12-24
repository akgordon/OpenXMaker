#Requires -Version 5.1
$ErrorActionPreference = "Stop"

$repo = Split-Path -Parent $PSScriptRoot
$makensis = Get-Command makensis -ErrorAction SilentlyContinue
if (-not $makensis) {
    $candidate = "${env:ProgramFiles(x86)}\NSIS\makensis.exe"
    if (Test-Path $candidate) {
        $makensisPath = $candidate
    } else {
        throw "NSIS makensis.exe was not found."
    }
} else {
    $makensisPath = $makensis.Source
}

$result = Join-Path $env:TEMP "openxmaker-webview2-harness.txt"
$exe = Join-Path $env:TEMP "openxmaker-webview2-harness.exe"
if (Test-Path $result) { Remove-Item $result -Force }
if (Test-Path $exe) { Remove-Item $exe -Force }

& $makensisPath (Join-Path $repo "scripts\webview2-version-harness.nsi")
if ($LASTEXITCODE -ne 0) {
    throw "WebView2 harness compile failed with exit code $LASTEXITCODE"
}
if (-not (Test-Path $exe)) {
    throw "WebView2 harness executable was not produced"
}

$proc = Start-Process -FilePath $exe -Wait -PassThru
if ($proc.ExitCode -ne 0) {
    throw "WebView2 harness exited $($proc.ExitCode)"
}
if (-not (Test-Path $result)) {
    throw "WebView2 harness did not write results"
}

$expected = @{
    "120.0.2210.91" = "1"
    "1.invalid" = "0"
    "0.0.0.0" = "0"
    "00.0.0.0" = "0"
    "1.2.3" = "0"
    "1.2.3.4.5" = "0"
    "" = "0"
    "1.2.3.4a" = "0"
}
$seen = @{}
foreach ($line in Get-Content $result) {
    if ([string]::IsNullOrWhiteSpace($line)) {
        continue
    }
    if ($line -notmatch "^(.*)=([01])$") {
        throw "Unexpected harness line: $line"
    }
    $seen[$Matches[1]] = $Matches[2]
}
foreach ($key in $expected.Keys) {
    if (-not $seen.ContainsKey($key) -or $seen[$key] -ne $expected[$key]) {
        throw "WebView2 version case '$key' produced '$($seen[$key])', expected $($expected[$key])"
    }
}

Remove-Item $exe -Force
Remove-Item $result -Force
Write-Output "WebView2 version harness passed"
