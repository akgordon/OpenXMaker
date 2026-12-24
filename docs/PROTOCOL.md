# WebSocket and upload protocol

## Confirmed interaction

Connect to `ws://HOST:8001/ws_api`. Send a WebSocket text message containing the literal `getState` (not JSON). Previously observed reply: `{"func":"getState","result":1,"model":"X-MAKER JOY AI+"}`. No unsolicited greeting was observed. A JSON-form getState request did not produce a response in the earlier test.

Verified again with `openxmaker ws status` on 8 December 2026, firmware 2.0.1_6.2.6. Two exchanges each returned that JSON object (60 bytes) and then a normal close (`close=ok`). Human-readable and `--json` output both exited 0 with an empty `errors` object. `result` 1 is observed data, not a generic success code. This check does not validate upload framing.

## File server directory

Verified 8 December 2026, same firmware. `GET /` on port 8001 was HTTP 200 HTML and listed filesystem directories, not print files. `GET /mnt/extsd/xmaker/gcode/` was HTTP 200 HTML and listed `.xcode` files. The day before, the root listing contained the `.xcode` files and `/mnt/extsd/` was 404. Both URLs must be checked. A 200 response is not enough to choose a directory. Downloads in that listing are direct links whose third table column is the byte size. A live download of `02_upright_print_2_01_215239.xcode` from the g-code directory was 5105159 bytes and matched SHA256 `4795e4937c9280d81a7012dc50fcef0c70af9aef87cfb122d9aeab44ff6e16a2`. Upload framing below is still unverified.

## Upload sequence — working hypothesis from earlier capture analysis

Source: privately retained upload capture evidence. The following framing was reported in earlier research, but the packet reassembly has not been independently rerun for this documentation package. Verify before live use. Vendor binary string extraction independently supports the acknowledgement formats, not all request fields.

```text
C -> S: fileUpload,-1,1
S -> C: {"func":"fileUpload","seq":-1,"result":0}
C -> S: fileUpload,-2,02_upright_print_2_01_215239.xcode,5105217,1,1,
S -> C: {"func":"fileUpload","seq":-2,"totalSeq":5,"maxLen":1048576,"result":0}
C -> S: fileUpload,1,<length>,<raw file bytes>
S -> C: {"func":"fileUpload","seq":1,"totalSeq":5,"result":0}
... repeat sequentially through totalSeq ...
```

Prior capture notes describe text messages, a maximum chunk of 1 MiB, and connection close after the final acknowledgement. The numeric flags in the initialization and declaration messages are still unresolved. WebSocket frames, messages and TCP segments are distinct: reassemble before parsing. Do not assume a single TCP packet or WS frame equals a complete application message. Parse only the fixed header, not commas in file data. Validate UTF-8 if text framing is required; do not silently convert arbitrary binary data.

## Live upload of the actual size, 8 December 2026

Observation, firmware 2.0.1_6.2.6. An experimental uploader outside this repository sent `hub_first.xcode` as `OpenXMaker_Test_01.xcode`. The source was 4529828 bytes, SHA256 `8a73d4d76430aee201f7bfd2b919bfcb9256ef20260e4d98218f2e95ba16abb0`. No 58 bytes were added.

```text
C -> S: fileUpload,-1,1
C -> S: fileUpload,-2,OpenXMaker_Test_01.xcode,4529828,1,1,
```

The printer returned `totalSeq` 5 and `maxLen` 1048576. Data lengths were 1048576, 1048576, 1048576, 1048576, and 335524. All five chunks were acknowledged. The experiment exited 0.

The printer then entered an active operation even though no `startPrint` command was sent. `getState`, `Status`, and `Print_Status` changed from 1 to 2, and the nozzle target changed to 225°C. The operator power-cycled the printer to stop that operation. After reboot, those state values were 1, `RecoveryPrint` was false, and the nozzle target was 0°C. The uploaded file was still present at 4529828 bytes in the physical listing, inventory, and printed history. Inventory and printed history both reported status 1, with metadata and a thumbnail. A Phase 2B download matched the source SHA256.

The count-1 initialization is not an upload-only sequence. Do not use it as the production upload.

## Live upload with count 0, 17 December 2026

Observation, same firmware and source file. The initialization was `fileUpload,-1,0`. The declaration still ended in `,1,1,` and named `OpenXMaker_Test_02.xcode` at 4529828 bytes. Negotiation and chunk acknowledgements matched the count-1 transfer. The operator saw no motion. No `startPrint` command was sent.

After the final acknowledgement, `getState`, `Status`, and `Print_Status` were 5 and `Message` was `File is uploading.` The file was stored and listed in inventory with status 0. It was not in printed history. A power cycle returned the state values to 1 and `Printer is ready.` The file remained.

This agrees with the offline result that the third initialization field is compared, by equality, with the completed-file counter. Count 1 reaches `success_func` and `homeAndPrint`. Count 0 skips that call. The declaration's trailing fields were unchanged between the two runs, so they did not select the print. Count 0 still leaves status 5 until reboot. It is not an accepted production upload.

