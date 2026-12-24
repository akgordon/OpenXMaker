package desktop

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"openxmaker/internal/app"
	"openxmaker/internal/gcode"
)

const (
	ModelNone       = "none"
	ModelInspecting = "inspecting"
	ModelSelected   = "selected"
	ModelConverting = "converting"
	ModelValidating = "validating"
	ModelPassed     = "passed"
	ModelFailed     = "failed"
	ModelError      = "error"

	modelKindGcode = "gcode"
	modelKindXcode = "xcode"
)

// SelectModel reads a local G-code or Xcode file into an owned snapshot.
// It does not contact a printer.
func (c *Controller) SelectModel(path string) (View, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return c.Snapshot(), fmt.Errorf("application is closing")
	}
	if c.uploadBusy {
		c.mu.Unlock()
		return c.Snapshot(), fmt.Errorf("a printer upload operation is in progress")
	}
	c.prepareGen++
	gen := c.prepareGen
	c.sourcePath = ""
	c.sourceName = ""
	c.sourceKind = ""
	c.sourceBytes = nil
	c.sourceSHA256 = ""
	c.clearModelDisplayLocked()
	c.invalidateUploadForModelLocked()
	c.view.ModelState = ModelInspecting
	c.view.ModelStateLabel = "Inspecting"
	c.view.ModelBusy = true
	c.view.ModelCanConvert = false
	c.view.ModelCanValidate = false
	c.view.ModelCanSave = false
	c.view.ModelCanClear = true
	c.bumpLocked()
	c.prepareWG.Add(1)
	hook := c.inspectHook
	c.mu.Unlock()
	defer c.prepareWG.Done()
	if hook != nil {
		hook()
	}

	body, kind, name, err := readModelFile(path)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.prepareGen != gen || c.closed {
		return cloneView(c.view), fmt.Errorf("model selection was replaced")
	}
	c.view.ModelBusy = c.prepareBusy
	if err != nil {
		c.clearModelLocked()
		c.view.ModelState = ModelError
		c.view.ModelStateLabel = "Error"
		c.view.ModelError = err.Error()
		c.view.ModelCanClear = true
		c.appendLogLocked("Model selection failed: " + err.Error())
		c.bumpLocked()
		return cloneView(c.view), err
	}
	report, inspectErr := gcode.Inspect(bytes.NewReader(body))
	if inspectErr != nil {
		c.clearModelLocked()
		c.view.ModelState = ModelError
		c.view.ModelStateLabel = "Error"
		c.view.ModelError = inspectErr.Error()
		c.view.ModelCanClear = true
		c.appendLogLocked("Model inspection failed: " + inspectErr.Error())
		c.bumpLocked()
		return cloneView(c.view), inspectErr
	}
	report.Size = int64(len(body))
	c.sourcePath = path
	c.sourceName = name
	c.sourceKind = kind
	c.sourceBytes = append([]byte(nil), body...)
	c.sourceSHA256 = app.PayloadSHA256(c.sourceBytes)
	c.applyInspectLocked(report)
	c.view.ModelState = ModelSelected
	c.view.ModelStateLabel = "File selected"
	c.view.ModelSource = name
	c.view.ModelKind = kind
	c.view.ModelConversion = unavailable
	c.view.ModelValidation = "Not validated"
	c.view.ModelPreparedName = unavailable
	c.view.ModelPreparedSize = unavailable
	c.view.ModelError = ""
	c.view.ModelCanClear = true
	c.view.ModelBusy = c.prepareBusy
	if kind == modelKindGcode {
		c.view.ModelActionLabel = "Convert & Validate"
		c.view.ModelCanConvert = true
		c.view.ModelCanValidate = false
		c.view.ModelDetails = "G-code selected. Convert and independently validate before using the result."
	} else {
		c.view.ModelActionLabel = "Validate"
		c.view.ModelCanConvert = false
		c.view.ModelCanValidate = true
		c.view.ModelDetails = "Xcode selected. Independent validation is required; the file extension is not proof of validity."
	}
	c.appendLogLocked("Selected source file " + name + ".")
	c.bumpLocked()
	return cloneView(c.view), nil
}

// ConvertAndValidate converts the owned G-code snapshot and independently
// validates the resulting Xcode. It does not upload or start a print.
func (c *Controller) ConvertAndValidate() (View, error) {
	return c.runPrepare(modelKindGcode, true)
}

