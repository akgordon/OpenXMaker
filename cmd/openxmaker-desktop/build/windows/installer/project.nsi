; OpenXMaker 1.0.0 user-level NSIS installer.
; Settings in %AppData%\OpenXMaker are preserved on upgrade and uninstall.
; Uninstall deletes only files installed by OpenXMaker and removes directories only when empty.

!define INFO_PROJECTNAME    "OpenXMaker"
!define INFO_COMPANYNAME    "OpenXMaker"
!define INFO_PRODUCTNAME    "OpenXMaker"
!define INFO_PRODUCTVERSION "1.0.0"
!define INFO_COPYRIGHT      "Copyright (c) 2026 Alan Gordon and OpenXMaker contributors"
!define PRODUCT_EXECUTABLE  "OpenXMaker.exe"
!define UNINST_KEY_NAME     "OpenXMaker"
!define REQUEST_EXECUTION_LEVEL "user"
!define WAILS_INSTALL_SCOPE "user"
!define WEBVIEW2_CLIENT     "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
!define OPENXMAKER_KEY      "Software\OpenXMaker"
!define PROFILE_NAME        "X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer"

!include "wails_tools.nsh"
!include "LogicLib.nsh"
!include "StrFunc.nsh"
!include "webview2.nsh"
${StrStr}
${UnStrStr}
${StrCase}
${UnStrCase}

VIProductVersion "1.0.0.0"
VIFileVersion    "1.0.0.0"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

ManifestDPIAware true

!include "MUI.nsh"
!include "Sections.nsh"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_FINISHPAGE_NOAUTOCLOSE
!define MUI_ABORTWARNING

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\..\..\..\..\LICENSE"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Name "${INFO_PRODUCTNAME} ${INFO_PRODUCTVERSION}"
!ifdef ARG_RELEASE_OUTFILE
  OutFile "${ARG_RELEASE_OUTFILE}"
!else
  OutFile "..\..\bin\OpenXMaker-1.0.0-windows-x64-setup.exe"
!endif
InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
ShowInstDetails show

Var ExistingInstallDir
Var ExistingInstallFound
Var AllowOwnedOverwrite
Var WebView2BootstrapExit
Var ShortcutTarget
Var ShortcutArgs
Var ShortcutReadable
Var ExpectedShortcutTarget
Var ShortcutOwnedEvidence

!include "registration.nsh"

Function .onInit
   !insertmacro wails.checkArchitecture
   StrCpy $ExistingInstallFound "0"
   StrCpy $ExistingInstallDir ""
   StrCpy $AllowOwnedOverwrite "0"
   Call LoadExistingInstallEvidence
FunctionEnd

Function EnsureWebView2
    Call WebView2Present
    Pop $1
    ${If} $1 == "1"
        DetailPrint "Microsoft Edge WebView2 Runtime is already installed."
        Return
    ${EndIf}

    DetailPrint "Installing Microsoft Edge WebView2 Runtime..."
    InitPluginsDir
    CreateDirectory "$pluginsdir\webview2bootstrapper"
    SetOutPath "$pluginsdir\webview2bootstrapper"
    File "tmp\MicrosoftEdgeWebview2Setup.exe"
    ClearErrors
    ExecWait '"$pluginsdir\webview2bootstrapper\MicrosoftEdgeWebview2Setup.exe" /silent /install' $WebView2BootstrapExit
    ${If} ${Errors}
        MessageBox MB_OK|MB_ICONSTOP "OpenXMaker could not start the Microsoft WebView2 installer.$\r$\n$\r$\nInstall the Evergreen WebView2 Runtime from Microsoft, then run this installer again.$\r$\nhttps://developer.microsoft.com/microsoft-edge/webview2/"
        Abort
    ${EndIf}

    ${If} $WebView2BootstrapExit != 0
    ${AndIf} $WebView2BootstrapExit != 3010
        MessageBox MB_OK|MB_ICONSTOP "Microsoft Edge WebView2 Runtime installation failed (exit code $WebView2BootstrapExit).$\r$\n$\r$\nOpenXMaker cannot start without WebView2. Install the Evergreen WebView2 Runtime from Microsoft, then run this installer again.$\r$\nhttps://developer.microsoft.com/microsoft-edge/webview2/"
        Abort
    ${EndIf}

    Call WebView2Present
    Pop $1
    ${If} $1 == "1"
        ${If} $WebView2BootstrapExit == 3010
            MessageBox MB_OK|MB_ICONEXCLAMATION "WebView2 Runtime was installed, but Windows reported that a restart is required. Restart Windows before starting OpenXMaker."
        ${EndIf}
        Return
    ${EndIf}

    ${If} $WebView2BootstrapExit == 3010
        MessageBox MB_OK|MB_ICONSTOP "WebView2 Runtime installation requested a restart, but the runtime is not available yet. Restart Windows, install WebView2 from Microsoft if needed, then run this installer again.$\r$\nhttps://developer.microsoft.com/microsoft-edge/webview2/"
        Abort
    ${EndIf}

    MessageBox MB_OK|MB_ICONSTOP "Microsoft Edge WebView2 Runtime installation failed (exit code $WebView2BootstrapExit).$\r$\n$\r$\nOpenXMaker cannot start without WebView2. Install the Evergreen WebView2 Runtime from Microsoft, then run this installer again.$\r$\nhttps://developer.microsoft.com/microsoft-edge/webview2/"
    Abort
