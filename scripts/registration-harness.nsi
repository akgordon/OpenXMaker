; Isolated NSIS harness for EvaluateExistingInstall and LoadExistingInstallEvidence.
; Does not install OpenXMaker and does not read or write the real OpenXMaker registry keys.
Unicode true
RequestExecutionLevel user
OutFile "$%TEMP%\openxmaker-registration-harness.exe"
SilentInstall silent
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\OpenXMakerHarness"
!define OPENXMAKER_KEY "Software\OpenXMakerHarness"
!include "LogicLib.nsh"
!include "StrFunc.nsh"
${StrCase}

Var ExistingInstallDir
Var ExistingInstallFound
!include "..\cmd\openxmaker-desktop\build\windows\installer\registration.nsh"

Function ResetComplete
    StrCpy $RegDisplayName "OpenXMaker"
    StrCpy $RegDisplayVersion "1.0.0"
    StrCpy $RegPublisher "OpenXMaker"
    StrCpy $RegUninstallString '"$%TEMP%\oxm-reg-harness\uninstall.exe"'
    StrCpy $RegInstallLocation "$%TEMP%\oxm-reg-harness"
    StrCpy $RegInstallDir "$%TEMP%\oxm-reg-harness"
    StrCpy $RegExeExists "1"
    StrCpy $RegUninstallerExists "1"
    StrCpy $RegExeProduct "OpenXMaker"
    StrCpy $RegUninstallerProduct "OpenXMaker"
FunctionEnd

Function ClearHarnessReg
    DeleteRegKey HKCU "${UNINST_KEY}"
    DeleteRegKey HKCU "${OPENXMAKER_KEY}"
FunctionEnd

Function WriteCompleteHarnessReg
    ; Input $R6 = install directory used for both path values.
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "OpenXMaker"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "1.0.0"
    WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "OpenXMaker"
    WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$R6\uninstall.exe"'
    WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$R6"
    WriteRegStr HKCU "${OPENXMAKER_KEY}" "InstallDir" "$R6"
FunctionEnd

Function WriteLoadResult
    ; Input $R5 = case name. Writes found, products, and discovered directory.
    FileWrite $9 "$R5=$ExistingInstallFound|$RegExeProduct|$RegUninstallerProduct|$ExistingInstallDir$\r$\n"
FunctionEnd

