# Local HTTP API

Baseline: JOY AI+ firmware reported as 2.0.1_6.2.6, December 2026. Use configurable HOST; ports 8000 (API), 8001 (files/WS), 10000 (camera). No authentication was required in the observed LAN tests; do not assume all firmware behaves identically.

Camera snapshot, operator-confirmed in Edge on 21 December 2026: `GET http://HOST:10000/?action=snapshot` returned a JPEG. The same session also opened `GET http://HOST:10000/getRealtimeVideo` as an MJPEG stream. OpenXMaker Phase 8.7A uses the snapshot endpoint only. No `Authorization` header was required in that check.

## Directly observed in conversation

```powershell
curl.exe -i --max-time 5 "http://HOST:8000/api/getState"
```

HTTP 200, application/json, body `{"func": "getState","result": 1}`. Result 1 observed while ready; do not generalize enum values. A ping alone does not establish service health.

## Verified by OpenXMaker status on 8 December 2026

Firmware 2.0.1_6.2.6, printer ready. Both the human-readable and `--json` modes exited 0 with an empty `errors` object. This confirms the response shapes the status client decoded. It does not define field meanings.

| Endpoint | Verified structure |
|---|---|
| GET /api/getState | HTTP 200 JSON object. `result` was the number `1`. |
| GET /api/getPrintInfo | HTTP 200 JSON object. `result` was a nested JSON object, which the client decoded without a shape error. |
| GET /api/getPrintTemp | Verified by `diag snapshot` on 17 December 2026. HTTP 200 JSON. First sample: `ExtCurrent` 22.100000381469727. Second sample the same evening: `ExtCurrent` 22.299999237060547. Both had `ExtTarget` 0, `BedCurrent` 0, `BedTarget` 0, `RetCode` 0, `RetMessage` `Command done.`, `Message` `Printer is ready.`, `MessageCode` 0. Units are not defined. |
| GET /api/getPrintProgress | Verified idle on 17 December 2026 at `2026-12-18T00:34:45.2918517Z`. HTTP 200 JSON. Observed `Status` 1, `Progress` 0, `TimeUsed` 0, `TimeLeft` 78272, `Z` 0, `Message` `Printer is ready.`, `MessageCode` 0, plus temperature, filament, and last-job fields. `TimeLeft` was 78272 while the printer reported ready. Units and whether the value is stale are unresolved. |

`getState` on this run took about 425–524 ms. `getPrintInfo` took about 10–14 ms. The host is a command-line argument; this document does not set a default address.

Port 8001 root returned Mongoose v7.11 HTML directory listing of Xcode files after an upload. `/mnt/extsd/` returned 404 at the same time. Direct download from `/02_upright_print_2_01_215239.xcode` succeeded. Earlier research reported a filesystem-root listing instead. Probe root, then the previously observed G-code directory if needed; do not assume the root remains constant. Restrict retrieval to validated filenames and known paths; URL-escape the filename. Do not crawl arbitrary filesystem paths.

## Previously exercised read endpoints (research notes; retest)

| Endpoint | Reported result / caveat |
|---|---|
| GET /api/getPrintInfo | Model, System, Version, SizeX/Y/Z, Status, Print_Status, RecoveryPrint, LastName, MessageCode; many additional fields |
| /api/getFileList | Verified 8 December 2026: parameterless GET, HTTP 200 JSON. See below. |
| /api/getPrintedList | Verified 8 December 2026: parameterless GET, HTTP 200 JSON. See below. |
| GET /api/getPrinterSettings | Retested 18 December 2026. Parameterless GET, HTTP 200, `Content-Type: application/json`, body 326 bytes. `func` was `getPrinterSettings`. `result` was an object: `Led1` true, `Led2` true, `Fan` false, `PowerLossRecovery` true, `ScreenLock` true, `FilamentDetect` true, `FilamentMotionDetect` true, `NotificationTone` true, `MotorOn` false, `MessageCode` 0, `Message` `Printer is ready.`. These values are one ready-state sample. They do not define what each flag controls. |