// ValidateSelected independently validates the owned Xcode snapshot.
func (c *Controller) ValidateSelected() (View, error) {
	return c.runPrepare(modelKindXcode, false)
}

func (c *Controller) runPrepare(wantKind string, convert bool) (View, error) {
	c.mu.Lock()
	if c.uploadBusy {
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("a printer upload operation is in progress")
	}
	c.mu.Unlock()
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return c.Snapshot(), fmt.Errorf("application is closing")
	}
	if c.prepareBusy {
		c.mu.Unlock()
		return c.Snapshot(), fmt.Errorf("a model preparation operation is already running")
	}
	if c.sourceKind != wantKind || len(c.sourceBytes) == 0 {
		c.mu.Unlock()
		if wantKind == modelKindGcode {
			return c.Snapshot(), fmt.Errorf("select a G-code file before converting")
		}
		return c.Snapshot(), fmt.Errorf("select an Xcode file before validating")
	}
	c.prepareBusy = true
	gen := c.prepareGen
	source := append([]byte(nil), c.sourceBytes...)
	name := c.sourceName
	c.clearPreparedLocked()
	c.view.ModelDetails = unavailable
	c.view.ModelError = ""
	if convert {
		c.view.ModelState = ModelConverting
		c.view.ModelStateLabel = "Converting"
		c.view.ModelConversion = "Converting"
		c.appendLogLocked("Converting " + name + ".")
	} else {
		c.view.ModelState = ModelValidating
		c.view.ModelStateLabel = "Validating"
		c.view.ModelConversion = "Not converted"
		c.appendLogLocked("Validating " + name + ".")
	}
	c.view.ModelValidation = "Validating"
	c.view.ModelBusy = true
	c.view.ModelCanConvert = false
	c.view.ModelCanValidate = false
	c.view.ModelCanSave = false
	c.view.ModelError = ""
	c.bumpLocked()
	c.prepareWG.Add(1)
	hook := c.prepareHook
	c.mu.Unlock()
	defer c.prepareWG.Done()
	if hook != nil {
		hook()
	}

	var (
		output        []byte
		convertReport gcode.ConvertReport
		convertErr    error
	)
	if convert {
		output, convertReport, convertErr = gcode.Convert(source, gcode.Options{Machine: gcode.DefaultMachineLimits()})
	} else {
		output = source
	}

	c.mu.Lock()
	if c.prepareGen != gen || c.closed {
		c.finishStalePrepareLocked()
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("model selection was replaced")
	}
	if convertErr != nil {
		c.prepareBusy = false
		c.failPrepareLocked("Conversion failed", convertErr)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, convertErr
	}
	c.view.ModelState = ModelValidating
	c.view.ModelStateLabel = "Validating"
	if convert {
		c.view.ModelConversion = "Conversion succeeded"
		c.applyConvertMetadataLocked(convertReport)
	}
	c.bumpLocked()
	c.mu.Unlock()

	validReport, validErr := gcode.ValidateTranslatedXcode(output, gcode.DefaultMachineLimits())
	class, classErr := app.ClassifyPrintContent(output)
	sha := app.PayloadSHA256(output)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.prepareGen != gen || c.closed {
		c.finishStalePrepareLocked()
		return cloneView(c.view), fmt.Errorf("model selection was replaced")
	}
	c.prepareBusy = false
	c.view.ModelBusy = false
	if validErr != nil || !validReport.Valid {
		err := validErr
		if err == nil {
			err = fmt.Errorf("independent validation did not accept the Xcode")
		}
		c.failPrepareLocked("Validation failed", err)
		c.view.ModelDetails = formatValidationDetails(convert, convertReport, validReport, class, classErr, err)
		return cloneView(c.view), err
	}
	if classErr != nil {
		c.failPrepareLocked("Validation failed", classErr)
		c.view.ModelDetails = formatValidationDetails(convert, convertReport, validReport, class, classErr, classErr)
		return cloneView(c.view), classErr
	}
	if sha != validReport.SHA256 || int64(len(output)) != validReport.Size {
		err := fmt.Errorf("validated Xcode identity does not match the prepared bytes")
		c.failPrepareLocked("Validation failed", err)
		return cloneView(c.view), err
	}
	c.preparedBytes = append([]byte(nil), output...)
	c.preparedName = xcodeFileName(name)
	c.preparedSize = int64(len(c.preparedBytes))
	c.preparedSHA256 = sha
	c.preparedClass = class
	c.preparedFromPrinter = false
	c.view.ModelState = ModelPassed
	c.refreshPrintAvailabilityLocked()
	c.view.ModelStateLabel = "Validation passed"
	c.view.ModelValidation = "Validation passed"
	if convert {
		c.view.ModelConversion = "Conversion succeeded"
	} else {
		c.view.ModelConversion = "Not converted"
		c.applyInspectLocked(mustInspect(c.preparedBytes))
	}
	c.view.ModelPreparedName = c.preparedName
	c.view.ModelPreparedSize = fmt.Sprintf("%d bytes · Prepared offline, not uploaded", c.preparedSize)
	c.view.ModelDetails = formatValidationDetails(convert, convertReport, validReport, class, nil, nil)
	c.view.ModelError = ""
	c.view.ModelCanSave = true
	c.view.ModelCanClear = true
	c.view.ModelCanConvert = convert
	c.view.ModelCanValidate = !convert
	c.appendLogLocked("Independent validation passed for " + c.preparedName + ".")
	c.bumpLocked()
	return cloneView(c.view), nil
}

