# OrcaSlicer profile

The validated OpenXMaker baseline is `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer`.

- Size: 4410 bytes
- SHA-256: `A1C3C613DACB084C42A70FF935738CC469659E69ED81372D20966E3EB39066D7`
- Validated slicer: OrcaSlicer 2.5.4
- Official download: https://github.com/OrcaSlicer/OrcaSlicer/releases

OpenXMaker does not bundle or automatically install OrcaSlicer.

## Import

1. Install OrcaSlicer 2.5.4.
2. Import `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer`.
3. Explicitly select:
   - `X-MAKER JOY AI+ 0.4 nozzle`
   - `X-MAKER JOY AI+ PLA`
   - `0.20mm Standard @X-MAKER JOY AI+`

Do not change the validated slicer settings unless you intend to leave the accepted baseline.

## Inherited presets

The exported bundle contains user overrides. The printer preset inherits `MyKlipper 0.4 nozzle`. The filament preset inherits `Generic PLA @System`. The process preset inherits `0.20mm Standard @MyKlipper`. Those parent presets come from the OrcaSlicer installation, not from this repository.

The stored PLA maximum volumetric speed is 7.8 mm³/s. The stored bed temperatures are the 1 °C unheated-bed compatibility placeholder. Enable support is disabled. Independent support layer height is disabled.

The machine start block in `machine_start_gcode.txt` begins with `;Generated with X-MAKER Slicer.` and contains `;End of header`. It does not emit `W0` or `K1`.

See [docs/ORCASLICER_SETTINGS.md](../../docs/ORCASLICER_SETTINGS.md).