On 18 December 2026, `openxmaker upload plan --file` on the local `OpenXMaker_Test_02.xcode` printed size 4529828, SHA256 `8a73d4d76430aee201f7bfd2b919bfcb9256ef20260e4d98218f2e95ba16abb0`, init `fileUpload,-1,0`, declaration `fileUpload,-2,OpenXMaker_Test_02.xcode,4529828,1,1,`, and chunk lengths 1048576, 1048576, 1048576, 1048576, and 335524. Those match the count-0 transfer above. The command did not contact the printer.

The same command on the other two distinct local files also used `fileUpload,-1,0` and did not contact the printer. `hub_second.xcode` was 4529755 bytes, SHA256 `8d5716c1a16eb0f7fc75aad2b6bd9b33d7f8440c4e87f63764e6c84917ae2230`, with a last chunk of 335451. `captured_upright.xcode` was 5105159 bytes, SHA256 `4795e4937c9280d81a7012dc50fcef0c70af9aef87cfb122d9aeab44ff6e16a2`, with a last chunk of 910855. That last chunk is 58 bytes shorter than the 910913 figure in the earlier capture notes, and the declared size is the actual file size rather than 5105217. The plan does not add or remove those 58 bytes.

## 58-byte discrepancy

| Item | Bytes |
|---|---:|
| Reported declared size | 5105217 |
| Reported first chunk | 1048518 |
| Reported chunks 2–4, each | 1048576 |
| Reported last chunk | 910913 |
| Actual retrieved file | 5105159 |

The actual retrieved file size and SHA256 were independently checked for this package. Earlier research reported an exact match to the capture; that comparison is not independently established here. The reported chunk lengths sum to the stored size. The reason for the 58-byte discrepancy is unknown. Do not add padding, strip 58 bytes, or assume a sender bug. Check exact declaration, frame lengths, headers and raw payload against the downloaded file. Determine whether maxLen applies to payload or whole message.

## Known response strings

From privately retained vendor-binary string extraction: result -1 with messages `file open error`, `File write error`, `seq error`, `Space not enough`, `Write file info error`; negative acknowledgements also include seq -1 and -100. Success acknowledgement forms include seq -1, seq -2 with totalSeq/maxLen, and data seq with totalSeq. Unknown result or sequence must fail closed.

## Proposed independent uploader

1. Check printer readiness and operator approval. Validate unique basename (no commas, slashes, traversal or control characters), file size and hash. Never overwrite existing files by default.
2. Open WS with deadlines; send initialization, wait for matching success; declare file with verified framing; validate negotiated limits.
3. Send one chunk at a time, awaiting exact acknowledgement. Abort on timeout, disconnect, unexpected sequence or error. No automatic restart/resume until semantics are known.
4. Close connection normally after confirmed completion. Retrieve stored file via HTTP and stream SHA256/size comparison. Report mismatch as failure even if upload acknowledgement succeeded.
5. Never start printing as part of upload. Confirm library registration separately.

The first-test fixture is retained privately: 4529828 bytes, SHA256 `8a73d4d76430aee201f7bfd2b919bfcb9256ef20260e4d98218f2e95ba16abb0`. The count-1 transfer was performed by the experimental uploader outside this repository. This repository's `upload send` stores a file with `fileUpload,-1,0` only when `--approve` is present. On 18 December 2026 that stored `OpenXMaker_Test_03.xcode` and left status 5 until a power cycle.

## HTTP print routes, offline, 17 December 2026

This is disassembly of the firmware image, not a live request. `/api/startPrint`, `/api/stopPrint`, `/api/pausePrint`, and `/api/resumePrint` match paths in the port 8000 HTTP handler. Their codes are `0x0a`, `0x0b`, `0x0c`, and `0x0d`. The match does not test the HTTP method. Only `startPrint` passes a query name, `Name`.

After queuing and polling, stop can reach `CANCEL_PRINT`, pause can reach `PAUSE`, and resume can reach `RESUME`, each with a status check. Start can build `/mnt/extsd/xmaker/gcode/` plus the name and a `gcode/script` frame whose script is `SDCARD_PRINT_FILE`. Those frames are sent on a Unix socket connected to `/tmp/klippy_uds`. The reply reader that was followed clears its wait state for code `0x19` only. It does not do that for `0x0a` or `0x17`.

On 18 December 2026, with the operator watching, `GET /api/startPrint?Name=OpenXMaker_Test_03.xcode` returned HTTP 200, `RetCode` 0, and `RetMessage` `Start print done.` The printer left idle, heated the nozzle to a target of 225, printed, and later reported `Print_Status` 7 with the file in printed history. Stop, pause, and resume were not sent. The longer trace is retained privately. No captured HTTP `startPrint` rejection body exists. Firmware disassembly mentions `Parameter is empty.`, but that string has not been observed as a live start acknowledgement. Unrecognized nonzero start responses are therefore treated as uncertain. Phase 5B.3C.3 exercises the same HTTP status, inventory, download, WebSocket upload, and `startPrint` adapters against local mock servers only. Phase 5B.3C.4 production CLI activation was accepted on 19 December 2026 and connects those adapters to the production CLI. That mocked software activation does not add a new live protocol observation and does not establish physical printer safety. Phase 5B.3D remains pending. The configured operation timeout bounds the complete translated upload or print-start operation. The WebSocket handshake timeout alone must not be relied upon to bound subsequent acknowledgement reads.

