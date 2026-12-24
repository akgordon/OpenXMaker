package app

import (
	"crypto/sha256"
	"fmt"

	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

const (
	AuthorizationNative       = "native"
	AuthorizationExperimental = "experimental-gcode"
	AuthorizationTranslated   = "translated-gcode"
)

// TranslatedUploadPlan holds one independently validated payload and the
// store-only plan computed from those same bytes. The owned payload is not
// exported. Phase 5B.3C must transmit the exact verified bytes returned by
// TransmissionPayload and must not reread the source path.
type TranslatedUploadPlan struct {
	Authorization      string                      `json:"authorization"`
	Source             string                      `json:"source"`
	Name               string                      `json:"name"`
	Size               int64                       `json:"size"`
	SHA256             string                      `json:"sha256"`
	Validation         string                      `json:"validation"`
	Layers             int                         `json:"layers"`
	MinX               float64                     `json:"min_x"`
	MaxX               float64                     `json:"max_x"`
	MinY               float64                     `json:"min_y"`
	MaxY               float64                     `json:"max_y"`
	MinZ               float64                     `json:"min_z"`
	MaxZ               float64                     `json:"max_z"`
	MaxPathFeed        float64                     `json:"max_path_feed"`
	MaxZFeed           float64                     `json:"max_z_feed"`
	MaxEOnlyFeed       float64                     `json:"max_e_feed"`
	MaxCrossSection    float64                     `json:"max_cross_section"`
	MaxFlow            float64                     `json:"max_flow"`
	MotionObserved     bool                        `json:"motion_observed"`
	Warnings           []string                    `json:"warnings"`
	Init               string                      `json:"init"`
	Declare            string                      `json:"declare"`
	Chunks             []int64                     `json:"chunks"`
	UploadOccurred     bool                        `json:"upload_occurred"`
	PrintStartOccurred bool                        `json:"print_start_occurred"`
	payload            []byte                      `json:"-"`
	validatedSize      int64                       `json:"-"`
	validatedSHA256    string                      `json:"-"`
	Report             gcode.TranslatedXcodeReport `json:"-"`
	Plan               printer.UploadPlan          `json:"-"`
}

func PlanTranslatedUpload(path, name string, existing []string, maxLen int64) (TranslatedUploadPlan, error) {
	body, err := gcode.ReadBoundedFile(path)
	if err != nil {
		return TranslatedUploadPlan{}, err
	}
	return BindTranslatedUpload(path, name, existing, maxLen, body)
}

func BindTranslatedUpload(path, name string, existing []string, maxLen int64, body []byte) (TranslatedUploadPlan, error) {
	owned := append([]byte(nil), body...)
	report, err := gcode.ValidateTranslatedXcode(owned, gcode.DefaultMachineLimits())
	if err != nil {
		return TranslatedUploadPlan{}, err
	}
	sum := PayloadSHA256(owned)
	size := int64(len(owned))
	if !report.Valid || report.Size != size || report.SHA256 != sum {
		return TranslatedUploadPlan{}, fmt.Errorf("translated validation report does not match the planned bytes")
	}
	plan, err := printer.PlanUploadBytes(owned, name, existing, maxLen)
	if err != nil {
		return TranslatedUploadPlan{}, err
	}
	if plan.Size != size || plan.SHA256 != sum || plan.Init != printer.UploadInitText {
		return TranslatedUploadPlan{}, fmt.Errorf("upload plan does not match the validated bytes")
	}
	return TranslatedUploadPlan{
		Authorization:      AuthorizationTranslated,
		Source:             path,
		Name:               name,
		Size:               size,
		SHA256:             sum,
		Validation:         "valid",
		Layers:             report.Layers,
		MinX:               report.MinX,
		MaxX:               report.MaxX,
		MinY:               report.MinY,
		MaxY:               report.MaxY,
		MinZ:               report.MinZ,
		MaxZ:               report.MaxZ,
		MaxPathFeed:        report.MaxPathFeed,
		MaxZFeed:           report.MaxZFeed,
		MaxEOnlyFeed:       report.MaxEOnlyFeed,
		MaxCrossSection:    report.MaxCrossSection,
		MaxFlow:            report.MaxFlow,
		MotionObserved:     report.MotionObserved,
		Warnings:           append([]string(nil), report.Warnings...),
		Init:               plan.Init,
		Declare:            plan.Declare,
		Chunks:             append([]int64(nil), plan.Chunks...),
		UploadOccurred:     false,
		PrintStartOccurred: false,
		payload:            owned,
		validatedSize:      size,
		validatedSHA256:    sum,
		Report:             report,
		Plan:               plan,
	}, nil
}

// TransmissionPayload returns a defensive copy of the owned validated bytes.
// Phase 5B.3C must transmit this exact payload. The method rechecks size and
// SHA-256 against the identity recorded at bind time and does not reread the
// source path. Public report fields are not the authoritative identity.
func (p TranslatedUploadPlan) TransmissionPayload() ([]byte, error) {
	if p.payload == nil {
		return nil, fmt.Errorf("retained payload is missing")
	}
	out := append([]byte(nil), p.payload...)
	if int64(len(out)) != p.validatedSize || PayloadSHA256(out) != p.validatedSHA256 {
		return nil, fmt.Errorf("retained payload identity mismatch")
	}
	return out, nil
}

func PayloadSHA256(body []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(body))
}
