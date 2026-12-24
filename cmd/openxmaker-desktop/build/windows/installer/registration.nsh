; Complete current-user OpenXMaker registration checks.
; A leftover path value alone is not evidence that files in that folder are owned.

!ifndef OPENXMAKER_REGISTRATION_NSH
!define OPENXMAKER_REGISTRATION_NSH

Var RegDisplayName
Var RegDisplayVersion
Var RegPublisher
Var RegUninstallString
Var RegInstallLocation
Var RegInstallDir
Var RegExeProduct
Var RegUninstallerProduct
Var RegExeExists
Var RegUninstallerExists
Var RegAnyValue
Var NormalizedInstallLocation
Var NormalizedInstallDir
Var NormalizedUninstallString
Var ExpectedUninstallerPath
Var ExistingInstallProbeDir
Var ProductReadName
Var ProductReadExit
Var ProductReadText
Var NormalizeOk
Var QuoteOk

Function NormalizePath
    ; Input $R9. Output $R8 = full path, lower case, no trailing slash.
    ; $NormalizeOk = 1 only when GetFullPathNameW succeeds within the buffer.
    Push $0
    Push $1
    Push $2
    StrCpy $NormalizeOk "0"
    StrCpy $R8 ""
    System::Call 'kernel32::GetFullPathNameW(w R9, i 1024, w .R8, p 0) i .r0'
    IntCmp $0 0 normalize_done
    IntCmp $0 1024 normalize_done 0 normalize_done
    StrCmp $R8 "" normalize_done
    ${StrCase} $R8 $R8 "L"
    StrLen $0 $R8
    IntCmp $0 3 normalize_accept normalize_accept 0
    IntOp $1 $0 - 1
    StrCpy $2 $R8 1 $1
    StrCmp $2 "\" 0 normalize_accept
        StrCpy $R8 $R8 $1
    normalize_accept:
        StrCmp $R8 "" normalize_done
        StrCpy $NormalizeOk "1"
        Goto normalize_done
    normalize_done:
    StrCmp $NormalizeOk "1" 0 normalize_fail
        Goto normalize_restore
    normalize_fail:
        StrCpy $R8 ""
    normalize_restore:
    Pop $2
    Pop $1
    Pop $0
FunctionEnd

Function StripQuotes
    ; Input $R9. Output $R8 without surrounding quotes.
    ; $QuoteOk = 0 for a malformed quoted uninstaller string.
    Push $0
    Push $1
    Push $2
    StrCpy $QuoteOk "1"
    StrCpy $R8 $R9
    StrCmp $R8 "" strip_malformed
    StrCpy $0 $R8 1
    StrCmp $0 "$\"" 0 strip_unquoted
        StrLen $1 $R8
        IntCmp $1 2 strip_malformed strip_malformed 0
        IntOp $2 $1 - 1
        StrCpy $0 $R8 1 $2
        StrCmp $0 "$\"" 0 strip_malformed
        IntOp $1 $1 - 2
        IntCmp $1 0 strip_malformed strip_malformed 0
        StrCpy $R8 $R8 $1 1
        StrCmp $R8 "" strip_malformed
        StrCpy $0 $R8 1
        StrCmp $0 "$\"" strip_malformed
        Goto strip_done
    strip_unquoted:
        StrLen $1 $R8
        IntOp $1 $1 - 1
        StrCpy $0 $R8 1 $1
        StrCmp $0 "$\"" strip_malformed
        Goto strip_done
    strip_malformed:
        StrCpy $QuoteOk "0"
        StrCpy $R8 ""
    strip_done:
    Pop $2
    Pop $1
    Pop $0
FunctionEnd

Function ReadExeProductName
    ; Input $R9 = executable path. Output $ProductReadName.
    ; Preserves caller $0 and $1. A failed lookup leaves $ProductReadName empty.
    Push $0
    Push $1
    StrCpy $ProductReadName ""
    StrCpy $ProductReadExit ""
    StrCpy $ProductReadText ""
    IfFileExists "$R9" 0 read_product_done
        System::Call 'kernel32::SetEnvironmentVariable(t, t) i("OPENXMAKER_EXE", R9)'
        nsExec::ExecToStack 'powershell.exe -NoProfile -NonInteractive -Command "[Console]::Out.Write([string](Get-Item -LiteralPath $$env:OPENXMAKER_EXE).VersionInfo.ProductName)"'
        Pop $ProductReadExit
        Pop $ProductReadText
        StrCmp $ProductReadExit 0 0 read_product_done
        StrCpy $ProductReadName $ProductReadText
    read_product_done:
    Pop $1
    Pop $0
FunctionEnd