FunctionEnd

Function ReadShortcut
    ; Input $R9 = .lnk path. Outputs $ShortcutReadable, $ShortcutTarget, $ShortcutArgs.
    StrCpy $ShortcutReadable "0"
    StrCpy $ShortcutTarget ""
    StrCpy $ShortcutArgs ""
    System::Call 'kernel32::SetEnvironmentVariable(t, t) i("OPENXMAKER_LNK", R9)'
    nsExec::ExecToStack 'powershell.exe -NoProfile -NonInteractive -Command "[Console]::Out.Write(((New-Object -ComObject WScript.Shell).CreateShortcut([string]$$env:OPENXMAKER_LNK).TargetPath) + [char]9 + ((New-Object -ComObject WScript.Shell).CreateShortcut([string]$$env:OPENXMAKER_LNK).Arguments))"'
    Pop $0
    Pop $1
    ${If} $0 != 0
        Return
    ${EndIf}
    ${StrStr} $2 $1 "$\t"
    ${If} $2 == ""
        StrCpy $ShortcutTarget $1
        StrCpy $ShortcutArgs ""
    ${Else}
        StrLen $3 $1
        StrLen $4 $2
        IntOp $5 $3 - $4
        StrCpy $ShortcutTarget $1 $5
        StrCpy $ShortcutArgs $2 "" 1
    ${EndIf}
    ${If} $ShortcutTarget == ""
        Return
    ${EndIf}
    StrCpy $ShortcutReadable "1"
FunctionEnd

Function PathsEqual
    ; Inputs $R8 and $R7. Output $1 = 1 if equal ignoring case.
    ; Failed or empty normalizations are not treated as equal.
    System::Call 'kernel32::GetFullPathNameW(w R8, i 1024, w .r2, p 0) i .r0'
    StrCpy $4 $0
    System::Call 'kernel32::GetFullPathNameW(w R7, i 1024, w .r3, p 0) i .r0'
    StrCpy $1 "0"
    IntCmp $4 0 paths_done
    IntCmp $4 1024 paths_done 0 paths_done
    IntCmp $0 0 paths_done
    IntCmp $0 1024 paths_done 0 paths_done
    StrCmp $2 "" paths_done
    StrCmp $3 "" paths_done
    ${StrCase} $2 $2 "L"
    ${StrCase} $3 $3 "L"
    ${If} $2 == $3
        StrCpy $1 "1"
    ${EndIf}
    paths_done:
FunctionEnd

Function PathExists
    ; Input $R9. Output $0 = 1 if the path exists.
    System::Call 'kernel32::GetFileAttributesW(w "$R9") i .r1'
    StrCpy $0 "0"
    ${If} $1 != -1
        StrCpy $0 "1"
    ${EndIf}
FunctionEnd

Function PathIsDirectory
    ; Input $R9. Output $0 = 1 if the path is an existing directory.
    System::Call 'kernel32::GetFileAttributesW(w "$R9") i .r1'
    StrCpy $0 "0"
    ${If} $1 != -1
        IntOp $2 $1 & 16
        ${If} $2 != 0
            StrCpy $0 "1"
        ${EndIf}
    ${EndIf}
FunctionEnd

