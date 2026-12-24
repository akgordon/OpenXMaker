# OpenXMaker 1.0.0 quick start

OpenXMaker is an independent local client for the AOSEED X-MAKER JOY AI+. It is not an official AOSEED product.

Compatibility is limited to the tested printer and firmware recorded in the release notes. Users must physically confirm that the printer is ready before authorizing a print.

## What you need

- Windows 10 or Windows 11 x64
- Microsoft Edge WebView2 Runtime
- An X-MAKER JOY AI+ on the same local network
- OrcaSlicer 2.5.4, installed separately

OpenXMaker does not install Go, Node.js, Cursor, or other development tools.

## Install OpenXMaker

### Installer

1. Run `OpenXMaker-1.0.0-windows-x64-setup.exe`.
2. Choose the install folder. The default is a per-user folder under `%LOCALAPPDATA%\Programs\OpenXMaker`.
3. Leave **Desktop shortcut** selected only if you want that shortcut.
4. Finish installation and start OpenXMaker from the Start menu.

The installer does not start OpenXMaker automatically and does not connect to a printer.

If WebView2 is missing, the installer attempts to install the Microsoft WebView2 Runtime. If that fails, install WebView2 from Microsoft and then start OpenXMaker.

This candidate release is unsigned. Windows SmartScreen may warn before the installer or application starts. Verify the published SHA-256 hashes. Do not disable Windows security protections to bypass the warning.

Installed copies keep `QUICK_START.md`, `USER_GUIDE.md`, `TROUBLESHOOTING.md`, `RELEASE_NOTES.md`, `LICENSE`, `DISCLAIMER.md`, and `THIRD_PARTY_NOTICES.md` in the `docs` folder of the install directory. Portable copies keep the user guides in `docs`, and keep `LICENSE`, `DISCLAIMER.md`, `THIRD_PARTY_NOTICES.md`, and `PORTABLE.txt` at the extracted package root.

### Portable package

1. Extract `OpenXMaker-1.0.0-windows-x64-portable.zip` to a folder you control.
2. Read `PORTABLE.txt`.
3. Start `OpenXMaker.exe`.

The portable package does not require an installer. It still requires WebView2. Settings are stored in `%AppData%\OpenXMaker\settings.json`, not in the extracted folder.

## Install OrcaSlicer and import the profile

1. Download and install OrcaSlicer 2.5.4 from the official releases: https://github.com/SoftFever/OrcaSlicer/releases
2. OpenXMaker does not bundle or automatically install OrcaSlicer.
3. In OrcaSlicer, choose the profile import command and import `profiles\X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer` from the OpenXMaker install folder or portable package. The same file may also be supplied as a separate release asset.
4. Explicitly select the custom printer, filament, and process presets:
   - `X-MAKER JOY AI+ 0.4 nozzle`
   - `X-MAKER JOY AI+ PLA`
   - `0.20mm Standard @X-MAKER JOY AI+`

Do not change the validated slicer settings unless you intend to leave the accepted baseline.

## Find the printer IP address

Find the printer address from your router client list, a trusted local-network inventory, or the printer network information if a display is available. OpenXMaker does not scan the network and does not assume the printer has a touchscreen. Enter only the address, such as `192.168.1.10`. Do not include `http://` or a port.

## Connect OpenXMaker

1. Start OpenXMaker. It starts disconnected and does not connect by itself.
2. Enter the printer address.
3. Choose **Connect**.

The window then shows printer identity, readiness, temperatures, and progress.

## Slice, export, prepare, upload, and print

1. In OrcaSlicer, open an STL, slice it with the imported presets, and export G-code.
2. In OpenXMaker, choose **Browse** and select the G-code or an existing Xcode file.
3. Choose **Convert & Validate**. Independent validation checks format and machine limits. It is not a guarantee of physical print safety.
4. Connect to the printer if you have not already done so.
5. Choose **Check printer readiness and storage**.
6. If the ten-file storage warning appears, read it and acknowledge it only if you accept that an older stored file may be removed.
7. Choose **Authorize upload**, then **Upload to printer**. Uploading does not start printing.
8. If the printer remains in Status 5 after a verified upload, and no physical print is active, power-cycle the printer only when recovery is appropriate. Then reconnect and choose **Check recovery**. Do not upload the same verified file again. Do not power-cycle the printer during an active print.
9. Confirm the build plate is clear and the printer is physically ready.
10. Choose **Check print readiness**, check the physical-readiness box, choose **Authorize print**, then choose **Start print**.
11. Monitor the print in OpenXMaker. Closing OpenXMaker does not stop a physical print.

## Reprint a stored model

1. Connect and refresh stored files.
2. Choose **Print** on a stored translated Xcode file.
3. Wait for independent validation to finish.
4. Use the same readiness, confirmation, authorization, and Start print steps.

**Download** saves a stored file to your computer and does not start a print.