Function EvaluateExistingInstall
    ; Uses the Reg* variables. Sets ExistingInstallFound and ExistingInstallDir.
    StrCpy $ExistingInstallFound "0"
    StrCpy $ExistingInstallDir ""
    StrCpy $RegAnyValue "0"
    StrCmp $RegDisplayName "" +2
        StrCpy $RegAnyValue "1"
    StrCmp $RegDisplayVersion "" +2
        StrCpy $RegAnyValue "1"
    StrCmp $RegPublisher "" +2
        StrCpy $RegAnyValue "1"
    StrCmp $RegUninstallString "" +2
        StrCpy $RegAnyValue "1"
    StrCmp $RegInstallLocation "" +2
        StrCpy $RegAnyValue "1"
    StrCmp $RegInstallDir "" +2
        StrCpy $RegAnyValue "1"
    StrCmp $RegAnyValue "1" 0 evaluate_none

    StrCmp $RegDisplayName "OpenXMaker" 0 evaluate_ambiguous
    StrCmp $RegDisplayVersion "1.0.0" 0 evaluate_ambiguous
    StrCmp $RegPublisher "OpenXMaker" 0 evaluate_ambiguous
    StrCmp $RegUninstallString "" evaluate_ambiguous
    StrCmp $RegInstallLocation "" evaluate_ambiguous
    StrCmp $RegInstallDir "" evaluate_ambiguous

    StrCpy $R9 $RegInstallLocation
    Call NormalizePath
    StrCmp $NormalizeOk "1" 0 evaluate_ambiguous
    StrCpy $NormalizedInstallLocation $R8
    StrCpy $R9 $RegInstallDir
    Call NormalizePath
    StrCmp $NormalizeOk "1" 0 evaluate_ambiguous
    StrCpy $NormalizedInstallDir $R8
    StrCmp $NormalizedInstallLocation "" evaluate_ambiguous
    StrCmp $NormalizedInstallDir "" evaluate_ambiguous
    StrCmp $NormalizedInstallLocation $NormalizedInstallDir 0 evaluate_ambiguous

    StrCpy $R9 $RegUninstallString
    Call StripQuotes
    StrCmp $QuoteOk "1" 0 evaluate_ambiguous
    StrCpy $R9 $R8
    Call NormalizePath
    StrCmp $NormalizeOk "1" 0 evaluate_ambiguous
    StrCpy $NormalizedUninstallString $R8
    StrCpy $R9 "$NormalizedInstallDir\uninstall.exe"
    Call NormalizePath
    StrCmp $NormalizeOk "1" 0 evaluate_ambiguous
    StrCpy $ExpectedUninstallerPath $R8
    StrCmp $NormalizedUninstallString "" evaluate_ambiguous
    StrCmp $ExpectedUninstallerPath "" evaluate_ambiguous
    StrCmp $NormalizedUninstallString $ExpectedUninstallerPath 0 evaluate_ambiguous

    StrCmp $RegExeExists "1" 0 evaluate_ambiguous
    StrCmp $RegUninstallerExists "1" 0 evaluate_ambiguous
    StrCmp $RegExeProduct "OpenXMaker" 0 evaluate_ambiguous
    StrCmp $RegUninstallerProduct "OpenXMaker" 0 evaluate_ambiguous

    StrCpy $ExistingInstallDir $NormalizedInstallDir
    StrCpy $ExistingInstallFound "1"
    Return

    evaluate_ambiguous:
        StrCpy $ExistingInstallFound "ambiguous"
        Return
    evaluate_none:
FunctionEnd

Function LoadExistingInstallEvidence
    SetRegView 64
    ReadRegStr $RegDisplayName HKCU "${UNINST_KEY}" "DisplayName"
    ReadRegStr $RegDisplayVersion HKCU "${UNINST_KEY}" "DisplayVersion"
    ReadRegStr $RegPublisher HKCU "${UNINST_KEY}" "Publisher"
    ReadRegStr $RegUninstallString HKCU "${UNINST_KEY}" "UninstallString"
    ReadRegStr $RegInstallLocation HKCU "${UNINST_KEY}" "InstallLocation"
    ReadRegStr $RegInstallDir HKCU "${OPENXMAKER_KEY}" "InstallDir"

    StrCpy $RegExeProduct ""
    StrCpy $RegUninstallerProduct ""
    StrCpy $RegExeExists "0"
    StrCpy $RegUninstallerExists "0"
    StrCpy $ExistingInstallProbeDir $RegInstallLocation
    StrCmp $ExistingInstallProbeDir "" 0 load_have_dir
        StrCpy $ExistingInstallProbeDir $RegInstallDir
    load_have_dir:
    StrCmp $ExistingInstallProbeDir "" load_evaluate
        IfFileExists "$ExistingInstallProbeDir\OpenXMaker.exe" 0 load_check_uninst
            StrCpy $RegExeExists "1"
        load_check_uninst:
        IfFileExists "$ExistingInstallProbeDir\uninstall.exe" 0 load_read_identity
            StrCpy $RegUninstallerExists "1"
        load_read_identity:
        StrCpy $R9 "$ExistingInstallProbeDir\OpenXMaker.exe"
        Call ReadExeProductName
        StrCpy $RegExeProduct $ProductReadName
        StrCpy $R9 "$ExistingInstallProbeDir\uninstall.exe"
        Call ReadExeProductName
        StrCpy $RegUninstallerProduct $ProductReadName
    load_evaluate:
        Call EvaluateExistingInstall
FunctionEnd

!endif
