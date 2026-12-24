; WebView2 Evergreen detection helpers.
; A valid pv value has exactly four nonempty decimal components and is not all zeros.

!ifndef OPENXMAKER_WEBVIEW2_NSH
!define OPENXMAKER_WEBVIEW2_NSH

Function WebView2VersionValid
    ; Input $0 = pv value. Output $1 = 1 if the version is valid and nonzero.
    Push $R0
    Push $R1
    Push $R2
    Push $R3
    Push $R4
    Push $R5
    StrCpy $1 "0"
    StrCpy $R0 $0
    StrCmp $R0 "" wv2_valid_done

    StrCpy $R1 0
    StrCpy $R2 0
    StrCpy $R3 0
    StrCpy $R4 0

    wv2_valid_loop:
        StrCpy $R5 $R0 1 $R4
        StrCmp $R5 "" wv2_valid_scan_done
        StrCmp $R5 "." 0 wv2_valid_digit
            StrCmp $R2 0 wv2_valid_done
            IntOp $R1 $R1 + 1
            IntCmp $R1 3 wv2_valid_dot_ok wv2_valid_dot_ok wv2_valid_done
            wv2_valid_dot_ok:
            StrCpy $R2 0
            Goto wv2_valid_next
        wv2_valid_digit:
            StrCmp $R5 "0" wv2_valid_digit_ok
            StrCmp $R5 "1" wv2_valid_digit_ok
            StrCmp $R5 "2" wv2_valid_digit_ok
            StrCmp $R5 "3" wv2_valid_digit_ok
            StrCmp $R5 "4" wv2_valid_digit_ok
            StrCmp $R5 "5" wv2_valid_digit_ok
            StrCmp $R5 "6" wv2_valid_digit_ok
            StrCmp $R5 "7" wv2_valid_digit_ok
            StrCmp $R5 "8" wv2_valid_digit_ok
            StrCmp $R5 "9" wv2_valid_digit_ok
            Goto wv2_valid_done
            wv2_valid_digit_ok:
            StrCmp $R5 "0" wv2_valid_digit_len
            StrCpy $R3 1
            wv2_valid_digit_len:
            IntOp $R2 $R2 + 1
        wv2_valid_next:
        IntOp $R4 $R4 + 1
        Goto wv2_valid_loop

    wv2_valid_scan_done:
        StrCmp $R2 0 wv2_valid_done
        IntOp $R1 $R1 + 1
        StrCmp $R1 4 0 wv2_valid_done
        StrCmp $R3 1 0 wv2_valid_done
        StrCpy $1 "1"

    wv2_valid_done:
    Pop $R5
    Pop $R4
    Pop $R3
    Pop $R2
    Pop $R1
    Pop $R0
FunctionEnd

Function WebView2Present
    Push $R0
    SetRegView 64
    ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\${WEBVIEW2_CLIENT}" "pv"
    Call WebView2VersionValid
    StrCmp $1 "1" wv2_present_yes
    ReadRegStr $0 HKLM "SOFTWARE\Microsoft\EdgeUpdate\Clients\${WEBVIEW2_CLIENT}" "pv"
    Call WebView2VersionValid
    StrCmp $1 "1" wv2_present_yes
    ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\${WEBVIEW2_CLIENT}" "pv"
    Call WebView2VersionValid
    StrCmp $1 "1" wv2_present_yes
    Pop $R0
    Push "0"
    Return
    wv2_present_yes:
    Pop $R0
    Push "1"
FunctionEnd

!endif
