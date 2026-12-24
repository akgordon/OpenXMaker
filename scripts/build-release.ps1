#Requires -Version 5.1
[CmdletBinding()]
param(
    [string]$OutputDir = "",
    [switch]$Force
)

$ErrorActionPreference = "Stop"

$repo = Split-Path -Parent $PSScriptRoot
$desktop = Join-Path $repo "cmd\openxmaker-desktop"
$version = "1.0.0"
$exeName = "OpenXMaker.exe"
$setupName = "OpenXMaker-1.0.0-windows-x64-setup.exe"
$portableName = "OpenXMaker-1.0.0-windows-x64-portable.zip"
$profileName = "X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer"
$profile = Join-Path $repo "profiles\orcaslicer\$profileName"
$expectedProfile = "A1C3C613DACB084C42A70FF935738CC469659E69ED81372D20966E3EB39066D7"
$ownedArtifacts = @($exeName, $setupName, $portableName, $profileName, "SHA256SUMS.txt")
$requiredDocs = @(
    "LICENSE",
    "DISCLAIMER.md",
    "THIRD_PARTY_NOTICES.md",
    "QUICK_START.md",
    "USER_GUIDE.md",
    "TROUBLESHOOTING.md",
    "RELEASE_NOTES.md",
    "PORTABLE.txt"
)
$requiredLicenses = @(
    "INDEX.txt",
    "NSIS_COPYING.txt",
    "go_LICENSE.txt",
    "git.sr.ht_~jackmordaunt_go-toast_v2.txt",
    "github.com_bep_debounce.txt",
    "github.com_gabriel-vasile_mimetype.txt",
    "github.com_google_uuid.txt",
    "github.com_go-ole_go-ole.txt",
    "github.com_gorilla_websocket.txt",
    "github.com_leaanthony_go-ansi-parser.txt",
    "github.com_leaanthony_slicer.txt",
    "github.com_leaanthony_u.txt",
    "github.com_pkg_browser.txt",
    "github.com_pkg_errors.txt",
    "github.com_rivo_uniseg.txt",
    "github.com_samber_lo.txt",
    "github.com_tkrajina_go-reflector.txt",
    "github.com_wailsapp_go-webview2.txt",
    "github.com_wailsapp_wails_v2.txt",
    "golang.org_x_net.txt",
    "golang.org_x_sys.txt",
    "golang.org_x_text.txt",
    "golang.org_x_crypto.txt"
)

if ([string]::IsNullOrWhiteSpace($OutputDir)) {
    $OutputDir = Join-Path $repo "dist\v1.0.0"
}
$OutputDir = [IO.Path]::GetFullPath($OutputDir)

function Assert-ExitCode([string]$name) {
    if ($LASTEXITCODE -ne 0) {
        throw "$name failed with exit code $LASTEXITCODE"
    }
}

function Find-MakeNSIS {
    $cmd = Get-Command makensis -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    $candidate = "${env:ProgramFiles(x86)}\NSIS\makensis.exe"
    if (Test-Path $candidate) { return $candidate }
    throw "NSIS makensis.exe was not found."
}

function Find-SevenZip {
    $cmd = Get-Command 7z -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    $candidate = "${env:ProgramFiles}\7-Zip\7z.exe"
    if (Test-Path $candidate) { return $candidate }
    throw "7-Zip 7z.exe is required to extract and verify release packages."
}

function Get-PeMachine([string]$path) {
    $fs = [IO.File]::OpenRead($path)
    try {
        $br = New-Object IO.BinaryReader($fs)
        $fs.Seek(0x3C, 'Begin') | Out-Null
        $pe = $br.ReadInt32()
        $fs.Seek($pe + 4, 'Begin') | Out-Null
        return $br.ReadUInt16()
    } finally {
        $fs.Close()
    }
}

