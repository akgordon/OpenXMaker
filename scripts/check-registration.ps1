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

function Find-MakeNSIS { $makensisPath }

function New-ProductExe([string]$path, [string]$product) {
    $nsi = Join-Path $env:TEMP ("oxm-reg-stub-" + [guid]::NewGuid().ToString("N") + ".nsi")
    @"
Unicode true
RequestExecutionLevel user
OutFile "$path"
SilentInstall silent
VIProductVersion "1.0.0.0"
VIAddVersionKey "ProductName" "$product"
VIAddVersionKey "FileDescription" "$product"
VIAddVersionKey "FileVersion" "1.0.0"
VIAddVersionKey "ProductVersion" "1.0.0"
Section
SectionEnd
"@ | Set-Content -Encoding ascii $nsi
    & $makensisPath $nsi
    if ($LASTEXITCODE -ne 0) {
        throw "Failed to compile harness identity file $path"
    }
    Remove-Item $nsi -Force
    $observed = [string](Get-Item -LiteralPath $path).VersionInfo.ProductName
    if ($observed -ne $product) {
        throw "Harness identity file $path reported product '$observed', expected '$product'"
    }
}

function Remove-HarnessKey([string]$subkey) {
    $path = "HKCU:\$subkey"
    if (Test-Path $path) {
        Remove-Item $path -Recurse -Force
    }
}

$root = Join-Path $env:TEMP ("oxm-reg-live-" + [guid]::NewGuid().ToString("N"))
$dir = Join-Path $root "plain"
$dirSpaces = Join-Path $root "path with spaces"
$wrongApp = Join-Path $root "wrong-app"
$wrongUninst = Join-Path $root "wrong-uninstaller"
$missingExe = Join-Path $root "missing-exe"
$unreadable = Join-Path $root "unreadable"
$other = Join-Path $root "other"
$result = Join-Path $env:TEMP "openxmaker-registration-harness.txt"
$exe = Join-Path $env:TEMP "openxmaker-registration-harness.exe"
$createdKeys = @(
    "Software\Microsoft\Windows\CurrentVersion\Uninstall\OpenXMakerHarness",
    "Software\OpenXMakerHarness"
)