// ClearModel invalidates the selected source and any prepared result.
func (c *Controller) ClearModel() View {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.uploadBusy {
		c.appendLogLocked("Clear was rejected because a printer upload operation is in progress.")
		c.bumpLocked()
		return cloneView(c.view)
	}
	c.prepareGen++
	c.clearModelLocked()
	c.invalidateUploadForModelLocked()
	c.refreshPrintAvailabilityLocked()
	c.appendLogLocked("Model preparation cleared.")
	c.bumpLocked()
	return cloneView(c.view)
}

// PreparedExport authorizes one save of a captured validated payload.
// The payload bytes stay with the authorization and are not read again from
// the current prepared result at write time.
type PreparedExport struct {
	generation uint64
	name       string
	size       int64
	sha256     string
	payload    []byte
}

// Name is the prepared Xcode filename captured with this export.
func (e PreparedExport) Name() string {
	return e.name
}

// BeginPreparedExport captures the current validated payload and its generation.
func (c *Controller) BeginPreparedExport() (PreparedExport, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.view.ModelState != ModelPassed || len(c.preparedBytes) == 0 || c.preparedSHA256 == "" {
		return PreparedExport{}, fmt.Errorf("no validated Xcode is available to save")
	}
	return PreparedExport{
		generation: c.prepareGen,
		name:       c.preparedName,
		size:       c.preparedSize,
		sha256:     c.preparedSHA256,
		payload:    append([]byte(nil), c.preparedBytes...),
	}, nil
}

// ExportPrepared writes the current validated Xcode. Existing files are not
// overwritten. Export failure does not clear the prepared result.
func (c *Controller) ExportPrepared(path string) (View, error) {
	auth, err := c.BeginPreparedExport()
	if err != nil {
		return c.Snapshot(), err
	}
	return c.CommitPreparedExport(path, auth)
}

// CommitPreparedExport writes the payload captured by BeginPreparedExport.
// A newer selection or clear rejects the save and leaves that newer state unchanged.
func (c *Controller) CommitPreparedExport(path string, auth PreparedExport) (View, error) {
	c.mu.Lock()
	if !c.exportCurrentLocked(auth) {
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("prepared model changed before export")
	}
	hook := c.exportHook
	c.mu.Unlock()
	if hook != nil {
		hook()
	}

	if path == "" {
		return c.noteExport(auth, fmt.Errorf("save path is empty"))
	}
	if err := gcode.WriteFile(path, auth.payload, false); err != nil {
		return c.noteExport(auth, err)
	}
	written, err := gcode.ReadBoundedFile(path)
	if err != nil || int64(len(written)) != auth.size || app.PayloadSHA256(written) != auth.sha256 || !bytes.Equal(written, auth.payload) {
		if err == nil {
			err = fmt.Errorf("exported Xcode identity does not match the validated bytes")
		}
		return c.noteExport(auth, err)
	}
	return c.noteExport(auth, nil)
}

func (c *Controller) noteExport(auth PreparedExport, exportErr error) (View, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.exportCurrentLocked(auth) {
		return cloneView(c.view), exportErr
	}
	if exportErr != nil {
		c.appendLogLocked("Could not save prepared Xcode: " + exportErr.Error())
		c.view.ModelError = exportErr.Error()
		c.bumpLocked()
		return cloneView(c.view), exportErr
	}
	c.view.ModelError = ""
	c.appendLogLocked("Saved prepared Xcode " + auth.name + ".")
	c.bumpLocked()
	return cloneView(c.view), nil
}