function Assert-MicrosoftBootstrapper([string]$path) {
    $sig = Get-AuthenticodeSignature $path
    if ($sig.Status -ne "Valid") {
        throw "WebView2 bootstrapper Authenticode status is $($sig.Status)"
    }
    $subject = [string]$sig.SignerCertificate.Subject
    if ($subject -notmatch "Microsoft Corporation") {
        throw "WebView2 bootstrapper signer is not Microsoft Corporation: $subject"
    }
}

function Assert-NoPrivateArtifacts([string]$root) {
    $blocked = Get-ChildItem $root -Recurse -File | Where-Object {
        $_.Name -match '\.(gcode|stl|3mf|pcap|pcapng|xcode)$' -and $_.Name -ne $profileName
    }
    if ($blocked) {
        throw "Package contains private or sample artifacts: $($blocked.FullName -join ', ')"
    }
}

function Assert-PackageContents([string]$root, [string]$layout, [string]$appHash) {
    $exe = Join-Path $root $exeName
    if (-not (Test-Path $exe)) {
        throw "$layout is missing $exeName"
    }
    if ((Get-FileHash -Algorithm SHA256 $exe).Hash -ne $appHash) {
        throw "$layout application binary does not match the release build"
    }
    if ((Get-PeMachine $exe) -ne 0x8664) {
        throw "$layout application is not Windows amd64"
    }
    $versionInfo = (Get-Item $exe).VersionInfo
    if ($versionInfo.ProductVersion -ne "1.0.0" -or $versionInfo.FileVersion -ne "1.0.0") {
        throw "$layout application version is $($versionInfo.ProductVersion) / $($versionInfo.FileVersion)"
    }

    if ($layout -eq "installer") {
        $docRoot = Join-Path $root "docs"
        $license = Join-Path $docRoot "LICENSE"
        $disclaimer = Join-Path $docRoot "DISCLAIMER.md"
        $notices = Join-Path $docRoot "THIRD_PARTY_NOTICES.md"
        $portableTxt = Join-Path $docRoot "PORTABLE.txt"
    } else {
        $docRoot = Join-Path $root "docs"
        $license = Join-Path $root "LICENSE"
        $disclaimer = Join-Path $root "DISCLAIMER.md"
        $notices = Join-Path $root "THIRD_PARTY_NOTICES.md"
        $portableTxt = Join-Path $root "PORTABLE.txt"
    }

    foreach ($pair in @(
        @{ Path = $license; Source = (Join-Path $repo "LICENSE") },
        @{ Path = $disclaimer; Source = (Join-Path $repo "DISCLAIMER.md") },
        @{ Path = $notices; Source = (Join-Path $repo "THIRD_PARTY_NOTICES.md") },
        @{ Path = $portableTxt; Source = (Join-Path $repo "docs\user\PORTABLE.txt") }
    )) {
        if (-not (Test-Path $pair.Path)) {
            throw "$layout is missing $($pair.Path)"
        }
        if ((Get-FileHash -Algorithm SHA256 $pair.Path).Hash -ne (Get-FileHash -Algorithm SHA256 $pair.Source).Hash) {
            throw "$layout hash mismatch for $($pair.Path)"
        }
    }

    foreach ($name in @("QUICK_START.md", "USER_GUIDE.md", "TROUBLESHOOTING.md", "RELEASE_NOTES.md")) {
        $path = Join-Path $docRoot $name
        $source = Join-Path $repo "docs\user\$name"
        if (-not (Test-Path $path)) {
            throw "$layout is missing $name"
        }
        if ((Get-FileHash -Algorithm SHA256 $path).Hash -ne (Get-FileHash -Algorithm SHA256 $source).Hash) {
            throw "$layout hash mismatch for $name"
        }
    }

    $licenseDir = Join-Path $docRoot "licenses"
    foreach ($name in $requiredLicenses) {
        $path = Join-Path $licenseDir $name
        $source = Join-Path $repo "third_party\licenses\$name"
        if (-not (Test-Path $path)) {
            throw "$layout is missing license $name"
        }
        if ((Get-FileHash -Algorithm SHA256 $path).Hash -ne (Get-FileHash -Algorithm SHA256 $source).Hash) {
            throw "$layout license hash mismatch for $name"
        }
    }

    $packagedProfile = Join-Path $root "profiles\$profileName"
    if (-not (Test-Path $packagedProfile)) {
        throw "$layout is missing the validated profile"
    }
    if ((Get-Item $packagedProfile).Length -ne 4410) {
        throw "$layout profile size changed"
    }
    if ((Get-FileHash -Algorithm SHA256 $packagedProfile).Hash -ne $expectedProfile) {
        throw "$layout profile hash mismatch"
    }

    Assert-NoPrivateArtifacts $root
}

