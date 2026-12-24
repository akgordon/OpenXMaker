# OpenXMaker — OrcaSlicer Settings

## Recommended baseline: 21 December 2026

The recommended baseline configuration is `profiles/orcaslicer/X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer` (4410 bytes, SHA-256 `a1c3c613dacb084c42a70ff935738cc469659e69ed81372d20966e3eb39066d7`). That bundle was exported from OrcaSlicer and subsequently normalized by correcting three support configuration values. The original 18 December 2026 bundle and the earlier 7.8 mm³/s PLA preset are not part of the public source tree. On 21 December 2026 that adopted bundle imported successfully into an isolated Microsoft Store OrcaSlicer 2.5.4.0 configuration launched with `--datadir`. The original `%APPDATA%\OrcaSlicer` hashes remained unchanged. Users must explicitly select the custom printer, filament, and process presets after import.

## Validated baseline: December 18, 2026

This document records the configuration used for the first successful independent OrcaSlicer print on the AOSEED X-MAKER JOY AI+. It is a reference for OpenXMaker development, not a claim of general-purpose printing compatibility.

The validated OrcaSlicer 2.5.4 configuration is recorded below. Download OrcaSlicer from https://github.com/OrcaSlicer/OrcaSlicer/releases.

### Evidence and reproducibility

The original G-code, converted Xcode and exported printer bundle were inspected directly. Both test-file hashes below were independently recomputed. The bundle was exported after the successful print; it is the current saved configuration, not proof that every inherited setting was identical at slice time. Explicit preset values below are distinguished from observed toolpath behavior and inherited settings. Earlier screenshots are historical, not authoritative where they differ from the export.

## 1. Environment and presets

| Setting | Value |
|---|---|
| Slicer | OrcaSlicer 2.5.4 |
| Platform | Windows 11 |
| Printer | AOSEED X-MAKER JOY AI+ |
| Firmware | 2.0.1_6.2.6 |
| Printer preset (exported name) | `X-MAKER JOY AI+ 0.4 nozzle` |
| Filament preset (exported name) | `X-MAKER JOY AI+ PLA` |
| Process preset (exported name) | `0.20mm Standard @X-MAKER JOY AI+` |
| G-code flavor | Klipper |

## 2. Printer profile

| Setting | Value / evidence |
|---|---|
| Printable area | 120 × 120 mm, origin at front-left (0,0) |
| Printable height | 120 mm |
| Nozzle diameter | 0.4 mm |
| Extruders | One |
| Heated bed | None; no bed heating commands in test output |
| Extrusion mode | Absolute (`M82`) |
| Positioning | Absolute (`G90`) |
| Units | Millimeters (`G21`) |
| Thumbnail sizes | 48 × 48 and 300 × 300, PNG (observed output) |
| Object exclusion | No object-exclusion commands in successful source |
| Retraction distance | 4.5 mm (observed) |
| Retraction speed | 35 mm/s (`F2100`, observed) |
| Deretraction speed | 35 mm/s (observed) |
| Firmware retraction | Explicit E-axis moves rather than G10/G11 |

### Machine motion limits

These are printer firmware limits from the researched machine configuration, not a complete record of OrcaSlicer machine-limit fields.

| Limit | Value |
|---|---:|
| Maximum velocity | 500 mm/s |
| Maximum acceleration | 3000 mm/s² |
| Maximum Z velocity | 10 mm/s |
| Maximum Z acceleration | 100 mm/s² |
| Square corner velocity | 4 mm/s |

The successful source emitted acceleration changes of 250, 500, 1000 and 1500 mm/s². XY travel reached 150 mm/s. Some source Z moves requested `F4500`; the experimental conversion reduced Z-only feed requests to the machine limit. The source G-code is not itself the approved upload file. Future converters must validate modal and combined-axis motion, not just explicit feed words.

## 3. Filament profile

| Setting | Value / evidence |
|---|---|
| Material | PLA |
| Filament diameter | 1.75 mm |
| Density | 1.24 g/cm³ (source metadata) |
| First-layer nozzle temperature | 225 °C |
| Other-layer nozzle temperature | 225 °C; no subsequent temperature change until shutdown |
| Bed temperature | No heated bed; no bed heating requested |
| Cooling | Initially off; later fan commands S127, S250, S252 and S255 observed |
| Flow ratio | 1.0 (exported) |
| Maximum volumetric speed | Original export: 8 mm³/s. Recommended PLA setting: 7.8 mm³/s |
| Pressure advance override | Not established; firmware configuration has 0.05 |