On 18 December 2026 the vendor app sent `POST /api/pausePrint`, then `POST /api/resumePrint`, then `POST /api/stopPrint`. Each request had an empty body and no query. Each response had `RetCode` 0 and `RetMessage` `Command done.` The capture is retained privately. Filament remove and insert were not in that capture.

## Phase 6.2A Experiment A, 21 December 2026

Confirmed observations from the accepted baseline capture, firmware 2.0.1_6.2.6. The operator executed one store-only translated upload. The investigator did not contact the printer.

The upload used `fileUpload,-1,0` and declaration `fileUpload,-2,Phase6_Status5_Baseline_A.xcode,293156,1,1,`. Negotiation returned `totalSeq` 1 and `maxLen` 1048576. The single chunk was acknowledged. No later printer WebSocket message followed that acknowledgement. OpenXMaker then issued HTTP inventory, download, `getState`, and `getPrintInfo` on other connections while the upload TCP socket was still open. The client closed that socket with TCP FIN and no WebSocket close frame. The printer replied with FIN. No RST was observed.

Immediate post-upload status in the capture was `getState` result 5 and `getPrintInfo` Status 5 / Print_Status 5, with `Message` `File is uploading.` Status 5 was already present 0.128 seconds after the final acknowledgement, before the client closed the upload socket. Stored-file download matched size 293156 and the source SHA-256. No `startPrint` request was sent.

A re-decode of the earlier native capture showed that the native client, not the printer, sent the first WebSocket close frame after the final acknowledgement. The printer replied with a close frame and then initiated TCP FIN. That native transfer used count 1. The close-handshake difference is confirmed on the wire. It is not established as the cause of Status 5.

The same Experiment A inventory listed 10 files before upload, including `OpenXMaker_Test_03.xcode`. After upload the inventory still listed 10 files, included the new name, and no longer included `OpenXMaker_Test_03.xcode`. The capture contains no `/api/deleteFile` request. Offline firmware disassembly found that `addToFileInfo` calls `deleteOldestFile`, and `getOldestFileName(10, false)` selects a deletion candidate when the stored count is at least 10. The deleted name as the minimum `RowId` row is inferred. The printer database was not read.

## Graceful upload close, Phase 6.2B.1

After a complete count-0 conversation and the final matching acknowledgement, OpenXMaker now sends a normal WebSocket close frame and waits up to one second for a peer reply. The wait is also bounded by the remaining operation deadline. The TCP connection is always released afterwards. Failed, incomplete, or uncertain exchanges still use a forced connection close.

The translated path closes the upload socket after the final acknowledgement and before HTTP download and status checks. Those checks use separate connections. Native and experimental `ExchangeUpload` use the same close helper.

A successful close handshake is not an upload acknowledgement, stored-file proof, or printer-readiness result. A close-handshake failure after complete acknowledgements does not resend the file. This close change is not a Status 5 recovery method. The established power-cycle workaround remains in force.

Close-result classification follows Gorilla WebSocket v1.5.3. A received close frame is reported as `CloseError`. An empty close payload, as in the native capture, is reported as `CloseNoStatusReceived` (1005) and is a completed handshake. TCP termination without a received close frame is reported as `CloseAbnormalClosure` (1006) and is not a completed handshake. An outgoing close-frame write failure is also not a completed handshake.

## Phase 6.2B Experiment B, 21 December 2026

Confirmed observations from the accepted comparison capture, firmware 2.0.1_6.2.6. The operator executed one store-only translated upload after the graceful-close implementation. The investigator did not contact the printer.

The upload used `fileUpload,-1,0` and declaration `fileUpload,-2,Phase6_Status5_Comparison_B.xcode,293156,1,1,`. Negotiation returned `totalSeq` 1 and `maxLen` 1048576. The reassembled chunk payload was 293156 bytes and matched the source SHA-256. The final acknowledgement was seq 1, totalSeq 1, result 0.

After that acknowledgement the client sent a masked WebSocket close frame with status code 1000 and a two-byte payload `03e8`. The printer replied with an unmasked close frame with the same status code and payload. The client then sent TCP FIN. The printer FIN was captured as a retransmission; the preceding printer ACK implies the original printer FIN sequence. No RST was observed on the upload connection. The handshake completed. It did not fall back to a forced close without close frames.

Unlike Experiment A, HTTP inventory, download, and the first post-upload status requests occurred after the upload socket close. The first captured post-upload `getState` result was 5, 0.128 seconds after the final acknowledgement. The capture contains no status sample between the final acknowledgement and the close handshake.

No `startPrint`, count-1 initialization, HTTP upload, or `deleteFile` request was present. Status 5 remained through the later operator samples and cleared only after a manual power cycle. The stored file remained and matched the source identity.

Experiment B started and ended with 10 stored files. `cube_0_01_110610.xcode` disappeared from the directory listing, inventory, and printed history without a captured delete request. Together with Experiment A, this supports automatic retention at 10 files. The printer database was not read.