Function CheckOwnedFile
    ; Input $R9 = path. Collision if a directory occupies the name.
    ; On first install, any existing file is a collision.
    Call PathIsDirectory
    ${If} $0 == "1"
        MessageBox MB_OK|MB_ICONSTOP "The selected folder already contains a directory at an OpenXMaker filename:$\r$\n$R9$\r$\n$\r$\nChoose a different folder or remove the conflicting directory."
        Abort
    ${EndIf}
    Call PathExists
    ${If} $0 == "1"
        ${If} $AllowOwnedOverwrite != "1"
            MessageBox MB_OK|MB_ICONSTOP "The selected folder already contains an unrelated file at an OpenXMaker filename:$\r$\n$R9$\r$\n$\r$\nChoose a different folder or remove the unrelated file."
            Abort
        ${EndIf}
    ${EndIf}
FunctionEnd

Function CheckOwnedDirectory
    ; Input $R9. If the path exists, it must be a directory.
    Call PathExists
    ${If} $0 == "1"
        Call PathIsDirectory
        ${If} $0 != "1"
            MessageBox MB_OK|MB_ICONSTOP "The selected folder already contains a file where OpenXMaker needs a directory:$\r$\n$R9$\r$\n$\r$\nChoose a different folder or remove the conflicting file."
            Abort
        ${EndIf}
    ${EndIf}
FunctionEnd

Function CheckOwnedShortcut
    ; $R9 = lnk path, $R8 = expected target. $ShortcutOwnedEvidence = "1" if ownership evidence exists.
    IfFileExists "$R9" 0 done
        Call ReadShortcut
        ${If} $ShortcutReadable != "1"
            MessageBox MB_OK|MB_ICONSTOP "An existing shortcut could not be identified as belonging to OpenXMaker:$\r$\n$R9$\r$\n$\r$\nRename or remove that shortcut, then run this installer again."
            Abort
        ${EndIf}
        StrCpy $ExpectedShortcutTarget $R8
        StrCpy $R8 $ShortcutTarget
        StrCpy $R7 $ExpectedShortcutTarget
        Call PathsEqual
        ${If} $1 != "1"
        ${OrIf} $ShortcutArgs != ""
        ${OrIf} $ShortcutOwnedEvidence != "1"
            MessageBox MB_OK|MB_ICONSTOP "An existing shortcut is not owned by this OpenXMaker installation:$\r$\n$R9$\r$\n$\r$\nRename or remove that shortcut, then run this installer again."
            Abort
        ${EndIf}
    done:
FunctionEnd

