package weather

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/dl-alexandre/agweather-go/cdec"
	"github.com/dl-alexandre/agweather-go/cimis"
)

// Each day retains the original CIMIS reading and QC even when a secondary
// measurement is used. A nil MM is unknown, never a dry-day observation.
type Rainfall struct {
	GaugeMM *float64 `json:"cdec_precipitation_mm"`
	Anomaly string   `json:"precipitation_anomaly"`
	MM      *float64 `json:"precipitation_mm"`
	Source  string   `json:"precipitation_source"`
	CIMISMM *float64 `json:"cimis_precipitation_mm"`
	CIMISQC string   `json:"cimis_precipitation_qc"`
	Gauge   string   `json:"cdec_station"`
	GaugeQC string   `json:"cdec_precipitation_qc"`
}

func millimeters(value string) *float64 {
	mm, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || mm < 0 || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return nil
	}
	return &mm
}

func cimisAmount(m *cimis.MeasurementValue) (*float64, string) {
	if m == nil {
		return nil, ""
	}
	qc := strings.TrimSpace(m.Qc)
	unit := strings.ToLower(strings.TrimSpace(m.Unit))
	// CIMIS station responses label metric precipitation as "(mm)".
	if unit != "" && unit != "mm" && unit != "(mm)" {
		return nil, qc
	}
	return millimeters(m.Value), qc
}

func usableCIMIS(qc string) bool {
	switch qc {
	case "I", "M", "S", "N", "H":
		return false
	}
	return true
}

func CIMISRain(m *cimis.MeasurementValue) Rainfall {
	mm, qc := cimisAmount(m)
	rain := Rainfall{CIMISMM: mm, CIMISQC: qc}
	if mm != nil && usableCIMIS(qc) {
		rain.MM = mm
		rain.Source = CIMIS
	}
	return rain
}

// WithGauge fills a gap without erasing the original CIMIS reading.
func (rain Rainfall) WithGauge(gauge string, r cdec.GaugeDay) Rainfall {
	rain.Gauge = gauge
	rain.GaugeQC = r.Flag
	rain.GaugeMM = nil
	if r.Flag == "" {
		rain.GaugeMM = &r.MM
		if rain.MM == nil {
			rain.MM = rain.GaugeMM
			rain.Source = CDEC
		}
	}
	return rain
}

// Screen checks a fresh CIMISRain(...).WithGauge(...) result before storage.
func (r *Rainfall) Screen(date string, observers map[string]Observation) {
	var primary *float64
	if r.Source == CIMIS {
		primary = r.MM
	}
	r.Anomaly = RainAnomaly(date, primary, r.GaugeMM, observers)
	if r.Anomaly == DryObserverWindow {
		r.MM, r.Source = nil, ""
	}
}

func (r Rainfall) String() string {
	value := "unknown"
	if r.MM != nil {
		value = fmt.Sprintf("%gmm (%s)", *r.MM, r.Source)
	}
	if r.CIMISQC != "" {
		value += " CIMIS-QC=" + r.CIMISQC
	}
	if r.Gauge != "" {
		value += " CDEC=" + r.Gauge
	}
	if r.GaugeQC != "" {
		value += " CDEC-QC=" + r.GaugeQC
	}
	if r.Anomaly != "" && r.GaugeMM != nil {
		value += fmt.Sprintf(" [%s, gauge=%gmm]", r.Anomaly, *r.GaugeMM)
	}
	return value
}