Do not infer completion from progress alone. RecoveryPrint is suspected to indicate a recoverable job, distinct from the PowerLossRecovery setting. Do not infer sensor enablement from live sensor-state flags. Camera traffic can dominate captures; exclude port 10000 when researching control traffic.

## Discovered names, not validated commands

Privately retained vendor-binary string extraction contains `/api/connectPrint`, `/api/deleteFile`, `/api/getUnPrintList`, `/api/hasUnprintedFiles`, `/api/getPrintingInfo`, `/api/pausePrint`, `/api/resumePrint`, `/api/startPrint`, `/api/stopPrint`, `/api/recoveryPrint`, `/api/unrecoveryPrint`, `/api/resetPrintComplete`, `/api/setPrintName`, `/api/setPrintBedTemp`, `/api/setPrintExtTemp`, `/api/printerIdentify`, `/api/uploadLog`. Presence in a binary does not establish method, parameters or safe semantics. Do not probe mutating endpoints blindly.

## File inventory verified 8 December 2026

Firmware 2.0.1_6.2.6. `GET /api/getFileList` returned 10 records and 74,679 bytes. `GET /api/getPrintedList` returned 9 records and 67,679 bytes. Neither call used a query string.

Both bodies are JSON objects:

- `func`
- `result.MessageCode`
- `result.Message`
- `result.Files`

Each file record contained `Name`, `Size`, `Width`, `Depth`, `Height`, `Weight`, `Time`, `Status`, `Image`, `Video`, and `VideoSize`. `Image` is base64 PNG data with a leading semicolon. All 10 `getFileList` names and sizes matched the physical `/mnt/extsd/xmaker/gcode/` listing. The one inventory file absent from `getPrintedList` had `Status` 0. The meanings of `Status` 0, 1, and 2 are not verified. Do not assign units to `Width`, `Depth`, `Height`, `Weight`, or `Time`.

The same day, `GET http://HOST:8001/` returned HTTP 200 HTML listing Linux directories, and `GET http://HOST:8001/mnt/extsd/xmaker/gcode/` returned HTTP 200 HTML listing the 10 `.xcode` files. HTTP 200 alone does not identify the print-file directory. An earlier observation had the `.xcode` files at the server root and a 404 for `/mnt/extsd/`. Mongoose v7.11 tables put the byte size in the third cell `name` attribute. Directory rows use `name=-1` and `[DIR]`.

A later live check on the same firmware downloaded `02_upright_print_2_01_215239.xcode` from the g-code directory: 5105159 bytes, SHA256 `4795e4937c9280d81a7012dc50fcef0c70af9aef87cfb122d9aeab44ff6e16a2`. One inventory file, `04_small_spacer_23mm_print_2_01_213102.xcode`, was absent from printed history while present on disk. That is a history-membership difference, not a storage mismatch. `Status` is still not interpreted.

Phase 8.9 desktop stored-file Print uses the existing `GET /api/getFileList` inventory and the existing stored-file download path. It does not add a printer endpoint. Preparation retrieves the selected stored filename, independently validates the Xcode, and does not upload or start a print.

Phase 6.2A Experiment A observed that inventory remained at 10 files after a new store, and that a previously listed file disappeared without a captured `/api/deleteFile` request. Phase 6.2B Experiment B again started and ended with 10 stored files, and `cube_0_01_110610.xcode` disappeared from directory listings, inventory, and printed history. Offline firmware review supports automatic deletion of the oldest file when the stored count is at least 10. The printer database was not read. Phase 8 should warn users before uploading when storage appears full, and explain that older stored models may be automatically removed.

## Error handling

Separate network failure, timeout, HTTP status, JSON parse error and printer-level error. A 404 from the file server can mean the wrong document root, not a crash. Bound response sizes (file lists may contain thumbnails). Do not log large images or file contents by default. Preserve unknown status values and fields.
