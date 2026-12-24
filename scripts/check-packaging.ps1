#Requires -Version 5.1
$ErrorActionPreference = "Stop"

$repo = Split-Path -Parent $PSScriptRoot
$nsi = Join-Path $repo "cmd\openxmaker-desktop\build\windows\installer\project.nsi"
$text = Get-Content -Raw $nsi
$webview = Get-Content -Raw (Join-Path $repo "cmd\openxmaker-desktop\build\windows\installer\webview2.nsh")

if ($text -match "RMDir /r") {
    throw "Installer still contains recursive directory deletion"
}
if ($text -notmatch "EnsureWebView2") {
    throw "Installer is missing custom WebView2 handling"
}
if ($text -notmatch "ExecWait") {
    throw "Installer does not wait for the WebView2 bootstrapper"
}
if ($text -notmatch "WebView2BootstrapExit") {
    throw "Installer does not keep the bootstrapper exit code in a dedicated variable"
}
if ($text -notmatch "Abort") {
    throw "Installer does not abort after WebView2 failure"
}
if ($webview -notmatch 'StrCmp \$R1 4') {
    throw "WebView2 validator does not require exactly four version components"
}
if ($text -notmatch "Call CheckInstallTarget") {
    throw "Installer is missing collision preflight"
}

$ownedFiles = @(
    "OpenXMaker.exe",
    "uninstall.exe",
    "docs\LICENSE",
    "docs\DISCLAIMER.md",
    "docs\THIRD_PARTY_NOTICES.md",
    "docs\QUICK_START.md",
    "docs\USER_GUIDE.md",
    "docs\TROUBLESHOOTING.md",
    "docs\RELEASE_NOTES.md",
    "docs\PORTABLE.txt",
    "docs\licenses\INDEX.txt",
    "docs\licenses\NSIS_COPYING.txt",
    "docs\licenses\go_LICENSE.txt",
    "docs\licenses\git.sr.ht_~jackmordaunt_go-toast_v2.txt",
    "docs\licenses\github.com_bep_debounce.txt",
    "docs\licenses\github.com_gabriel-vasile_mimetype.txt",
    "docs\licenses\github.com_google_uuid.txt",
    "docs\licenses\github.com_go-ole_go-ole.txt",
    "docs\licenses\github.com_gorilla_websocket.txt",
    "docs\licenses\github.com_leaanthony_go-ansi-parser.txt",
    "docs\licenses\github.com_leaanthony_slicer.txt",
    "docs\licenses\github.com_leaanthony_u.txt",
    "docs\licenses\github.com_pkg_browser.txt",
    "docs\licenses\github.com_pkg_errors.txt",
    "docs\licenses\github.com_rivo_uniseg.txt",
    "docs\licenses\github.com_samber_lo.txt",
    "docs\licenses\github.com_tkrajina_go-reflector.txt",
    "docs\licenses\github.com_wailsapp_go-webview2.txt",
    "docs\licenses\github.com_wailsapp_wails_v2.txt",
    "docs\licenses\golang.org_x_net.txt",
    "docs\licenses\golang.org_x_sys.txt",
    "docs\licenses\golang.org_x_text.txt",
    "docs\licenses\golang.org_x_crypto.txt",
    "profiles\X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer"
)

foreach ($name in $ownedFiles) {
    $escaped = [regex]::Escape($name)
    $mentioned = $text -match $escaped
    if ($name -eq "profiles\X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer") {
        $mentioned = $mentioned -or ($text -match 'profiles\\\$\{PROFILE_NAME\}' -and $text -match [regex]::Escape("X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer"))
    }
    if (-not $mentioned) {
        throw "Installer script does not mention owned path $name"
    }
    if ($name -eq "OpenXMaker.exe" -or $name -eq "uninstall.exe") {
        continue
    }
    $deleted = $text -match ("Delete `"\`$INSTDIR\\" + $escaped + "`"")
    if ($name -eq "profiles\X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer") {
        $deleted = $text -match 'Delete "\$INSTDIR\\profiles\\\$\{PROFILE_NAME\}"'
    }
    if (-not $deleted) {
        throw "Uninstaller does not delete owned path $name"
    }
}

