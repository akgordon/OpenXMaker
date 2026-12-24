# OpenXMaker

![OpenXMaker logo](artwork/openxmaker-logo.png)

OpenXMaker is an independent open-source local client for the AOSEED X-MAKER JOY AI+. It is not an official AOSEED product.

Version 1.0.0 is the initial Windows release. Download the installer or portable ZIP from the [Releases page](https://github.com/akgordon/OpenXMaker/releases). Compatibility is limited to the tested printer, firmware, and slicer versions recorded in [docs/RELEASE_ACCEPTANCE.md](docs/RELEASE_ACCEPTANCE.md).

The accepted installer and portable ZIP are frozen. Their packaged [release notes](docs/user/RELEASE_NOTES.md) still contain an earlier sentence that clean Windows VM installation acceptance was pending. That acceptance has since passed. This README, the Releases page, and [docs/RELEASE_ACCEPTANCE.md](docs/RELEASE_ACCEPTANCE.md) are the current public record.

Read [DISCLAIMER.md](DISCLAIMER.md) before use. The software is provided as is. Users operate it at their own risk and remain responsible for safe printer operation.

## Documentation

- [Quick start](docs/user/QUICK_START.md)
- [User guide](docs/user/USER_GUIDE.md)
- [Troubleshooting](docs/user/TROUBLESHOOTING.md)
- [Release notes](docs/user/RELEASE_NOTES.md)
- [Release acceptance](docs/RELEASE_ACCEPTANCE.md)
- [Disclaimer](DISCLAIMER.md)
- [License](LICENSE)
- [Third-party notices](THIRD_PARTY_NOTICES.md)
- [Contributing](CONTRIBUTING.md)
- [Security](SECURITY.md)
- [Printer API](docs/API.md)
- [Protocol notes](docs/PROTOCOL.md)
- [G-code translator](docs/GCODE_TRANSLATOR.md)
- [OrcaSlicer settings](docs/ORCASLICER_SETTINGS.md)
- [Public and private testing](docs/PUBLIC_TESTING.md)
- [Release build](docs/RELEASE_BUILD.md)

## Supported workflow

1. Install OrcaSlicer 2.5.4 from the official releases: https://github.com/OrcaSlicer/OrcaSlicer/releases
2. Import `profiles/orcaslicer/X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer`.
3. Slice a model and export G-code.
4. Convert and independently validate the G-code in OpenXMaker.
5. Upload the validated Xcode file. Uploading does not start printing.
6. Authorize and start a print only after physically confirming printer readiness.

OpenXMaker does not bundle or automatically install OrcaSlicer.

## Build the CLI

From this directory, with Go 1.27:

```text
go build -o openxmaker.exe ./cmd/openxmaker
```

On Linux, use `-o openxmaker`.

Example status command:

```text
openxmaker status --host 192.168.1.10
openxmaker status --host printer.local --timeout 5s --verbose
```

## Build the desktop application

Prerequisites: Go 1.27, Node.js, npm, Wails CLI v2.17.4, and Microsoft Edge WebView2.

```text
cd cmd/openxmaker-desktop/frontend
npm ci
npm run build
cd ..
wails build -clean -platform windows/amd64
```

Windows packaging is described in [docs/RELEASE_BUILD.md](docs/RELEASE_BUILD.md).

## Tests

Public tests must pass from a clean checkout without private research files. Generate the frontend bundle and Wails bindings first; those generated files stay uncommitted. See [docs/PUBLIC_TESTING.md](docs/PUBLIC_TESTING.md).

```text
cd cmd/openxmaker-desktop/frontend
npm ci
npm run build
cd ..
wails generate module
cd ../..
go test ./...
go vet ./...
```

Private historical fixtures are documented in [docs/PUBLIC_TESTING.md](docs/PUBLIC_TESTING.md).

## Safety

- Operate only on a printer you own or have permission to use.
- Keep the printer on a trusted LAN. Observed interfaces use plain HTTP and WebSocket.
- Do not expose printer ports to the internet.
- Uploading and printing are separate operations.
- Never automatically start a print after uploading.
- Closing OpenXMaker does not stop a physical print.
- Independent software validation does not guarantee physical printing safety.
- Do not disable Windows security protections to work around unsigned builds.

## License

OpenXMaker is licensed under the MIT License. See [LICENSE](LICENSE).