func (c *Controller) exportCurrentLocked(auth PreparedExport) bool {
	return c.prepareGen == auth.generation &&
		c.view.ModelState == ModelPassed &&
		c.preparedName == auth.name &&
		c.preparedSize == auth.size &&
		c.preparedSHA256 == auth.sha256 &&
		int64(len(c.preparedBytes)) == auth.size &&
		app.PayloadSHA256(c.preparedBytes) == auth.sha256 &&
		int64(len(auth.payload)) == auth.size &&
		app.PayloadSHA256(auth.payload) == auth.sha256
}

// PreparedIdentity returns the retained validated payload identity without the bytes.
func (c *Controller) PreparedIdentity() (name string, size int64, sha256, class string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.view.ModelState != ModelPassed || len(c.preparedBytes) == 0 {
		return "", 0, "", "", false
	}
	return c.preparedName, c.preparedSize, c.preparedSHA256, c.preparedClass, true
}

func readModelFile(path string) ([]byte, string, string, error) {
	if strings.TrimSpace(path) == "" {
		return nil, "", "", fmt.Errorf("no model file was selected")
	}
	ext := strings.ToLower(filepath.Ext(path))
	kind := ""
	switch ext {
	case ".gcode":
		kind = modelKindGcode
	case ".xcode":
		kind = modelKindXcode
	default:
		return nil, "", "", fmt.Errorf("unsupported model file type")
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", "", fmt.Errorf("model file is missing")
		}
		return nil, "", "", fmt.Errorf("model file could not be read")
	}
	if info.IsDir() {
		return nil, "", "", fmt.Errorf("model path is a directory")
	}
	if info.Size() == 0 {
		return nil, "", "", fmt.Errorf("model file is empty")
	}
	body, err := gcode.ReadBoundedFile(path)
	if err != nil {
		if strings.Contains(err.Error(), "exceeds") {
			return nil, "", "", fmt.Errorf("model file is oversized")
		}
		return nil, "", "", err
	}
	if len(body) == 0 {
		return nil, "", "", fmt.Errorf("model file is empty")
	}
	return body, kind, filepath.Base(path), nil
}

func (c *Controller) applyInspectLocked(report gcode.Report) {
	c.view.ModelDimensions = dimensionsFromFields(report)
	c.view.ModelLayers = layersFromReport(report)
	c.view.ModelTime = timeFromFields(report)
	c.view.ModelFilament = filamentFromFields(report)
}

func (c *Controller) applyConvertMetadataLocked(report gcode.ConvertReport) {
	if report.HeaderWidth > 0 && report.HeaderDepth > 0 && report.HeaderHeight > 0 {
		c.view.ModelDimensions = fmt.Sprintf("%d × %d × %d mm", report.HeaderWidth, report.HeaderDepth, report.HeaderHeight)
	}
	if report.Layers > 0 {
		c.view.ModelLayers = fmt.Sprintf("%d", report.Layers)
	}
	if report.TimeSeconds > 0 {
		c.view.ModelTime = formatEstimate(report.TimeSeconds)
	}
	if report.WeightG > 0 {
		c.view.ModelFilament = fmt.Sprintf("%d g", report.WeightG)
	}
}

func (c *Controller) failPrepareLocked(label string, err error) {
	c.clearPreparedLocked()
	c.view.ModelState = ModelFailed
	c.view.ModelStateLabel = label
	c.view.ModelValidation = label
	if c.sourceKind == modelKindGcode && label == "Validation failed" {
		c.view.ModelConversion = "Conversion succeeded"
	} else if c.sourceKind == modelKindGcode {
		c.view.ModelConversion = "Conversion failed"
	} else {
		c.view.ModelConversion = "Not converted"
	}
	c.view.ModelPreparedName = unavailable
	c.view.ModelPreparedSize = unavailable
	c.view.ModelDetails = err.Error()
	c.view.ModelError = err.Error()
	c.view.ModelCanSave = false
	c.view.ModelCanClear = true
	c.view.ModelCanConvert = c.sourceKind == modelKindGcode
	c.view.ModelCanValidate = c.sourceKind == modelKindXcode
	c.view.ModelBusy = false
	c.appendLogLocked(label + ": " + err.Error())
	c.bumpLocked()
}

