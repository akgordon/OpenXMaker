# Contributing to OpenXMaker

OpenXMaker is an independent open-source project. Cloning, forking, bug reports, printer compatibility reports, feature suggestions, and pull requests are welcome.

Maintainers are not obligated to implement suggestions or to provide individual technical support.

## Ways to participate

- Clone or fork the repository and experiment locally.
- Report bugs with the observed behavior, expected behavior, and reproduction steps.
- Report printer compatibility, including model, firmware, and what was tested.
- Suggest features.
- Open pull requests for reviewed changes.

## Development

Public tests must pass from a clean checkout after the generated frontend bundle and Wails bindings are prepared. Keep `cmd/openxmaker-desktop/frontend/wailsjs/` uncommitted.

```text
cd cmd/openxmaker-desktop/frontend
npm ci
node --experimental-strip-types --test src/camera_present.test.ts
npm run build
cd ..
wails generate module
cd ../..
go test ./...
go vet ./...
```

Confirm that `cmd/openxmaker-desktop/frontend/wailsjs/go/main/App.d.ts` exists before the Go tests. On Windows, `powershell -File scripts\test-public.ps1` runs this sequence.

Private historical fixtures are not part of the public repository. See [docs/PUBLIC_TESTING.md](docs/PUBLIC_TESTING.md).

## Review and testing requirements

Changes that affect printer communication, machine limits, authorization, upload, print start, or other physical operation require review and testing before they can be accepted.

Do not add automatic print start, firmware changes, printer shell access, safety bypasses, or automatic recovery actions.

Do not commit vendor binaries, firmware, packet captures, private network details, or vendor-generated print files unless redistribution rights are established.

## Support

This project does not guarantee technical support. Use the issue templates for bugs, compatibility reports, and feature suggestions.