The observed cooling commands correspond to approximately 0%, 50%, 98%, 99% and 100% of the 0–255 command range. They do not establish the exact cooling thresholds, minimum layer time or fan ramp settings in the UI.

The original exported filament preset remains `X-MAKER JOY AI+ PLA` with `filament_max_volumetric_speed` `["8","21","40","12","21","30"]`. Preserve that original 8.0 mm³/s preset and the original bundle unchanged. The recommended PLA maximum volumetric speed is now 7.8 mm³/s. The recommended filament preset is the authentic OrcaSlicer export stored at `profiles/orcaslicer/X-MAKER_JOY_AI_Plus_PLA_7.8.json`. Its internal `name` and `filament_settings_id` remain `X-MAKER JOY AI+ PLA`. Only the first volumetric-speed entry differs from the original export. Alternate array entries are unchanged and remain unvalidated. The printer default filament remains `Generic PLA @System`, so users must explicitly select the custom PLA filament preset. 7.8 mm³/s was physically validated with the 19 December 2026 Benchy print. That result is not a guarantee of compatibility with every model. The 21 December 2026 isolated import confirmed the custom PLA preset at 1.75 mm diameter and 7.8 mm³/s after explicit selection. The translator flow limit remains 8.0 mm³/s with a 0.15 mm³/s tolerance.

## 4. Process profile

| Setting | Validated output / recorded baseline |
|---|---|
| Nominal layer height | 0.20 mm |
| First-layer height | 0.30 mm (actual output) |
| Walls | Inner and outer wall paths on each of 63 layers; two wall loops consistent with output |
| Wall generator | Classic (exported) |
| Wall order | Inner/Outer in screenshot and first-layer output |
| Outer wall line width | 0.40 mm (output) |
| Inner wall line width | 0.44 mm nominal; 0.48 mm first layer (output) |
| Sparse infill line width | 0.44 mm (output) |
| Top surface line width | Approximately 0.375 mm (output) |
| First-layer wall speed | 20 mm/s (output) |
| First-layer bottom fill speed | 24 mm/s (output) |
| Outer wall speed | 40 mm/s (exported) |
| Inner wall speed | 60 mm/s (exported) |
| Top surface speed | 40 mm/s observed |
| Travel speed | Up to 150 mm/s observed |
| Supports | No support paths in the cube test output. Phase 5B.3G.2 later demonstrated generated support printing. Support removability optimization is deferred |
| Raft / brim / skirt | No such paths identified in test output; separate startup prime lines present |
| Layer statistics | `SET_PRINT_STATS_INFO CURRENT_LAYER=1` through `63` |

Actual extrusion speeds vary with cooling, geometry and slicer limits. The exported process explicitly selects Grid infill, Classic walls and no brim. Infill density, nominal layer height, shell counts, seam options, wall order and support enablement are not explicitly present in the exported process JSON; consult the parent preset or saved 3MF. The successful output contains 63 layers at nominal 0.20 mm height and no support paths. Earlier screenshots are not confirmation of final inherited values.

## 5. Machine G-code

The following blocks are the **resolved commands emitted in the successful source file**, not a verbatim export of the OrcaSlicer template with its placeholders. Preserve this distinction when creating reusable profiles. Do not paste these fixed-temperature commands into a profile for arbitrary materials without review.

### Startup sequence (resolved)

```gcode
M104 S225
M105
G28
G0 X0 Y120 F6000
G0 Z15 F500
M109 S225
G90
M82
G92 E0
G0 F6000 X12 Y0 Z0.3
G1 F1200 X108 E13.5
G1 X12 E27
G92 E0
G90
G21
M82 ; use absolute distances for extrusion
G92 E0
; Filament gcode
M106 S0
```

This homes the printer, waits for nozzle temperature, primes two lines at the front of the plate, resets extrusion coordinates and starts with cooling off. Some commands may be emitted automatically by OrcaSlicer rather than belonging to the custom machine start field. The combined XYZ prime-position move must be considered during future motion validation.

