; Isolated NSIS harness for WebView2VersionValid. Does not install OpenXMaker.
Unicode true
RequestExecutionLevel user
OutFile "$%TEMP%\openxmaker-webview2-harness.exe"
SilentInstall silent
!define WEBVIEW2_CLIENT "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
!include "..\cmd\openxmaker-desktop\build\windows\installer\webview2.nsh"

Section
    FileOpen $9 "$%TEMP%\openxmaker-webview2-harness.txt" w

    StrCpy $0 "120.0.2210.91"
    Call WebView2VersionValid
    FileWrite $9 "120.0.2210.91=$1$\r$\n"

    StrCpy $0 "1.invalid"
    Call WebView2VersionValid
    FileWrite $9 "1.invalid=$1$\r$\n"

    StrCpy $0 "0.0.0.0"
    Call WebView2VersionValid
    FileWrite $9 "0.0.0.0=$1$\r$\n"

    StrCpy $0 "00.0.0.0"
    Call WebView2VersionValid
    FileWrite $9 "00.0.0.0=$1$\r$\n"

    StrCpy $0 "1.2.3"
    Call WebView2VersionValid
    FileWrite $9 "1.2.3=$1$\r$\n"

    StrCpy $0 "1.2.3.4.5"
    Call WebView2VersionValid
    FileWrite $9 "1.2.3.4.5=$1$\r$\n"

    StrCpy $0 ""
    Call WebView2VersionValid
    FileWrite $9 "=$1$\r$\n"

    StrCpy $0 "1.2.3.4a"
    Call WebView2VersionValid
    FileWrite $9 "1.2.3.4a=$1$\r$\n"

    FileClose $9
SectionEnd
