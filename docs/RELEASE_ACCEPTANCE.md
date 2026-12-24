# OpenXMaker 1.0.0 release acceptance

OpenXMaker 1.0.0 is the accepted Windows release of this independent local client. This record describes the accepted scope. It is not a guarantee of physical printing safety, and it is not a signed-binary assurance.

The accepted installer and portable ZIP are frozen. Their packaged release notes still say that clean Windows VM installation acceptance was pending. That acceptance has since passed. This document and the repository Releases page supersede that earlier packaged sentence.

## Accepted environment

| Item | Accepted value |
|---|---|
| Application | OpenXMaker 1.0.0 |
| Printer | AOSEED X-MAKER JOY AI+ |
| Firmware | 2.0.1_6.2.6 |
| Slicer | OrcaSlicer 2.5.4, installed separately |
| Profile | `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer` |
| Clean installation environment | Windows 11 x64 |

Windows 10 and ARM64 are not claimed as fully validated. Other X-MAKER models, firmware versions, and slicer versions are not claimed.

## What was accepted

The Windows 11 x64 clean-machine tests accepted:

- current-user installation, the OpenXMaker logo, and a disconnected first launch
- same-version reinstall into the existing folder, with saved-address persistence and no automatic connection
- refusal to overwrite a Desktop shortcut that had been retargeted to another program when the Desktop shortcut option was selected
- installation with that retargeted Desktop shortcut preserved when the option was unselected
- refusal to overwrite a Start menu launch shortcut that had been retargeted to another program
- uninstall that removed the application and uninstaller while preserving unrelated files, settings, and the modified shortcuts
- refusal to install from a leftover `InstallDir` or `InstallLocation` value alone
- portable ZIP extraction, disconnected launch, logo appearance, and clean close

Read-only monitoring and camera use were accepted in earlier Windows 11 testing of the same application behavior. No new physical print or upload was required for the final installer acceptance, because the application code was unchanged.

## Limits that remain

- The accepted installer and application are unsigned. Windows SmartScreen may warn. Do not disable Windows security protections to bypass that warning.
- Missing or malformed WebView2 runtime cases, bootstrapper launch or failure, and restart-required cases were not live-accepted. The installer still fails closed if WebView2 cannot be confirmed.
- Status 5 remains unresolved firmware behavior. OpenXMaker keeps guided manual recovery, the ten-file warning, and separate upload and start actions.
- Closing OpenXMaker does not stop a physical print.
- Pause, resume, stop, and stored-file deletion remain unimplemented.
- Independent validation is not a guarantee of physical print safety.

## Slicer and profile

Install OrcaSlicer 2.5.4 from the official releases: https://github.com/OrcaSlicer/OrcaSlicer/releases

Import `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer`, then explicitly select the custom printer, filament, and process presets. The exported bundle contains user overrides and inherits parent presets from the OrcaSlicer installation. OpenXMaker does not bundle OrcaSlicer and does not install it automatically.

The project owner approved distribution of the original logo and the exported custom profile overrides, subject to applicable third-party license requirements. See [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md) and [artwork/PROVENANCE.md](../artwork/PROVENANCE.md).

## License and disclaimer

OpenXMaker is licensed under the MIT License. See [LICENSE](../LICENSE). The software is provided as is. Read [DISCLAIMER.md](../DISCLAIMER.md) before use.