### Layer-change behavior

The source emits layer comments, extrusion coordinate resets and Klipper layer statistics. Example from layer 1:

```gcode
;LAYER_CHANGE
;Z:0.3
;HEIGHT:0.3
;BEFORE_LAYER_CHANGE
;0.3
G1 E-4.5 F2100
G92 E0
;AFTER_LAYER_CHANGE
;0.3
SET_PRINT_STATS_INFO CURRENT_LAYER=1
```

The exact exported templates are recorded in section 8. The converter added the total-layer statistics command and native Xcode layer metadata. Standard G0/G1 motion was retained; W0/K1 translation was not required for this cube.

### Shutdown sequence (resolved)

```gcode
G92 E0
M106 S0
;TYPE:Custom
; filament end gcode
G92 E0
G1 F2100 E-2
G92 E0
G90
G0 X0 Y120 F6000
G0 Z120 F500
M107
M104 S0
M84 XYZE
M82
;End of Gcode
```

The slicer also retracts 4.5 mm immediately before this sequence. The shutdown commands park the printer, turn off cooling and nozzle heating, and disable motors. Actual post-print heater temperature was not recorded in the validation session.

## 6. Test artifacts and results

| Item | Value |
|---|---|
| Model | `cube_0.5in.stl` |
| Nominal dimensions | 12.7 × 12.7 × 12.7 mm |
| Placement | Approximately X60 Y60 |
| Source | `the historical cube G-code fixture` |
| Source size | 93,486 bytes |
| Source SHA-256 | `b11d2ef8a213d8efa1e62c881b66ef60d69134febda7dbd58a1becec13f383ea` |
| Converted file | `XMaker_Cube_Test_01_UNVALIDATED.xcode` |
| Printer filename | `Orca_Cube_Test_01.xcode` |
| Converted size | 102,553 bytes |
| Converted SHA-256 | `7a5d195af1207e0a0066d1838598653d5528af7217d9b7bb35aad012ba0d9d9e` |
| Layers | 63 |
| Estimated time | 754 seconds (12m 34s) |
| Actual reported time | 823 seconds (13m 43s) |
| Estimated filament | 430.30 mm / 1.28 g |
| Printer-reported weight | 1 g |
| Final status | Status 1, Print_Status 7 |
| Result | Physical cube completed; inventory and printed history registered |

## 7. OpenXMaker integration and limitations

- Export G-code from OrcaSlicer; convert to the native Xcode container before upload. The Xcode header, thumbnail and metadata are converter responsibilities, not standard OrcaSlicer output.
- The experimental uploader accepts only the exact approved Xcode fingerprint. Do not remove this restriction based on one successful print.
- Count-0 upload requires a power cycle to recover from status 5. The stored file survived this recovery and its downloaded SHA-256 matched the original.
- Start printing separately after checking readiness and stored file integrity.
- Keep filament detection and other printer safety features enabled.
- Minor banding and stringing were visible. Physical dimensional accuracy and general compatibility remain unverified.
- The CLI print-status validation message during active printing is a known software issue.

## 8. Exported preset bundle

The original preserved bundle is `profiles/orcaslicer/X-MAKER_JOY_AI_Plus.orca_printer` (original export had a duplicated extension). Bundle SHA-256: `041b7add6c89579f1fcadc8790e3a6392d3c6a5b0a7fbacf00444c012df21364`.

The recommended Phase 5 baseline is `profiles/orcaslicer/X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer` (4410 bytes, SHA-256 `a1c3c613dacb084c42a70ff935738cc469659e69ed81372d20966e3eb39066d7`). That file is a normalized copy of the 21 December 2026 OrcaSlicer export `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer` (4471 bytes, SHA-256 `6c000e040561e5e8fc19bf6b414eee01c3bb44aa39e3d08d919cb43070aae2a3`). The source export was preserved unchanged. The corrected copy changed only three process values: `enable_support` from `"1"` to `"0"`, `support_top_z_distance` from `"0.4"` to `"0.2"`, and `support_object_xy_distance` from `"0.5"` to `"0.35"`. Printer JSON, filament JSON and `bundle_structure.json` remained byte-identical to the source export.

