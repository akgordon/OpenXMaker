# Public and private testing

## Public tests

Default public tests must pass from a clean checkout without private research files. A clean checkout does not contain the generated frontend bundle or Wails bindings. Prepare those generated files first, then run the Go suite. Keep `cmd/openxmaker-desktop/frontend/wailsjs/` uncommitted.

Prerequisites: Go 1.27, Node.js, npm, and Wails CLI v2.17.4.

```text
cd cmd/openxmaker-desktop/frontend
npm ci
node --experimental-strip-types --test src/camera_present.test.ts
npm run build
cd ..
wails generate module
```

Confirm that `cmd/openxmaker-desktop/frontend/wailsjs/go/main/App.d.ts` exists, then from the repository root:

```text
go test ./...
go vet ./...
```

On Windows, `powershell -File scripts\test-public.ps1` runs the same preparation and checks.

Public fixtures live in `testdata/public/`:

- `valid_bar.gcode`
- `incompatible_generic.gcode`
- `synthetic_native.xcode`

These fixtures are independently authored offline test inputs. They are not physically validated print models. They were not exported by the vendor slicer or by OrcaSlicer. `valid_bar.gcode` includes simulated OrcaSlicer 2.5.4 header markers so the converter parser can be exercised.

GitHub Actions runs the public suite on `windows-latest` in `.github/workflows/public-regression.yml`. The workflow installs Wails CLI v2.17.4 and then runs `scripts/test-public.ps1`. Generated frontend bundles and bindings stay uncommitted.

Set `OPENXMAKER_PRIVATE_FIXTURES` only for the private suite. When that variable is set, the private suite searches that directory exclusively.

## Private tests

Historical fingerprint, native-sample, and cable-clip regression coverage is kept in an explicit private suite:

```text
go test -tags private ./...
```

Set `OPENXMAKER_PRIVATE_FIXTURES` to the directory that contains the required private files, or keep those files in the private research archive used by local development.

Required private fixtures fail the private suite when they are missing. A missing private fixture is not treated as a skip.

Do not publish proprietary native Xcode samples or unresolved sample models without permission.

The accepted Windows installation scope is recorded in [RELEASE_ACCEPTANCE.md](RELEASE_ACCEPTANCE.md). Public tests do not replace that operator acceptance.

## Isolated public check

To confirm the public suite does not depend on private files, copy only the intended public source tree and approved fixtures into a separate directory. Do not copy `node_modules`, generated frontend bundles, or generated Wails bindings. Then run the preparation steps above and `go test ./...` in that directory.