Function CheckInstallTarget
    ${If} $ExistingInstallFound == "ambiguous"
        MessageBox MB_OK|MB_ICONSTOP "Windows has an incomplete, stale, or unrecognized OpenXMaker installation registration.$\r$\n$\r$\nThe installer will not overwrite files or shortcuts based on a leftover path value alone. Uninstall the existing OpenXMaker installation if it is still present, or remove only the leftover OpenXMaker registration after confirming that no OpenXMaker installation remains. This installer will not delete registry entries or existing files automatically."
        Abort
    ${EndIf}
    ${If} $ExistingInstallFound == "1"
        StrCpy $R8 $ExistingInstallDir
        StrCpy $R7 $INSTDIR
        Call PathsEqual
        ${If} $1 != "1"
            MessageBox MB_OK|MB_ICONSTOP "OpenXMaker is already installed in:$\r$\n$ExistingInstallDir$\r$\n$\r$\nUninstall the existing OpenXMaker installation before installing to a different folder."
            Abort
        ${EndIf}
        StrCpy $AllowOwnedOverwrite "1"
    ${Else}
        StrCpy $AllowOwnedOverwrite "0"
    ${EndIf}

    StrCpy $R9 $INSTDIR
    Call PathExists
    ${If} $0 == "1"
        Call PathIsDirectory
        ${If} $0 != "1"
            MessageBox MB_OK|MB_ICONSTOP "The selected install path is a file, not a folder. Choose a different folder."
            Abort
        ${EndIf}
    ${EndIf}

    StrCpy $R9 "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\uninstall.exe"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs"
    Call CheckOwnedDirectory
    StrCpy $R9 "$INSTDIR\docs\licenses"
    Call CheckOwnedDirectory
    StrCpy $R9 "$INSTDIR\profiles"
    Call CheckOwnedDirectory
    StrCpy $R9 "$INSTDIR\docs\LICENSE"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\DISCLAIMER.md"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\THIRD_PARTY_NOTICES.md"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\QUICK_START.md"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\USER_GUIDE.md"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\TROUBLESHOOTING.md"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\RELEASE_NOTES.md"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\PORTABLE.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\INDEX.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\NSIS_COPYING.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\go_LICENSE.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\git.sr.ht_~jackmordaunt_go-toast_v2.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_bep_debounce.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_gabriel-vasile_mimetype.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_google_uuid.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_go-ole_go-ole.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_gorilla_websocket.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_leaanthony_go-ansi-parser.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_leaanthony_slicer.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_leaanthony_u.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_pkg_browser.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_pkg_errors.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_rivo_uniseg.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_samber_lo.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_tkrajina_go-reflector.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_wailsapp_go-webview2.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\github.com_wailsapp_wails_v2.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\golang.org_x_net.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\golang.org_x_sys.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\golang.org_x_text.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\docs\licenses\golang.org_x_crypto.txt"
    Call CheckOwnedFile
    StrCpy $R9 "$INSTDIR\profiles\${PROFILE_NAME}"
    Call CheckOwnedFile

    StrCpy $R9 "$SMPROGRAMS\${INFO_PRODUCTNAME}"
    Call CheckOwnedDirectory
    StrCpy $R9 "$SMPROGRAMS\${INFO_PRODUCTNAME}\${INFO_PRODUCTNAME}.lnk"
    StrCpy $R8 "$INSTDIR\${PRODUCT_EXECUTABLE}"
    StrCpy $ShortcutOwnedEvidence "0"
    ${If} $AllowOwnedOverwrite == "1"
        StrCpy $ShortcutOwnedEvidence "1"
    ${EndIf}
    Call CheckOwnedShortcut
    StrCpy $R9 "$SMPROGRAMS\${INFO_PRODUCTNAME}\Uninstall ${INFO_PRODUCTNAME}.lnk"
    StrCpy $R8 "$INSTDIR\uninstall.exe"
    StrCpy $ShortcutOwnedEvidence "0"
    ${If} $AllowOwnedOverwrite == "1"
        StrCpy $ShortcutOwnedEvidence "1"
    ${EndIf}
    Call CheckOwnedShortcut

    ; A legacy desktop-shortcut.installed file is not treated as owned.
    ; Review 05 neither creates nor deletes that marker.
FunctionEnd

Function AbortIfWriteFailed
    ${If} ${Errors}
        MessageBox MB_OK|MB_ICONSTOP "OpenXMaker could not write an installation file. The installation did not complete."
        Abort
    ${EndIf}
FunctionEnd

Section "OpenXMaker" SEC_APP
    SectionIn RO
    !insertmacro wails.setShellContext

    Call CheckInstallTarget
    Call CheckDesktopShortcutTarget
    Call EnsureWebView2

    ClearErrors
    SetOutPath $INSTDIR
    Call AbortIfWriteFailed
    !insertmacro wails.files
    Call AbortIfWriteFailed

    SetOutPath "$INSTDIR\docs"
    Call AbortIfWriteFailed
    File "..\..\..\..\..\LICENSE"
    File "..\..\..\..\..\DISCLAIMER.md"
    File "..\..\..\..\..\THIRD_PARTY_NOTICES.md"
    File "..\..\..\..\..\docs\user\QUICK_START.md"
    File "..\..\..\..\..\docs\user\USER_GUIDE.md"
    File "..\..\..\..\..\docs\user\TROUBLESHOOTING.md"
    File "..\..\..\..\..\docs\user\RELEASE_NOTES.md"
    File "..\..\..\..\..\docs\user\PORTABLE.txt"
    Call AbortIfWriteFailed
    SetOutPath "$INSTDIR\docs\licenses"
    Call AbortIfWriteFailed
    File /r "..\..\..\..\..\third_party\licenses\*.*"
    Call AbortIfWriteFailed

    SetOutPath "$INSTDIR\profiles"
    Call AbortIfWriteFailed
    File "..\..\..\..\..\profiles\orcaslicer\X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer"
    Call AbortIfWriteFailed

    SetOutPath $INSTDIR
    CreateDirectory "$SMPROGRAMS\${INFO_PRODUCTNAME}"
    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}" "" "$INSTDIR\${PRODUCT_EXECUTABLE}" 0
    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}\Uninstall ${INFO_PRODUCTNAME}.lnk" "$INSTDIR\uninstall.exe" "" "$INSTDIR\uninstall.exe" 0
    Call AbortIfWriteFailed

    WriteRegStr HKCU "${OPENXMAKER_KEY}" "InstallDir" "$INSTDIR"
    !insertmacro wails.writeUninstaller
    WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
    Call AbortIfWriteFailed