The archive contains one printer, one filament and one process JSON plus `bundle_structure.json`. The printer and process JSON versions are `2.4.0.9`; filament is `2.4.0.32`. These are preset metadata versions, distinct from the slicer application version 2.5.4.

### Parent and compatibility dependencies

| Preset | Inherits |
|---|---|
| Printer | `MyKlipper 0.4 nozzle` |
| Filament | `Generic PLA @System` |
| Process | `0.20mm Standard @MyKlipper` |

The printer's default filament and process are still `Generic PLA @System` and `0.20mm Standard @MyKlipper`. The filament compatibility list names `MyKlipper 0.4 nozzle`. The printer model identifier remains `Generic Klipper Printer`. Parent JSON files are not included. Custom bed texture and model fields are empty. The host type is `octoprint`; this is not evidence of OctoPrint compatibility. Use OpenXMaker for upload. The 21 December 2026 isolated import resolved the inherited 0.20 mm layer height and 1.75 mm filament diameter after the custom presets were selected explicitly. After import, OrcaSlicer saved a reduced override set rather than a byte-identical copy of the bundle JSON.

### Explicit exported values

The following tables record raw JSON keys and values from the original 18 December 2026 bundle. The recommended Phase 5 final bundle keeps the same printer JSON and changes the filament and process values listed above. For array-valued fields the complete arrays are retained, including alternate extruder variants and `nil` entries. The first entry corresponds to the baseline standard configuration; alternate entries are not validated machine limits. Units follow OrcaSlicer conventions (mm, mm/s, mm/s², °C, seconds and percent as applicable). Boolean strings use `0`/`1`.

#### Printer preset

| JSON key | Exported value |
|---|---|
| `default_bed_type` | `""` |
| `default_filament_profile` | `["Generic PLA @System"]` |
| `default_nozzle_volume_type` | `["Standard"]` |
| `default_print_profile` | `"0.20mm Standard @MyKlipper"` |
| `deretraction_speed` | `["35","30","30"]` |
| `extruder_type` | `["Direct Drive"]` |
| `gcode_flavor` | `"klipper"` |
| `machine_max_acceleration_e` | `["1000","5000","5000","5000","5000","5000"]` |
| `machine_max_acceleration_extruding` | `["3000","20000","20000","20000","20000","20000"]` |
| `machine_max_acceleration_retracting` | `["1000","5000","5000","5000","5000","5000"]` |
| `machine_max_acceleration_travel` | `["20000","20000","20000","20000","20000","20000"]` |
| `machine_max_acceleration_x` | `["3000","20000","20000","20000","20000","20000"]` |
| `machine_max_acceleration_y` | `["3000","20000","20000","20000","20000","20000"]` |
| `machine_max_acceleration_z` | `["100","200","500","200","500","200"]` |
| `machine_max_force_Y` | `"0"` |
| `machine_max_jerk_e` | `["2.5","2.5","2.5","2.5","2.5","2.5"]` |
| `machine_max_jerk_x` | `["4","9","9","9","9","9"]` |
| `machine_max_jerk_y` | `["4","9","9","9","9","9"]` |
| `machine_max_jerk_z` | `["0.2","0.4","0.2","0.4","0.2","0.4"]` |
| `machine_max_junction_deviation` | `["0.01","0.01","0.01","0.01","0.01","0.01"]` |
| `machine_max_printed_mass` | `"0"` |
| `machine_max_speed_e` | `["35","25","25","25","25","25"]` |
| `machine_max_speed_x` | `["500","200","500","200","500","200"]` |
| `machine_max_speed_y` | `["500","200","500","200","500","200"]` |
| `machine_max_speed_z` | `["10","12","12","12","12","12"]` |
| `machine_min_extruding_rate` | `["0","0"]` |
| `machine_min_travel_rate` | `["0","0"]` |
| `max_layer_height` | `["0.32"]` |
| `min_layer_height` | `["0.08"]` |
| `nozzle_diameter` | `["0.4"]` |
| `physical_extruder_map` | `["0"]` |
| `printable_area` | `["0x0","120x0","120x120","0x120"]` |
| `printable_height` | `"120"` |
| `printer_extruder_variant` | `["Direct Drive Standard","Direct Drive High Flow","Direct Drive Extra High Flow"]` |
| `printer_model` | `"Generic Klipper Printer"` |
| `retract_after_wipe` | `["0%","0%","0%"]` |
| `retract_before_wipe` | `["70%","70%","70%"]` |
| `retract_length_toolchange` | `["2","2","2"]` |
| `retract_lift_above` | `["0","0","0"]` |
| `retract_lift_below` | `["0","0","0"]` |
| `retract_lift_enforce` | `["All Surfaces","All Surfaces","All Surfaces"]` |
| `retract_restart_extra` | `["0","0","0"]` |
| `retract_restart_extra_toolchange` | `["0","0","0"]` |
| `retract_when_changing_layer` | `["1","1","1"]` |
| `retraction_distances_when_cut` | `["18","18","18"]` |
| `retraction_length` | `["4.5","0.8","0.8"]` |
| `retraction_minimum_travel` | `["1.5","1","1"]` |
| `retraction_speed` | `["35","30","30"]` |
| `thumbnails` | `"48x48/PNG,300x300/PNG"` |
| `thumbnails_format` | `"PNG"` |
| `use_firmware_retraction` | `"0"` |
| `use_relative_e_distances` | `"0"` |
| `wipe` | `["0","1","1"]` |
| `wipe_distance` | `["1","1","1"]` |
| `wipe_tower_type` | `"type2"` |
| `z_hop` | `["0","0.4","0.4"]` |
| `z_hop_types` | `["Normal Lift","Slope Lift","Slope Lift"]` |
| `z_offset` | `"0"` |