Section
    FileOpen $9 "$%TEMP%\openxmaker-registration-harness.txt" w

    StrCpy $RegDisplayName ""
    StrCpy $RegDisplayVersion ""
    StrCpy $RegPublisher ""
    StrCpy $RegUninstallString ""
    StrCpy $RegInstallLocation ""
    StrCpy $RegInstallDir ""
    StrCpy $RegExeExists "0"
    StrCpy $RegUninstallerExists "0"
    StrCpy $RegExeProduct ""
    StrCpy $RegUninstallerProduct ""
    Call EvaluateExistingInstall
    FileWrite $9 "none=$ExistingInstallFound$\r$\n"

    StrCpy $RegDisplayName ""
    StrCpy $RegDisplayVersion ""
    StrCpy $RegPublisher ""
    StrCpy $RegUninstallString ""
    StrCpy $RegInstallLocation ""
    StrCpy $RegInstallDir "$%TEMP%\oxm-reg-harness"
    StrCpy $RegExeExists "1"
    StrCpy $RegUninstallerExists "1"
    StrCpy $RegExeProduct "OpenXMaker"
    StrCpy $RegUninstallerProduct "OpenXMaker"
    Call EvaluateExistingInstall
    FileWrite $9 "lone-installdir=$ExistingInstallFound$\r$\n"

    StrCpy $RegDisplayName ""
    StrCpy $RegDisplayVersion ""
    StrCpy $RegPublisher ""
    StrCpy $RegUninstallString ""
    StrCpy $RegInstallLocation "$%TEMP%\oxm-reg-harness"
    StrCpy $RegInstallDir ""
    Call EvaluateExistingInstall
    FileWrite $9 "lone-installlocation=$ExistingInstallFound$\r$\n"

    Call ResetComplete
    Call EvaluateExistingInstall
    FileWrite $9 "complete=$ExistingInstallFound$\r$\n"

    Call ResetComplete
    StrCpy $RegInstallDir "$%TEMP%\oxm-reg-other"
    Call EvaluateExistingInstall
    FileWrite $9 "path-mismatch=$ExistingInstallFound$\r$\n"

    Call ResetComplete
    StrCpy $RegExeExists "0"
    Call EvaluateExistingInstall
    FileWrite $9 "missing-exe=$ExistingInstallFound$\r$\n"

    Call ResetComplete
    StrCpy $RegExeProduct "NotOpenXMaker"
    Call EvaluateExistingInstall
    FileWrite $9 "wrong-product=$ExistingInstallFound$\r$\n"

    Call ResetComplete
    StrCpy $RegUninstallString '"$%TEMP%\oxm-reg-harness\uninstall.exe'
    Call EvaluateExistingInstall
    FileWrite $9 "malformed-quote=$ExistingInstallFound$\r$\n"

    Call ResetComplete
    StrCpy $RegInstallLocation "$%OXM_HARNESS_OVERLONG%"
    StrCpy $RegInstallDir "$%OXM_HARNESS_OVERLONG%"
    Call EvaluateExistingInstall
    FileWrite $9 "overlong-path=$ExistingInstallFound$\r$\n"

    Call ClearHarnessReg
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-none"
    Call WriteLoadResult

    Call ClearHarnessReg
    WriteRegStr HKCU "${OPENXMAKER_KEY}" "InstallDir" "$%OXM_HARNESS_DIR%"
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-lone-installdir"
    Call WriteLoadResult

    Call ClearHarnessReg
    WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$%OXM_HARNESS_DIR%"
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-lone-installlocation"
    Call WriteLoadResult

    Call ClearHarnessReg
    StrCpy $R6 "$%OXM_HARNESS_DIR%"
    Call WriteCompleteHarnessReg
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-complete"
    Call WriteLoadResult

    Call ClearHarnessReg
    StrCpy $R6 "$%OXM_HARNESS_DIR_SPACES%"
    Call WriteCompleteHarnessReg
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-complete-spaces"
    Call WriteLoadResult

    Call ClearHarnessReg
    StrCpy $R6 "$%OXM_HARNESS_WRONG_APP%"
    Call WriteCompleteHarnessReg
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-wrong-app"
    Call WriteLoadResult

    Call ClearHarnessReg
    StrCpy $R6 "$%OXM_HARNESS_WRONG_UNINST%"
    Call WriteCompleteHarnessReg
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-wrong-uninstaller"
    Call WriteLoadResult

    Call ClearHarnessReg
    StrCpy $R6 "$%OXM_HARNESS_MISSING_EXE%"
    Call WriteCompleteHarnessReg
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-missing-exe"
    Call WriteLoadResult

    Call ClearHarnessReg
    StrCpy $R6 "$%OXM_HARNESS_UNREADABLE%"
    Call WriteCompleteHarnessReg
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-unreadable-exe"
    Call WriteLoadResult

    Call ClearHarnessReg
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "OpenXMaker"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "1.0.0"
    WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "OpenXMaker"
    WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$%OXM_HARNESS_DIR%\uninstall.exe"'
    WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$%OXM_HARNESS_DIR%"
    WriteRegStr HKCU "${OPENXMAKER_KEY}" "InstallDir" "$%OXM_HARNESS_OTHER%"
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-path-mismatch"
    Call WriteLoadResult

    Call ClearHarnessReg
    StrCpy $R6 "$%OXM_HARNESS_DIR%"
    Call WriteCompleteHarnessReg
    WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$%OXM_HARNESS_DIR%\uninstall.exe'
    Call LoadExistingInstallEvidence
    StrCpy $R5 "load-malformed-quote"
    Call WriteLoadResult

    Call ClearHarnessReg
    FileClose $9
SectionEnd