try {
    foreach ($folder in @($dir, $dirSpaces, $wrongApp, $wrongUninst, $missingExe, $unreadable, $other)) {
        New-Item -ItemType Directory -Force -Path $folder | Out-Null
    }
    New-ProductExe (Join-Path $dir "OpenXMaker.exe") "OpenXMaker"
    New-ProductExe (Join-Path $dir "uninstall.exe") "OpenXMaker"
    New-ProductExe (Join-Path $dirSpaces "OpenXMaker.exe") "OpenXMaker"
    New-ProductExe (Join-Path $dirSpaces "uninstall.exe") "OpenXMaker"
    New-ProductExe (Join-Path $wrongApp "OpenXMaker.exe") "NotOpenXMaker"
    New-ProductExe (Join-Path $wrongApp "uninstall.exe") "OpenXMaker"
    New-ProductExe (Join-Path $wrongUninst "OpenXMaker.exe") "OpenXMaker"
    New-ProductExe (Join-Path $wrongUninst "uninstall.exe") "NotOpenXMaker"
    New-ProductExe (Join-Path $missingExe "uninstall.exe") "OpenXMaker"
    Set-Content -LiteralPath (Join-Path $unreadable "OpenXMaker.exe") -Value "not an executable" -Encoding ascii
    New-ProductExe (Join-Path $unreadable "uninstall.exe") "OpenXMaker"
    New-ProductExe (Join-Path $other "OpenXMaker.exe") "OpenXMaker"
    New-ProductExe (Join-Path $other "uninstall.exe") "OpenXMaker"

    $env:OXM_HARNESS_DIR = $dir
    $env:OXM_HARNESS_DIR_SPACES = $dirSpaces
    $env:OXM_HARNESS_WRONG_APP = $wrongApp
    $env:OXM_HARNESS_WRONG_UNINST = $wrongUninst
    $env:OXM_HARNESS_MISSING_EXE = $missingExe
    $env:OXM_HARNESS_UNREADABLE = $unreadable
    $env:OXM_HARNESS_OTHER = $other
    $env:OXM_HARNESS_OVERLONG = ("C:\" + ("a" * 1100))

    if (Test-Path $result) { Remove-Item $result -Force }
    if (Test-Path $exe) { Remove-Item $exe -Force }

    & $makensisPath (Join-Path $repo "scripts\registration-harness.nsi")
    if ($LASTEXITCODE -ne 0) {
        throw "Registration harness compile failed with exit code $LASTEXITCODE"
    }

    $proc = Start-Process -FilePath $exe -Wait -PassThru
    if ($proc.ExitCode -ne 0) {
        throw "Registration harness exited $($proc.ExitCode)"
    }
    if (-not (Test-Path $result)) {
        throw "Registration harness did not write results"
    }

    $expected = @{
        "none" = "0"
        "lone-installdir" = "ambiguous"
        "lone-installlocation" = "ambiguous"
        "complete" = "1"
        "path-mismatch" = "ambiguous"
        "missing-exe" = "ambiguous"
        "wrong-product" = "ambiguous"
        "malformed-quote" = "ambiguous"
        "overlong-path" = "ambiguous"
        "load-none" = "0|||"
        "load-lone-installdir" = "ambiguous|OpenXMaker|OpenXMaker|"
        "load-lone-installlocation" = "ambiguous|OpenXMaker|OpenXMaker|"
        "load-complete" = "1|OpenXMaker|OpenXMaker|" + $dir.ToLowerInvariant()
        "load-complete-spaces" = "1|OpenXMaker|OpenXMaker|" + $dirSpaces.ToLowerInvariant()
        "load-wrong-app" = "ambiguous|NotOpenXMaker|OpenXMaker|"
        "load-wrong-uninstaller" = "ambiguous|OpenXMaker|NotOpenXMaker|"
        "load-missing-exe" = "ambiguous||OpenXMaker|"
        "load-unreadable-exe" = "ambiguous||OpenXMaker|"
        "load-path-mismatch" = "ambiguous|OpenXMaker|OpenXMaker|"
        "load-malformed-quote" = "ambiguous|OpenXMaker|OpenXMaker|"
    }
    $seen = @{}
    foreach ($line in Get-Content $result) {
        if ([string]::IsNullOrWhiteSpace($line)) { continue }
        if ($line -notmatch "^(.*)=(.*)$") {
            throw "Unexpected harness line: $line"
        }
        $seen[$Matches[1]] = $Matches[2]
    }
    foreach ($key in $expected.Keys) {
        if (-not $seen.ContainsKey($key) -or $seen[$key] -ne $expected[$key]) {
            throw "Registration case '$key' produced '$($seen[$key])', expected $($expected[$key])"
        }
    }
    Write-Output "Registration harness passed"
} finally {
    foreach ($key in $createdKeys) { Remove-HarnessKey $key }
    if (Test-Path $exe) { Remove-Item $exe -Force }
    if (Test-Path $result) { Remove-Item $result -Force }
    if (Test-Path $root) { Remove-Item $root -Recurse -Force }
    foreach ($name in @(
        "OXM_HARNESS_DIR",
        "OXM_HARNESS_DIR_SPACES",
        "OXM_HARNESS_WRONG_APP",
        "OXM_HARNESS_WRONG_UNINST",
        "OXM_HARNESS_MISSING_EXE",
        "OXM_HARNESS_UNREADABLE",
        "OXM_HARNESS_OTHER",
        "OXM_HARNESS_OVERLONG"
    )) {
        Remove-Item "Env:$name" -ErrorAction SilentlyContinue
    }
}