func (c *Controller) finishStalePrepareLocked() {
	changed := false
	if c.prepareBusy {
		c.prepareBusy = false
		changed = true
	}
	if c.view.ModelState != ModelInspecting && c.view.ModelBusy {
		c.view.ModelBusy = false
		changed = true
	}
	if changed {
		c.bumpLocked()
	}
}

func (c *Controller) clearModelDisplayLocked() {
	c.clearPreparedLocked()
	c.view.ModelSource = unavailable
	c.view.ModelKind = ""
	c.view.ModelDimensions = unavailable
	c.view.ModelLayers = unavailable
	c.view.ModelTime = unavailable
	c.view.ModelFilament = unavailable
	c.view.ModelConversion = unavailable
	c.view.ModelValidation = unavailable
	c.view.ModelDetails = unavailable
	c.view.ModelError = ""
}

func (c *Controller) clearPreparedLocked() {
	c.preparedName = ""
	c.preparedBytes = nil
	c.preparedSize = 0
	c.preparedSHA256 = ""
	c.preparedClass = ""
	c.preparedFromPrinter = false
	c.view.ModelCanSave = false
	c.view.ModelPreparedName = unavailable
	c.view.ModelPreparedSize = unavailable
}

func (c *Controller) clearModelLocked() {
	c.clearPreparedLocked()
	c.sourcePath = ""
	c.sourceName = ""
	c.sourceKind = ""
	c.sourceBytes = nil
	c.sourceSHA256 = ""
	savedBusy := c.view.ModelBusy
	c.view.ModelState = ModelNone
	c.view.ModelStateLabel = "No file selected"
	c.view.ModelSource = unavailable
	c.view.ModelKind = ""
	c.view.ModelDimensions = unavailable
	c.view.ModelLayers = unavailable
	c.view.ModelTime = unavailable
	c.view.ModelFilament = unavailable
	c.view.ModelConversion = unavailable
	c.view.ModelValidation = unavailable
	c.view.ModelDetails = unavailable
	c.view.ModelError = ""
	c.view.ModelActionLabel = "Convert & Validate"
	c.view.ModelCanConvert = false
	c.view.ModelCanValidate = false
	c.view.ModelCanSave = false
	c.view.ModelCanClear = false
	c.view.ModelBusy = savedBusy && c.prepareBusy
	if !c.prepareBusy {
		c.view.ModelBusy = false
	}
}

func copyModelView(dst *View, src View) {
	dst.ModelState = src.ModelState
	dst.ModelStateLabel = src.ModelStateLabel
	dst.ModelSource = src.ModelSource
	dst.ModelKind = src.ModelKind
	dst.ModelDimensions = src.ModelDimensions
	dst.ModelLayers = src.ModelLayers
	dst.ModelTime = src.ModelTime
	dst.ModelFilament = src.ModelFilament
	dst.ModelConversion = src.ModelConversion
	dst.ModelValidation = src.ModelValidation
	dst.ModelPreparedName = src.ModelPreparedName
	dst.ModelPreparedSize = src.ModelPreparedSize
	dst.ModelDetails = src.ModelDetails
	dst.ModelError = src.ModelError
	dst.ModelActionLabel = src.ModelActionLabel
	dst.ModelCanConvert = src.ModelCanConvert
	dst.ModelCanValidate = src.ModelCanValidate
	dst.ModelCanSave = src.ModelCanSave
	dst.ModelCanClear = src.ModelCanClear
	dst.ModelBusy = src.ModelBusy
}

func dimensionsFromFields(report gcode.Report) string {
	width := strings.TrimSpace(report.Fields["WIDTH"])
	depth := strings.TrimSpace(report.Fields["DEPTH"])
	height := strings.TrimSpace(report.Fields["HEIGHT"])
	if width == "" || depth == "" || height == "" {
		return unavailable
	}
	return width + " × " + depth + " × " + height + " mm"
}

func layersFromReport(report gcode.Report) string {
	if value := strings.TrimSpace(report.Fields["LAYER_COUNT"]); value != "" {
		return value
	}
	if report.TotalLayerSeen && report.TotalLayer > 0 {
		return fmt.Sprintf("%d", report.TotalLayer)
	}
	return unavailable
}

func timeFromFields(report gcode.Report) string {
	value := strings.TrimSpace(report.Fields["TIME"])
	if value == "" {
		return unavailable
	}
	seconds := 0
	for _, c := range value {
		if c < '0' || c > '9' {
			return unavailable
		}
		seconds = seconds*10 + int(c-'0')
	}
	if seconds <= 0 {
		return unavailable
	}
	return formatEstimate(seconds)
}