SectionEnd

Section "Desktop shortcut" SEC_DESKTOP
    !insertmacro wails.setShellContext
    SetOutPath $INSTDIR
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}" "" "$INSTDIR\${PRODUCT_EXECUTABLE}" 0
    Call AbortIfWriteFailed
    ClearErrors
    WriteRegStr HKCU "${OPENXMAKER_KEY}" "DesktopShortcut" "1"
    Call AbortIfWriteFailed
SectionEnd

Function CheckDesktopShortcutTarget
    ${If} ${SectionIsSelected} ${SEC_DESKTOP}
        ReadRegStr $0 HKCU "${OPENXMAKER_KEY}" "DesktopShortcut"
        StrCpy $R9 "$DESKTOP\${INFO_PRODUCTNAME}.lnk"
        StrCpy $R8 "$INSTDIR\${PRODUCT_EXECUTABLE}"
        StrCpy $ShortcutOwnedEvidence "0"
        ${If} $AllowOwnedOverwrite == "1"
        ${AndIf} $0 == "1"
            StrCpy $ShortcutOwnedEvidence "1"
        ${EndIf}
        Call CheckOwnedShortcut
    ${EndIf}
FunctionEnd

Function un.ReadShortcut
    StrCpy $ShortcutReadable "0"
    StrCpy $ShortcutTarget ""
    StrCpy $ShortcutArgs ""
    System::Call 'kernel32::SetEnvironmentVariable(t, t) i("OPENXMAKER_LNK", R9)'
    nsExec::ExecToStack 'powershell.exe -NoProfile -NonInteractive -Command "[Console]::Out.Write(((New-Object -ComObject WScript.Shell).CreateShortcut([string]$$env:OPENXMAKER_LNK).TargetPath) + [char]9 + ((New-Object -ComObject WScript.Shell).CreateShortcut([string]$$env:OPENXMAKER_LNK).Arguments))"'
    Pop $0
    Pop $1
    ${If} $0 != 0
        Return
    ${EndIf}
    ${UnStrStr} $2 $1 "$\t"
    ${If} $2 == ""
        StrCpy $ShortcutTarget $1
        StrCpy $ShortcutArgs ""
    ${Else}
        StrLen $3 $1
        StrLen $4 $2
        IntOp $5 $3 - $4
        StrCpy $ShortcutTarget $1 $5
        StrCpy $ShortcutArgs $2 "" 1
    ${EndIf}
    ${If} $ShortcutTarget == ""
        Return
    ${EndIf}
    StrCpy $ShortcutReadable "1"
FunctionEnd

Function un.PathsEqual
    System::Call 'kernel32::GetFullPathNameW(w R8, i 1024, w .r2, p 0) i .r0'
    StrCpy $4 $0
    System::Call 'kernel32::GetFullPathNameW(w R7, i 1024, w .r3, p 0) i .r0'
    StrCpy $1 "0"
    IntCmp $4 0 un_paths_done
    IntCmp $4 1024 un_paths_done 0 un_paths_done
    IntCmp $0 0 un_paths_done
    IntCmp $0 1024 un_paths_done 0 un_paths_done
    StrCmp $2 "" un_paths_done
    StrCmp $3 "" un_paths_done
    ${UnStrCase} $2 $2 "L"
    ${UnStrCase} $3 $3 "L"
    ${If} $2 == $3
        StrCpy $1 "1"
    ${EndIf}
    un_paths_done:
FunctionEnd

Function un.DeleteOwnedShortcut
    ; $R9 = lnk, $R8 = expected target. Delete only if readable, target matches, and args are empty.
    IfFileExists "$R9" 0 done
        Call un.ReadShortcut
        ${If} $ShortcutReadable != "1"
            Return
        ${EndIf}
        StrCpy $R7 $R8
        StrCpy $R8 $ShortcutTarget
        Call un.PathsEqual
        ${If} $1 == "1"
        ${AndIf} $ShortcutArgs == ""
            Delete "$R9"
        ${EndIf}
    done:
