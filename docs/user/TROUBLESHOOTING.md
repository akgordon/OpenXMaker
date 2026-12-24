# OpenXMaker 1.0.0 troubleshooting

## Printer connection problems

Confirm the printer is powered, on the same local network, and that the address contains only a hostname or IP address. OpenXMaker does not accept `http://` prefixes or ports in the address field.

If connection fails, check the address and whether another computer can reach the printer. OpenXMaker does not change printer network settings and does not assume the printer has a touchscreen.

## Finding the printer IP address

Use the router client list, a trusted local-network inventory, or the printer network information if a display is available. OpenXMaker does not discover printers automatically.

## Windows firewall

OpenXMaker talks to the printer on the local network. If Windows Firewall or another security product blocks the application, allow OpenXMaker on private networks only. Do not expose printer ports to the internet.

## WebView2 runtime

The desktop window requires Microsoft Edge WebView2 Runtime. The installer can install it if it is missing. The portable package does not install WebView2. If the window does not open, install the Evergreen WebView2 Runtime from Microsoft and start OpenXMaker again.

## Status 5 manual recovery

A verified store-only upload can leave the printer in Status 5. OpenXMaker does not clear Status 5 automatically.

1. Confirm the upload was verified.
2. Confirm that no physical print is active and that recovery is appropriate.
3. Power-cycle the printer only in that case.
4. Reconnect to the same address.
5. Choose **Check recovery**.
6. Do not upload the same verified file again.
7. Do not power-cycle the printer during an active print.

## Duplicate stored filenames

If the prepared filename is already stored, upload is refused. Use a different prepared name, or print the existing stored file after independent preparation and verification.

## Ten-file storage warning

When the printer reports ten stored files, an upload may automatically remove an older stored file. OpenXMaker cannot identify which file would be removed. Acknowledge the warning only if you accept that risk.

## Validation failures

Read the validation details. Common causes are unsupported G-code, machine-limit violations, or an Xcode file that is not independently valid. Do not upload or print a file that failed validation.

## Uncertain upload or print-start outcomes

If OpenXMaker reports an uncertain upload or start, do not retry automatically. Inspect the printer, stored files, and physical state. An uncertain start stays unresolved until you confirm inspection after a fresh ready status.

## Camera availability

The camera is unavailable until a printer is connected and you enable the camera. If no image appears, confirm the printer camera is reachable on the local network and that the camera is enabled in OpenXMaker. Continuous video is not implemented.

## Windows SmartScreen warnings

This candidate release is unsigned. Windows may show a SmartScreen warning for the installer or `OpenXMaker.exe`. Code signing is not available for this candidate. Do not disable Windows security protections to bypass the warning. Verify the published SHA-256 hashes before running a downloaded file.
