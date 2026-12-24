# OpenXMaker — agent instructions

Build an independent local client for the owner's X-MAKER JOY AI+ printer. Use Go, a CLI first, then Wails and OrcaSlicer integration. Windows is the initial development platform; keep the core portable to Linux. On Windows, use PowerShell as the primary development terminal for build, test, and git commands.

Read README.md, docs/API.md, docs/PROTOCOL.md, DISCLAIMER.md and docs/PUBLIC_TESTING.md before implementing. Treat observed behavior, prior research reports and hypotheses differently. Never invent an endpoint, acknowledgement or field meaning. Historical research reports remain in the private research archive.

## Engineering rules
- Use `context.Context`, explicit deadlines, typed errors and dependency injection for HTTP and WebSocket transports. Suggested WebSocket dependency: gorilla/websocket; pin the version in go.mod/go.sum.
- Keep protocol logic in internal/printer; shared application services in internal/app; CLI in cmd/openxmaker; G-code analysis in internal/gcode; diagnostics in internal/diagnostics. No GUI dependency in the protocol library or in internal/app.
- Use byte slices for file data, never normalize CRLF, trim whitespace or re-encode payloads. Use int64 for file sizes. Check every acknowledgement and reject unexpected sequence/result values.
- Never automatically start a print after uploading. Do not retry a partially completed upload automatically. No firmware changes, shell commands on the printer, safety bypasses, or automatic recovery actions.
- Default tests must use mock servers and synthetic fixtures. Real printer tests must be opt-in, with explicit address and operator approval for any write. Never run live tests in CI.
- Do not commit vendor binaries, downloaded firmware, raw captures, logs, private network details, or vendor-generated print files. Research remains in the sibling research directory.
- Run gofmt, go test ./..., go vet ./... before committing. Keep changes small and document new observations with date, firmware and reproduction steps.