#### Filament preset

| JSON key | Exported value |
|---|---|
| `compatible_printers` | `["MyKlipper 0.4 nozzle"]` |
| `fan_min_speed` | `["50","100","100","100","100","100"]` |
| `filament_extruder_variant` | `["Direct Drive Standard","Direct Drive High Flow","Direct Drive Extra High Flow","Bowden Standard","Bowden High Flow","Bowden Extra High Flow"]` |
| `filament_flow_ratio` | `["1","nil","nil","nil","nil","nil"]` |
| `filament_max_volumetric_speed` | `["8","21","40","12","21","30"]` |
| `filament_settings_id` | `["X-MAKER JOY AI+ PLA"]` |
| `from` | `"User"` |
| `full_fan_speed_layer` | `["3"]` |
| `hot_plate_temp` | `["0"]` |
| `hot_plate_temp_initial_layer` | `["0"]` |
| `inherits` | `"Generic PLA @System"` |
| `name` | `"X-MAKER JOY AI+ PLA"` |
| `nozzle_temperature` | `["225","220","220","220","220","220"]` |
| `nozzle_temperature_initial_layer` | `["225","220","220","220","220","220"]` |
| `slow_down_layer_time` | `["10"]` |
| `version` | `"2.4.0.32"` |

#### Process preset

| JSON key | Exported value |
|---|---|
| `accel_to_decel_enable` | `"0"` |
| `bridge_line_width` | `"0.4"` |
| `bridge_speed` | `["25","nil","nil"]` |
| `brim_type` | `"no_brim"` |
| `default_acceleration` | `["1000","nil","nil"]` |
| `exclude_object` | `"0"` |
| `from` | `"User"` |
| `gap_infill_speed` | `["30","nil","nil"]` |
| `gcode_label_objects` | `"0"` |
| `inherits` | `"0.20mm Standard @MyKlipper"` |
| `initial_layer_infill_speed` | `["24","nil","nil"]` |
| `initial_layer_line_width` | `"0.48"` |
| `initial_layer_print_height` | `"0.3"` |
| `initial_layer_speed` | `["20","nil","nil"]` |
| `initial_layer_travel_speed` | `["50%","nil","nil"]` |
| `inner_wall_acceleration` | `["1000","nil","nil"]` |
| `inner_wall_line_width` | `"0.44"` |
| `inner_wall_speed` | `["60","nil","nil"]` |
| `internal_bridge_speed` | `["100","nil","nil"]` |
| `internal_solid_infill_line_width` | `"0.48"` |
| `internal_solid_infill_speed` | `["60","nil","nil"]` |
| `line_width` | `"0.44"` |
| `name` | `"0.20mm Standard @X-MAKER JOY AI+"` |
| `outer_wall_acceleration` | `["500","nil","nil"]` |
| `outer_wall_line_width` | `"0.4"` |
| `outer_wall_speed` | `["40","nil","nil"]` |
| `overhang_2_4_speed` | `["40","nil","nil"]` |
| `print_extruder_id` | `["1","1","1"]` |
| `print_extruder_variant` | `["Direct Drive Standard","Direct Drive High Flow","Direct Drive Extra High Flow"]` |
| `print_settings_id` | `"0.20mm Standard @X-MAKER JOY AI+"` |
| `slow_down_layers` | `"2"` |
| `sparse_infill_line_width` | `"0.44"` |
| `sparse_infill_pattern` | `"grid"` |
| `sparse_infill_speed` | `["60","nil","nil"]` |
| `support_interface_speed` | `["30","nil","nil"]` |
| `support_line_width` | `"0.384"` |
| `support_speed` | `["50","nil","nil"]` |
| `top_surface_acceleration` | `["500","nil","nil"]` |
| `top_surface_line_width` | `"0.375"` |
| `top_surface_speed` | `["40","nil","nil"]` |
| `travel_acceleration` | `["1500","nil","nil"]` |
| `travel_speed` | `["150","nil","nil"]` |
| `version` | `"2.4.0.9"` |
| `wall_generator` | `"classic"` |
| `wall_loops` | `"2"` |

