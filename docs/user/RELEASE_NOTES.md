# OpenXMaker 1.0.0 release notes

OpenXMaker 1.0.0 is the first packaged Windows release candidate of an independent local client for the AOSEED X-MAKER JOY AI+. It is not an official AOSEED product.

## Supported features

- Read-only printer connection and monitoring
- Offline G-code conversion and independent Xcode validation
- Store-only upload with independent stored-file verification
- Guided manual Status 5 recovery
- Explicit print authorization and one start request
- Stored-file listing, download, and direct reprint preparation
- Periodic JPEG camera snapshots
- Windows installer and portable ZIP distributions

## Tested hardware and software

| Item | Tested value |
|---|---|
| Printer | AOSEED X-MAKER JOY AI+ |
| Firmware | 2.0.1_6.2.6 |
| Slicer | OrcaSlicer 2.5.4 |
| Profile | `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer` |
| Operating system | Windows 11 x64 development machine |

Compatibility is limited to tested hardware and firmware. Other printers, firmware versions, and slicer versions are not claimed.

## Validated slicer configuration

The accepted profile bundle is `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer`, 4410 bytes, SHA-256 `A1C3C613DACB084C42A70FF935738CC469659E69ED81372D20966E3EB39066D7`. Users must explicitly select the custom printer, filament, and process presets after import. Download OrcaSlicer 2.5.4 from https://github.com/SoftFever/OrcaSlicer/releases. OrcaSlicer is not bundled.

## Known limitations

- Manual Status 5 recovery may be required after a store-only upload.
- Desktop printing is limited to independently validated translated Xcode.
- Pause, resume, stop, and stored-file deletion remain deferred.
- Closing OpenXMaker does not stop a physical print.
- Independent validation is not a guarantee of physical print safety.
- Users must physically confirm printer readiness before authorizing a print.
- Stored-file verification is not atomically bound to the start request.
- Another client can change printer state or stored content between the final check and the start request.
- This candidate release is unsigned.
- Clean Windows VM installation acceptance is pending.
