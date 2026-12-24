# Third-party notices

OpenXMaker 1.0.0 is licensed under the MIT License. See `LICENSE`.

Third-party components remain under their own licenses. OpenXMaker does not relicense those components.

Complete license texts for components incorporated into the Windows executable or installer are in `third_party/licenses/` and, in packaged distributions, in `docs/licenses/`.

## Go modules incorporated into the Windows desktop executable

| Module | Version | License file |
|---|---|---|
| github.com/wailsapp/wails/v2 | v2.17.4 | `github.com_wailsapp_wails_v2.txt` |
| github.com/wailsapp/go-webview2 | v1.0.22 | `github.com_wailsapp_go-webview2.txt` |
| github.com/gorilla/websocket | v1.5.3 | `github.com_gorilla_websocket.txt` |
| git.sr.ht/~jackmordaunt/go-toast/v2 | v2.0.3 | `git.sr.ht_~jackmordaunt_go-toast_v2.txt` |
| github.com/bep/debounce | v1.2.1 | `github.com_bep_debounce.txt` |
| github.com/gabriel-vasile/mimetype | v1.4.16 | `github.com_gabriel-vasile_mimetype.txt` |
| github.com/google/uuid | v1.6.0 | `github.com_google_uuid.txt` |
| github.com/go-ole/go-ole | v1.3.0 | `github.com_go-ole_go-ole.txt` |
| github.com/leaanthony/go-ansi-parser | v1.6.1 | `github.com_leaanthony_go-ansi-parser.txt` |
| github.com/leaanthony/slicer | v1.6.0 | `github.com_leaanthony_slicer.txt` |
| github.com/leaanthony/u | v1.1.1 | `github.com_leaanthony_u.txt` |
| github.com/pkg/browser | v0.0.0-20240102092130-5ac0b6a4141c | `github.com_pkg_browser.txt` |
| github.com/pkg/errors | v0.9.1 | `github.com_pkg_errors.txt` |
| github.com/rivo/uniseg | v0.4.7 | `github.com_rivo_uniseg.txt` |
| github.com/samber/lo | v1.49.1 | `github.com_samber_lo.txt` |
| github.com/tkrajina/go-reflector | v0.5.8 | `github.com_tkrajina_go-reflector.txt` |
| golang.org/x/net | v0.63.0 | `golang.org_x_net.txt` |
| golang.org/x/sys | v0.50.0 | `golang.org_x_sys.txt` |
| golang.org/x/text | v0.44.0 | `golang.org_x_text.txt` |
| golang.org/x/crypto | v0.59.0 | `golang.org_x_crypto.txt` |

## Frontend build tools

The desktop frontend is built with TypeScript 5.6.3 and Vite 7.3.8. Those tools are development dependencies. The packaged application contains the compiled frontend assets produced from OpenXMaker source.

## Go runtime and standard library

The Windows executables include the Go runtime and standard library. The Go license text is included as `go_LICENSE.txt`.

## Windows runtime

OpenXMaker uses Microsoft Edge WebView2. The installer can install the WebView2 Evergreen Runtime if it is missing. WebView2 is a Microsoft runtime and is not covered by the OpenXMaker MIT license.

Microsoft documents that an application may package the Evergreen WebView2 bootstrapper with the app, or download it during setup. See https://learn.microsoft.com/microsoft-edge/webview2/concepts/distribution. The OpenXMaker installer packages `MicrosoftEdgeWebview2Setup.exe` for that documented bootstrapper deployment path.

Authenticode signature verification is additional evidence that the packaged bootstrapper was signed by Microsoft Corporation. Signature verification is not itself the redistribution license. The WebView2 Runtime remains under Microsoft's terms.

## Installer

The Windows installer is built with NSIS. The NSIS license text is included as `NSIS_COPYING.txt`.

## OrcaSlicer profile

`profiles/orcaslicer/X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer` is an OpenXMaker-exported and normalized printer, filament, and process preset bundle for OrcaSlicer 2.5.4.

The bundle inherits parent presets named `MyKlipper 0.4 nozzle`, `Generic PLA @System`, and `0.20mm Standard @MyKlipper`. Those parent names are OrcaSlicer/system preset identifiers. OrcaSlicer itself is not bundled.

The project owner approved distribution of this exported profile override bundle, subject to applicable third-party license requirements. The bundle is not a redistributed OrcaSlicer installation.

## Samples not included in the public source tree

Vendor-generated native Xcode samples and unresolved STL, 3MF, and G-code samples are excluded from the public distribution.