$stage = Join-Path $env:TEMP ("openxmaker-release-" + [guid]::NewGuid().ToString("N"))
$builtExe = Join-Path $desktop "build\bin\$exeName"
$bootstrapDir = Join-Path $desktop "build\windows\installer\tmp"
$bootstrap = Join-Path $bootstrapDir "MicrosoftEdgeWebview2Setup.exe"

try {
    $profileHash = (Get-FileHash -Algorithm SHA256 $profile).Hash
    if ($profileHash -ne $expectedProfile) {
        throw "Validated profile hash changed: $profileHash"
    }
    if ((Get-Item $profile).Length -ne 4410) {
        throw "Validated profile size changed"
    }

    New-Item -ItemType Directory -Force -Path $stage | Out-Null

    if (Test-Path $OutputDir) {
        foreach ($name in $ownedArtifacts) {
            $existing = Join-Path $OutputDir $name
            if ((Test-Path $existing) -and -not $Force) {
                throw "Refusing to overwrite existing release artifact $existing without -Force"
            }
        }
    }

    $makensis = Find-MakeNSIS
    $sevenZip = Find-SevenZip
    $env:PATH = "$(Split-Path $makensis);$env:PATH"

    if (Test-Path $builtExe) {
        Remove-Item $builtExe -Force
    }

    Push-Location $desktop
    try {
        wails build -clean -platform windows/amd64
        Assert-ExitCode "wails build"
    } finally {
        Pop-Location
    }

    if (-not (Test-Path $builtExe)) {
        throw "Wails build did not produce $builtExe"
    }
    if ((Get-PeMachine $builtExe) -ne 0x8664) {
        throw "Built application is not Windows amd64"
    }
    $versionInfo = (Get-Item $builtExe).VersionInfo
    if ($versionInfo.ProductVersion -ne "1.0.0" -or $versionInfo.FileVersion -ne "1.0.0") {
        throw "Built application version is $($versionInfo.ProductVersion) / $($versionInfo.FileVersion)"
    }

    if (-not (Test-Path $bootstrap)) {
        New-Item -ItemType Directory -Force -Path $bootstrapDir | Out-Null
        Invoke-WebRequest -Uri "https://go.microsoft.com/fwlink/p/?LinkId=2124703" -OutFile $bootstrap
    }
    Assert-MicrosoftBootstrapper $bootstrap

    $stageSetup = Join-Path $stage $setupName
    & $makensis "-DARG_WAILS_AMD64_BINARY=$builtExe" "-DARG_RELEASE_OUTFILE=$stageSetup" (Join-Path $desktop "build\windows\installer\project.nsi")
    Assert-ExitCode "makensis"

    $portableRoot = Join-Path $stage "portable"
    New-Item -ItemType Directory -Force -Path (Join-Path $portableRoot "docs\licenses"), (Join-Path $portableRoot "profiles") | Out-Null
    Copy-Item $builtExe (Join-Path $portableRoot $exeName)
    Copy-Item (Join-Path $repo "LICENSE") $portableRoot
    Copy-Item (Join-Path $repo "DISCLAIMER.md") $portableRoot
    Copy-Item (Join-Path $repo "THIRD_PARTY_NOTICES.md") $portableRoot
    Copy-Item (Join-Path $repo "docs\user\QUICK_START.md") (Join-Path $portableRoot "docs")
    Copy-Item (Join-Path $repo "docs\user\USER_GUIDE.md") (Join-Path $portableRoot "docs")
    Copy-Item (Join-Path $repo "docs\user\TROUBLESHOOTING.md") (Join-Path $portableRoot "docs")
    Copy-Item (Join-Path $repo "docs\user\RELEASE_NOTES.md") (Join-Path $portableRoot "docs")
    Copy-Item (Join-Path $repo "docs\user\PORTABLE.txt") $portableRoot
    Copy-Item (Join-Path $repo "third_party\licenses\*") (Join-Path $portableRoot "docs\licenses") -Recurse
    Copy-Item $profile (Join-Path $portableRoot "profiles")

    $stagePortable = Join-Path $stage $portableName
    Compress-Archive -Path (Join-Path $portableRoot "*") -DestinationPath $stagePortable
    Copy-Item $builtExe (Join-Path $stage $exeName)
    Copy-Item $profile (Join-Path $stage $profileName)

    $appHash = (Get-FileHash -Algorithm SHA256 $builtExe).Hash

    $inspectSetup = Join-Path $stage "inspect-setup"
    New-Item -ItemType Directory -Force -Path $inspectSetup | Out-Null
    & $sevenZip x -y "-o$inspectSetup" $stageSetup | Out-Null
    Assert-ExitCode "7z extract installer"
    Assert-PackageContents $inspectSetup "installer" $appHash

    $inspectPortable = Join-Path $stage "inspect-portable"
    New-Item -ItemType Directory -Force -Path $inspectPortable | Out-Null
    & $sevenZip x -y "-o$inspectPortable" $stagePortable | Out-Null
    Assert-ExitCode "7z extract portable"
    Assert-PackageContents $inspectPortable "portable" $appHash

    $sums = Join-Path $stage "SHA256SUMS.txt"
    $lines = @()
    foreach ($name in @($exeName, $setupName, $portableName, $profileName)) {
        $path = Join-Path $stage $name
        $hash = (Get-FileHash -Algorithm SHA256 $path).Hash
        $lines += "$hash  $name"
    }
    $lines | Set-Content -Encoding ascii $sums

    foreach ($line in Get-Content $sums) {
        if ($line -notmatch '^([0-9A-F]{64})  (.+)$') {
            throw "SHA256SUMS.txt has an invalid line: $line"
        }
        $expected = $Matches[1]
        $name = $Matches[2]
        $actual = (Get-FileHash -Algorithm SHA256 (Join-Path $stage $name)).Hash
        if ($actual -ne $expected) {
            throw "SHA256SUMS.txt does not match $name"
        }
    }

    New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
    foreach ($name in $ownedArtifacts) {
        Copy-Item (Join-Path $stage $name) (Join-Path $OutputDir $name) -Force
    }

    foreach ($line in Get-Content (Join-Path $OutputDir "SHA256SUMS.txt")) {
        if ($line -notmatch '^([0-9A-F]{64})  (.+)$') {
            throw "Published SHA256SUMS.txt has an invalid line: $line"
        }
        $expected = $Matches[1]
        $name = $Matches[2]
        $actual = (Get-FileHash -Algorithm SHA256 (Join-Path $OutputDir $name)).Hash
        if ($actual -ne $expected) {
            throw "Published SHA256SUMS.txt does not match $name"
        }
    }

    Write-Output "Release $version artifacts written to $OutputDir"
    Get-Content (Join-Path $OutputDir "SHA256SUMS.txt")
} finally {
    if (Test-Path $stage) {
        Remove-Item $stage -Recurse -Force
    }
}
