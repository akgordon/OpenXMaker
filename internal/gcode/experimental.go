package gcode

import (
	"crypto/sha256"
	"fmt"
)

const experimentalCubeSHA256 = "7a5d195af1207e0a0066d1838598653d5528af7217d9b7bb35aad012ba0d9d9e"

const experimentalCubeSize = 102553

const experimentalTranslatorCubeSHA256 = "6c8568e7178f6ffd8c46743c49c7e6c9045800dd2c1ad0126f3112e820795724"

const experimentalTranslatorCubeSize = 99376

const experimentalCalibrationPlateSHA256 = "90fc03a28ee07c72019e4affe663569bd26fe3139794fbc086a99b0680a463d1"

const experimentalCalibrationPlateSize = 200926

type experimentalFingerprint struct {
	size   int
	sha256 string
}

// experimentalAllowlist is the exact supervised-test set.
// A matching hash establishes file identity, not print safety.
var experimentalAllowlist = []experimentalFingerprint{
	{size: experimentalCubeSize, sha256: experimentalCubeSHA256},
	{size: experimentalTranslatorCubeSize, sha256: experimentalTranslatorCubeSHA256},
	{size: experimentalCalibrationPlateSize, sha256: experimentalCalibrationPlateSHA256},
}

// ValidateExperimentalFile restricts experimental upload to the original
// approved cube, the authorized Phase 5A translator cube, and the exact
// reviewed Phase 5B.2 calibration plate.
func ValidateExperimentalFile(body []byte) error {
	hash := fmt.Sprintf("%x", sha256.Sum256(body))
	sizeMatched := false
	for _, allowed := range experimentalAllowlist {
		if len(body) != allowed.size {
			continue
		}
		sizeMatched = true
		if hash == allowed.sha256 {
			return nil
		}
	}
	if !sizeMatched {
		return fmt.Errorf(
			"experimental file rejected: unexpected size %d",
			len(body),
		)
	}
	return fmt.Errorf(
		"experimental file rejected: SHA256 mismatch",
	)
}