FunctionEnd

Section "uninstall"
    !insertmacro wails.setShellContext

    ; Do not delete %AppData%\OpenXMaker settings or WebView2 user data.
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Delete "$INSTDIR\uninstall.exe"

    Delete "$INSTDIR\docs\LICENSE"
    Delete "$INSTDIR\docs\DISCLAIMER.md"
    Delete "$INSTDIR\docs\THIRD_PARTY_NOTICES.md"
    Delete "$INSTDIR\docs\QUICK_START.md"
    Delete "$INSTDIR\docs\USER_GUIDE.md"
    Delete "$INSTDIR\docs\TROUBLESHOOTING.md"
    Delete "$INSTDIR\docs\RELEASE_NOTES.md"
    Delete "$INSTDIR\docs\PORTABLE.txt"
    Delete "$INSTDIR\docs\licenses\INDEX.txt"
    Delete "$INSTDIR\docs\licenses\NSIS_COPYING.txt"
    Delete "$INSTDIR\docs\licenses\go_LICENSE.txt"
    Delete "$INSTDIR\docs\licenses\git.sr.ht_~jackmordaunt_go-toast_v2.txt"
    Delete "$INSTDIR\docs\licenses\github.com_bep_debounce.txt"
    Delete "$INSTDIR\docs\licenses\github.com_gabriel-vasile_mimetype.txt"
    Delete "$INSTDIR\docs\licenses\github.com_google_uuid.txt"
    Delete "$INSTDIR\docs\licenses\github.com_go-ole_go-ole.txt"
    Delete "$INSTDIR\docs\licenses\github.com_gorilla_websocket.txt"
    Delete "$INSTDIR\docs\licenses\github.com_leaanthony_go-ansi-parser.txt"
    Delete "$INSTDIR\docs\licenses\github.com_leaanthony_slicer.txt"
    Delete "$INSTDIR\docs\licenses\github.com_leaanthony_u.txt"
    Delete "$INSTDIR\docs\licenses\github.com_pkg_browser.txt"
    Delete "$INSTDIR\docs\licenses\github.com_pkg_errors.txt"
    Delete "$INSTDIR\docs\licenses\github.com_rivo_uniseg.txt"
    Delete "$INSTDIR\docs\licenses\github.com_samber_lo.txt"
    Delete "$INSTDIR\docs\licenses\github.com_tkrajina_go-reflector.txt"
    Delete "$INSTDIR\docs\licenses\github.com_wailsapp_go-webview2.txt"
    Delete "$INSTDIR\docs\licenses\github.com_wailsapp_wails_v2.txt"
    Delete "$INSTDIR\docs\licenses\golang.org_x_net.txt"
    Delete "$INSTDIR\docs\licenses\golang.org_x_sys.txt"
    Delete "$INSTDIR\docs\licenses\golang.org_x_text.txt"
    Delete "$INSTDIR\docs\licenses\golang.org_x_crypto.txt"
    RMDir "$INSTDIR\docs\licenses"
    RMDir "$INSTDIR\docs"

    Delete "$INSTDIR\profiles\${PROFILE_NAME}"
    RMDir "$INSTDIR\profiles"

    ReadRegStr $0 HKCU "${OPENXMAKER_KEY}" "DesktopShortcut"
    ${If} $0 == "1"
        StrCpy $R9 "$DESKTOP\${INFO_PRODUCTNAME}.lnk"
        StrCpy $R8 "$INSTDIR\${PRODUCT_EXECUTABLE}"
        Call un.DeleteOwnedShortcut
    ${EndIf}
    RMDir "$INSTDIR"

    StrCpy $R9 "$SMPROGRAMS\${INFO_PRODUCTNAME}\${INFO_PRODUCTNAME}.lnk"
    StrCpy $R8 "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Call un.DeleteOwnedShortcut
    StrCpy $R9 "$SMPROGRAMS\${INFO_PRODUCTNAME}\Uninstall ${INFO_PRODUCTNAME}.lnk"
    StrCpy $R8 "$INSTDIR\uninstall.exe"
    Call un.DeleteOwnedShortcut
    RMDir "$SMPROGRAMS\${INFO_PRODUCTNAME}"

    DeleteRegKey HKCU "${OPENXMAKER_KEY}"
    !insertmacro wails.deleteUninstaller
SectionEnd