foreach ($license in Get-ChildItem (Join-Path $repo "third_party\licenses") -File) {
    if ($ownedFiles -notcontains ("docs\licenses\" + $license.Name)) {
        throw "Packaged license $($license.Name) is missing from the owned-file checklist"
    }
}

$checkIndex = $text.IndexOf("Call CheckInstallTarget")
$desktopCheckIndex = $text.IndexOf("Call CheckDesktopShortcutTarget")
$fileIndex = $text.IndexOf("!insertmacro wails.files")
$shortcutIndex = $text.IndexOf('CreateShortcut "$SMPROGRAMS')
$desktopShortcutIndex = $text.IndexOf('CreateShortCut "$DESKTOP')
$webviewIndex = $text.IndexOf("Call EnsureWebView2")
if ($checkIndex -lt 0 -or $fileIndex -lt 0 -or $checkIndex -gt $fileIndex) {
    throw "Collision preflight must run before application payload writes"
}
if ($desktopCheckIndex -lt 0 -or $desktopCheckIndex -gt $fileIndex) {
    throw "Desktop shortcut preflight must run before application payload writes"
}
if ($webviewIndex -lt 0 -or $checkIndex -gt $webviewIndex -or $desktopCheckIndex -gt $webviewIndex) {
    throw "Collision preflight must run before WebView2 installation"
}
if ($text -notmatch "GetFileAttributesW") {
    throw "Installer does not inspect file and directory attributes during collision checks"
}
if ($shortcutIndex -lt 0 -or $checkIndex -gt $shortcutIndex) {
    throw "Collision preflight must run before shortcut creation"
}
if ($desktopShortcutIndex -lt 0 -or $checkIndex -gt $desktopShortcutIndex) {
    throw "Collision preflight must run before desktop shortcut creation"
}
if ($text -notmatch "SectionIsSelected") {
    throw "Desktop shortcut preflight does not use the actual component selection"
}
if ($text -notmatch "DeleteOwnedShortcut") {
    throw "Uninstaller does not verify shortcut ownership before deletion"
}
if ($text -match "OWNED_MARKER" -or $text -match 'FileOpen \$0 "\$INSTDIR\\desktop-shortcut.installed"' -or $text -match 'Delete "\$INSTDIR\\desktop-shortcut.installed"') {
    throw "Installer still creates or deletes the redundant desktop shortcut marker"
}
if ($text -notmatch "LoadExistingInstallEvidence") {
    throw "Installer does not load complete installation registration evidence"
}
$registration = Get-Content -Raw (Join-Path $repo "cmd\openxmaker-desktop\build\windows\installer\registration.nsh")
if ($registration -notmatch "EvaluateExistingInstall") {
    throw "Registration helper is missing complete-install evaluation"
}
if ($registration -notmatch 'StrCmp \$RegDisplayName "OpenXMaker"') {
    throw "Registration helper does not require the OpenXMaker product identity"
}
if ($registration -notmatch "ExistingInstallProbeDir") {
    throw "Registration helper does not keep the discovered installation directory in a dedicated variable"
}
if ($registration -match 'Call ReadExeProductName[\s\S]{0,80}StrCpy \$0') {
    throw "Registration helper still stores the installation directory in a scratch register across a product-name read"
}
if ($registration -notmatch "NormalizeOk") {
    throw "Registration helper does not fail closed when path normalization fails"
}
if ($registration -notmatch "QuoteOk") {
    throw "Registration helper does not reject malformed quoted uninstaller strings"
}
if ($text -notmatch "Failed or empty normalizations are not treated as equal") {
    throw "Installer path comparison does not fail closed on empty normalization"
}
$desktopWrite = $text.IndexOf('WriteRegStr HKCU "${OPENXMAKER_KEY}" "DesktopShortcut"')
$desktopAbort = $text.IndexOf("Call AbortIfWriteFailed", $desktopWrite)
$desktopClear = $text.IndexOf("ClearErrors", $desktopWrite)
if ($desktopWrite -lt 0 -or $desktopAbort -lt 0) {
    throw "Desktop shortcut registry write is not checked for failure"
}
if ($desktopClear -ge 0 -and $desktopClear -lt $desktopAbort) {
    throw "Desktop shortcut registry write clears errors before checking them"
}

$iconPng = Join-Path $repo "cmd\openxmaker-desktop\build\appicon.png"
$iconIco = Join-Path $repo "cmd\openxmaker-desktop\build\windows\icon.ico"
if (-not (Test-Path $iconPng) -or -not (Test-Path $iconIco)) {
    throw "OpenXMaker icon sources are missing"
}
$icoBytes = [IO.File]::ReadAllBytes($iconIco)
if ($icoBytes.Length -lt 6 -or $icoBytes[2] -ne 1) {
    throw "icon.ico is not a Windows icon"
}
$count = [BitConverter]::ToUInt16($icoBytes, 4)
$sizes = @()
for ($i = 0; $i -lt $count; $i++) {
    $entry = 6 + ($i * 16)
    $width = $icoBytes[$entry]
    if ($width -eq 0) { $width = 256 }
    $sizes += [int]$width
}
foreach ($needed in @(16, 24, 32, 48, 256)) {
    if ($sizes -notcontains $needed) {
        throw "icon.ico is missing a $needed pixel image"
    }
}

$profile = Join-Path $repo "profiles\orcaslicer\X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer"
$hash = (Get-FileHash -Algorithm SHA256 $profile).Hash
if ($hash -ne "A1C3C613DACB084C42A70FF935738CC469659E69ED81372D20966E3EB39066D7") {
    throw "Validated profile hash changed: $hash"
}
if ((Get-Item $profile).Length -ne 4410) {
    throw "Validated profile size changed"
}

foreach ($required in @(
    "LICENSE",
    "DISCLAIMER.md",
    "THIRD_PARTY_NOTICES.md",
    "docs\user\QUICK_START.md",
    "docs\user\USER_GUIDE.md",
    "docs\user\TROUBLESHOOTING.md"
)) {
    if (-not (Test-Path (Join-Path $repo $required))) {
        throw "Missing required packaging file $required"
    }
}

Write-Output "Packaging checks passed"