The printer's first travel acceleration limit entry is 20000 mm/s², not the firmware's 3000 mm/s² limit. The process travel acceleration is 1500 mm/s². Do not interpret the exported machine-limit arrays as permission to exceed firmware limits. Preserve the original bundle unchanged and validate any revised limits separately.

### Recommended PLA filament preset

Repository path: `profiles/orcaslicer/X-MAKER_JOY_AI_Plus_PLA_7.8.json`.

This file is the authentic OrcaSlicer 20 December 2026 export of `filament/X-MAKER JOY AI+ PLA.json`. The original bundle remains the preserved 8.0 mm³/s baseline. The authentic extracted file is 1063 bytes with SHA-256 `46275a7e4326d69c03dc2ff1ecd0e8247a3f6999992402fba13240d9461cd744`. Git may normalize the stored line endings separately from that working-tree hash.

| JSON key | Recommended value |
|---|---|
| `filament_max_volumetric_speed` | `["7.8","21","40","12","21","30"]` |
| `filament_settings_id` | `["X-MAKER JOY AI+ PLA"]` |
| `name` | `"X-MAKER JOY AI+ PLA"` |
| `inherits` | `"Generic PLA @System"` |
| `compatible_printers` | `["MyKlipper 0.4 nozzle"]` |

All other filament keys match the original exported filament preset, including 0 °C bed temperatures. Import this filament preset separately only when the full Phase 5 final bundle is not used. The printer default filament remains `Generic PLA @System`, so users must explicitly select the custom PLA filament preset. Do not overwrite the original 8.0 mm³/s bundle. 7.8 mm³/s is physically validated with Benchy and is not a guarantee of compatibility with every model. The recommended import path is the Phase 5 final bundle, which already contains the 7.8 mm³/s PLA preset with the 1 °C bed placeholder.

### Recommended Phase 5 final bundle

Repository path: `profiles/orcaslicer/X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer`.

| Setting | Stored value |
|---|---|
| Printer | `X-MAKER JOY AI+ 0.4 nozzle` |
| Build volume | 120 × 120 × 120 mm |
| Nozzle diameter | 0.4 mm |
| Filament | `X-MAKER JOY AI+ PLA` |
| Maximum volumetric speed | 7.8 mm³/s |
| Bed temperature | 1 °C placeholder |
| First layer height | 0.3 mm |
| Independent support layer height | Disabled |
| Enable support | Disabled |
| Top Z distance | 0.2 mm |
| Support/object XY distance | 0.35 mm |

Standard 0.2 mm layer height and 1.75 mm filament diameter remain inherited in the bundle JSON. The 21 December 2026 isolated import confirmed those inherited values in the slicer UI after explicit preset selection. The printer JSON is byte-identical to the original bundle. The filament JSON matches the committed 7.8 mm³/s preset except for the 1 °C bed-temperature placeholder. Experimental Test B support distances are not stored in this recommended bundle. Independent support layer height is stored disabled in the adopted bundle. That field was not visible in the Phase 7 imported-UI screenshots and is not recorded as a direct imported-UI verification.

