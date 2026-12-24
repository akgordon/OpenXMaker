# OpenXMaker 1.0.0 release build

This document is for building the Windows packages. It is not the end-user guide. The accepted v1.0.0 packages are already built. A later rebuild is a new candidate and needs its own verification.

## Prerequisites

- Windows 10 or Windows 11 x64
- Go 1.27
- Node.js and npm
- Wails CLI v2.17.4
- NSIS 3, with `makensis.exe` available
- Microsoft Edge WebView2 Runtime on the build machine
- 7-Zip, required to extract and verify the installer and portable ZIP

The release script looks for `makensis` on `PATH`, then in `C:\Program Files (x86)\NSIS`.

## Build

From the repository root:

```text
powershell -File scripts\build-release.ps1
```

The default output directory is `dist\v1.0.0` inside the repository.

To write packages to another directory:

```text
powershell -File scripts\build-release.ps1 -OutputDir .\dist\v1.0.0-rebuild
```

If owned artifacts already exist in the output directory, the script refuses to overwrite them unless `-Force` is supplied.

The Windows icon sources are `cmd/openxmaker-desktop/build/appicon.png` and `cmd/openxmaker-desktop/build/windows/icon.ico`. They are generated from the original OpenXMaker mark by `scripts/generate-icons.ps1`. Keep `icon.ico` in place so the Wails build does not recreate a stock icon.

The script:

1. Verifies the validated OrcaSlicer profile size and SHA-256.
2. Builds the desktop application for Windows amd64.
3. Checks the Wails build exit code and the resulting binary architecture and version.
4. Validates the Microsoft WebView2 bootstrapper Authenticode signature before packaging.
5. Builds the user-level NSIS installer.
6. Creates the portable ZIP from the same application binary.
7. Verifies package contents and hashes.
8. Publishes artifacts only after those checks succeed.
9. Writes `SHA256SUMS.txt`.

The script does not delete unrelated files from an existing release directory.

## Artifacts

- `OpenXMaker.exe`
- `OpenXMaker-1.0.0-windows-x64-setup.exe`
- `OpenXMaker-1.0.0-windows-x64-portable.zip`
- `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer`
- `SHA256SUMS.txt`

## Signing

No production code-signing certificate is configured. The accepted installer and application are unsigned. Do not bypass SmartScreen or other Windows security protections.

## Publication

This script does not create a GitHub repository, push source, or publish a release.
