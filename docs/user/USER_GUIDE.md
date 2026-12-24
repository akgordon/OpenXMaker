# OpenXMaker 1.0.0 user guide

OpenXMaker is an independent Windows application for local preparation, upload, monitoring, and explicit print start on a tested X-MAKER JOY AI+. It is not an official AOSEED product.

Read the disclaimer before use. In this source tree the file is [DISCLAIMER.md](../../DISCLAIMER.md). In an installed copy it is `docs\DISCLAIMER.md` beside the other user documents. In the portable package it is `DISCLAIMER.md` at the extracted package root. Compatibility is limited to the tested printer and firmware recorded in the release notes. OpenXMaker does not claim support for untested printer models or firmware.

Install OrcaSlicer 2.5.4 from https://github.com/SoftFever/OrcaSlicer/releases. Import `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer`, then explicitly select the custom printer, filament, and process presets. OpenXMaker does not bundle OrcaSlicer.

Installed copies keep user documentation, `LICENSE`, `DISCLAIMER.md`, and `THIRD_PARTY_NOTICES.md` in the `docs` folder beside the application. Portable copies keep user documentation in `docs`, and keep `LICENSE`, `DISCLAIMER.md`, `THIRD_PARTY_NOTICES.md`, and `PORTABLE.txt` at the package root. Settings are stored in `%AppData%\OpenXMaker\settings.json`.

## Offline model preparation

**Browse** selects a local `.gcode` or `.xcode` file. OpenXMaker inspects the file and shows available metadata. Unavailable values appear as a dash.

**Convert & Validate** converts supported OrcaSlicer G-code to Xcode and independently validates the result. An existing Xcode file is validated without reconversion. The `.xcode` extension is not treated as proof of validity.

**Save Xcode as...** writes the currently validated bytes and refuses to overwrite an existing file.

**Clear** removes the current model and invalidates related upload and print authorization.

Offline preparation does not require a printer connection. Connecting or disconnecting does not clear a locally prepared model.

## Independent validation

Validation checks format and machine-limit conformance. A passed result is not a guarantee of print quality or physical safety, and it does not upload a file or authorize a print.

Desktop printing currently accepts independently validated translated Xcode only. Native, experimental, unknown, ambiguous, and malformed stored files are rejected for desktop printing.

## Printer connection and monitoring

Enter the printer address and choose **Connect**. OpenXMaker does not connect automatically at startup.

After connection, the window polls printer status, temperatures, and progress. Connection and readiness are separate. Status 5 is shown as recovery required.

**Disconnect** clears live printer readings, stored-file inventory, storage warnings, and current printer verification. It keeps the saved address and any locally prepared model. A model prepared from printer storage is cleared on disconnect because it is bound to that printer session.

## Camera

The camera stays disabled until you enable it after a printer connection. When enabled, OpenXMaker shows periodic JPEG snapshots at 1, 2, or 5 FPS. Continuous MJPEG viewing is not implemented.

Disconnect clears the camera image. Reconnect does not enable the camera automatically.

## Upload readiness and storage warnings

**Check printer readiness and storage** reads current printer readiness and the stored-file inventory. It does not upload.

If the printer already stores the prepared filename, upload is refused.

If the printer reports ten stored files, OpenXMaker warns that an upload may automatically remove an older stored file. The removed file is not identified. Upload authorization then requires the storage-warning checkbox.

## Upload and print authorization

Upload and print each require a separate explicit authorization after a successful readiness check.

**Authorize upload** does not transmit the file. **Upload to printer** sends the authorized payload once. OpenXMaker does not retry a partial upload automatically.

**Authorize print** does not start the printer. **Start print** sends one start request for a stored file that matches the prepared model.

Unchecking the storage-warning acknowledgment or the physical-readiness confirmation immediately revokes an unused authorization. Rechecking the box does not restore the previous authorization. A new explicit authorization is required.

Withdrawal after an upload or start request has begun does not cancel that operation.

## Stored-file downloads

**Download** saves one stored file through a Save dialog. The local filename may differ from the stored name. Download refuses to overwrite an existing destination.

Download remains available while a print is active. Download does not independently validate the file for printing.

## Direct stored-file reprinting

**Print** on a stored-file row retrieves that exact stored filename, independently validates it, and prepares the existing print workflow. It does not upload the file or start a print.

Print is unavailable during active printing, stale or unknown readiness, and unresolved start outcomes.

## Activity and diagnostic information

The activity log records connection, preparation, upload, download, and print events. Validation details and upload or print details are available in expandable sections.

Pause, resume, stop, and stored-file deletion are not implemented.