### Exact custom machine G-code templates

#### `machine_start_gcode`

```gcode
M104 S[nozzle_temperature_initial_layer]
M105
G28
G0 X0 Y120 F6000
G0 Z15 F500
M109 S[nozzle_temperature_initial_layer]
G90
M82
G92 E0
G0 F6000 X12 Y0 Z0.3
G1 F1200 X108 E13.5
G1 X12 E27
G92 E0

```

#### `before_layer_change_gcode`

```gcode
;BEFORE_LAYER_CHANGE
;[layer_z]

```

#### `layer_change_gcode`

```gcode
;AFTER_LAYER_CHANGE
;[layer_z]
SET_PRINT_STATS_INFO CURRENT_LAYER={layer_num+1}
```

#### `machine_end_gcode`

```gcode
G92 E0
G1 F2100 E-2
G92 E0
G90
G0 X0 Y120 F6000
G0 Z120 F500
M107
M104 S0
M84 XYZE
M82
;End of Gcode
```

#### `machine_pause_gcode`

```gcode
PAUSE
```

#### `time_lapse_gcode`

Empty in export.

### Reproduction and distribution checklist

1. Preserve the original bundle, the original 8.0 mm³/s filament preset, the separately committed 7.8 mm³/s PLA preset, and the successful sample G-code; retain the saved 3MF project if available. Use the recommended Phase 5 final bundle for new PLA slices unless a later validation changes that recommendation.
2. Import the bundle on OrcaSlicer 2.5.4. The 21 December 2026 isolated `--datadir` import succeeded on Microsoft Store OrcaSlicer 2.5.4.0. Parent presets `MyKlipper 0.4 nozzle`, `Generic PLA @System`, and `0.20mm Standard @MyKlipper` must be available from the slicer installation.
3. Select the custom printer, process, and PLA filament presets explicitly. The printer default filament remains `Generic PLA @System`. The printer default process remains `0.20mm Standard @MyKlipper`. Compare effective settings, including inherited layer height, infill density, cooling thresholds, shell counts and support settings, with the saved project.
4. Re-slice the reference cube and compare metadata, startup/shutdown, layer count, motion and extrusion with the known successful output. A regenerated file may differ in timestamps and other metadata.
5. Keep the exact experimental upload fingerprint restriction until the general converter and additional physical tests are validated.

The original bundle is a preserved historical baseline. The recommended Phase 5 final bundle is the current working baseline. Neither file is yet a portable distribution package. Do not silently change inherited settings or treat untested alternate variants as validated.

## Phase 7 clean import: 21 December 2026

The operator launched Microsoft Store OrcaSlicer 2.5.4.0 with an isolated `--datadir` configuration, imported `X-MAKER_JOY_AI_Plus_Phase5_Final.orca_printer`, and explicitly selected:

- Printer: `X-MAKER JOY AI+ 0.4 nozzle`
- Filament: `X-MAKER JOY AI+ PLA`
- Process: `0.20mm Standard @X-MAKER JOY AI+`

Operator screenshots confirmed a 120 × 120 × 120 mm rectangular printable area, origin X0 Y0, Z offset 0 mm, 0.4 mm nozzle, Klipper flavor, 1.75 mm filament diameter, flow ratio 1.0, 225 °C nozzle temperatures, 1 °C bed placeholders, 7.8 mm³/s maximum volumetric speed, 0.2 mm nominal layer height, 0.3 mm first-layer height, supports unchecked, Top Z distance 0.2 mm, Bottom Z distance 0.2 mm, support/object XY distance 0.35 mm, raft layers 0, support wall loops 0, and 2 top and bottom interface layers.

No imported preset corrections were required. The original OrcaSlicer configuration was backed up and its 66 file hashes remained unchanged. The cable-clip STL was sliced and exported manually. OpenXMaker converted that G-code and independently validated the resulting Xcode offline. No printer contact, upload, or physical print was performed in Phase 7.

The initial-release handoff is manual G-code export from OrcaSlicer, then file selection in OpenXMaker. Receiving or converting a G-code file does not authorize upload or print start.
