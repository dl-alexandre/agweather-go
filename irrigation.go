package weather

import (
	"errors"
	"math"
)

// Irrigation uses a period total for effective rainfall, supplied separately
// because a rain gauge cannot measure how much water reached the root zone.
type Irrigation struct {
	CropCoefficient     float64 `json:"crop_coefficient"`
	EffectiveRainfallMM float64 `json:"effective_rainfall_mm"`
	CropETMM            float64 `json:"crop_et_mm"`
	NetNeedMM           float64 `json:"net_irrigation_need_mm"`
}

func CalculateIrrigation(referenceMM, kc, effectiveMM float64) (Irrigation, error) {
	if math.IsNaN(kc) || math.IsInf(kc, 0) || kc <= 0 {
		return Irrigation{}, errors.New("crop coefficient must be a finite value greater than zero")
	}
	if math.IsNaN(effectiveMM) || math.IsInf(effectiveMM, 0) || effectiveMM < 0 {
		return Irrigation{}, errors.New("effective rainfall must be a finite non-negative value")
	}
	crop := referenceMM * kc
	if math.IsNaN(crop) || math.IsInf(crop, 0) {
		return Irrigation{}, errors.New("non-finite crop ET")
	}
	return Irrigation{kc, effectiveMM, crop, math.Max(crop-effectiveMM, 0)}, nil
}