func filamentFromFields(report gcode.Report) string {
	if value := strings.TrimSpace(report.Fields["WEIGHT"]); value != "" {
		return value + " g"
	}
	return unavailable
}

func formatEstimate(seconds int) string {
	if seconds <= 0 {
		return unavailable
	}
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %dm %ds", h, m, s)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

func xcodeFileName(source string) string {
	base := filepath.Base(source)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" {
		stem = "model"
	}
	return stem + ".xcode"
}

func mustInspect(body []byte) gcode.Report {
	report, err := gcode.Inspect(bytes.NewReader(body))
	if err != nil {
		return gcode.Report{Fields: map[string]string{}}
	}
	report.Size = int64(len(body))
	return report
}

func formatValidationDetails(converted bool, convert gcode.ConvertReport, valid gcode.TranslatedXcodeReport, class string, classErr, validErr error) string {
	var b strings.Builder
	if converted {
		b.WriteString("Conversion: succeeded\n")
		fmt.Fprintf(&b, "Converted layers: %d\n", convert.Layers)
		fmt.Fprintf(&b, "Converted size: %d\n", convert.OutputSize)
		fmt.Fprintf(&b, "Converted SHA-256: %s\n", convert.OutputSHA256)
		fmt.Fprintf(&b, "Rounding continuations: %d\n", convert.RoundingContinuations)
		fmt.Fprintf(&b, "Bed temperature commands removed: %d\n", convert.BedTemperatureCommandsRemoved)
		for _, warning := range convert.Warnings {
			b.WriteString("Conversion warning: " + warning + "\n")
		}
	} else {
		b.WriteString("Conversion: not performed\n")
	}
	if validErr != nil {
		b.WriteString("Independent validation: failed\n")
		b.WriteString("Reason: " + validErr.Error() + "\n")
	} else if valid.Valid {
		b.WriteString("Independent validation: passed\n")
	} else {
		b.WriteString("Independent validation: failed\n")
	}
	fmt.Fprintf(&b, "Validated size: %d\n", valid.Size)
	if valid.SHA256 != "" {
		fmt.Fprintf(&b, "Validated SHA-256: %s\n", valid.SHA256)
	}
	if valid.Layers > 0 {
		fmt.Fprintf(&b, "Validated layers: %d\n", valid.Layers)
	}
	if valid.MotionObserved {
		fmt.Fprintf(&b, "Observed bounds: X %.3f–%.3f, Y %.3f–%.3f, Z %.3f–%.3f\n", valid.MinX, valid.MaxX, valid.MinY, valid.MaxY, valid.MinZ, valid.MaxZ)
		fmt.Fprintf(&b, "Observed max path feed: %.3f\n", valid.MaxPathFeed)
		fmt.Fprintf(&b, "Observed max Z feed: %.3f\n", valid.MaxZFeed)
		fmt.Fprintf(&b, "Observed max E-only feed: %.3f\n", valid.MaxEOnlyFeed)
		fmt.Fprintf(&b, "Observed max cross section: %.3f\n", valid.MaxCrossSection)
		fmt.Fprintf(&b, "Observed max volumetric flow: %.3f\n", valid.MaxFlow)
		fmt.Fprintf(&b, "Validated rounding continuations: %d\n", valid.RoundingContinuations)
	}
	limits := gcode.DefaultMachineLimits()
	fmt.Fprintf(&b, "Machine limits: X %.0f–%.0f, Y %.0f–%.0f, Z %.0f–%.0f, max volumetric %.3f, max cross section %.3f\n",
		limits.MinX, limits.MaxX, limits.MinY, limits.MaxY, limits.MinZ, limits.MaxZ, limits.MaxVolumetric, limits.MaxCrossSection)
	if classErr != nil {
		b.WriteString("Content classification: " + class + "\n")
		b.WriteString("Classification reason: " + classErr.Error() + "\n")
	} else if class != "" {
		b.WriteString("Content classification: " + class + "\n")
	}
	for _, warning := range valid.Warnings {
		b.WriteString("Validation note: " + warning + "\n")
	}
	b.WriteString("Independent validation is not a guarantee of print quality or physical safety.\n")
	b.WriteString("This result does not upload the file or authorize a print.")
	return strings.TrimSpace(b.String())
}
