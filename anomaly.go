package weather

import (
	"math"
	"time"
)

// Anomalies are local screening decisions, separate from provider QC flags.
const (
	GaugeDisagreement = "gauge_disagreement"
	DryObserverWindow = "dry_noaa_window"
	UnverifiedGauge   = "unverified_cdec"
	heavyMM           = 10.0
	dryMM             = 1.0
)

// NeedsObserverCheck identifies large fallback candidates. A missing reference
// is different from a measured zero.
func NeedsObserverCheck(primary, gauge *float64) bool {
	return primary == nil && gauge != nil && *gauge >= heavyMM
}

// RainAnomaly expects usable millimeter amounts, after provider QC. An observer
// may read their gauge at a different hour, so one dry NOAA day is insufficient.
func RainAnomaly(date string, primary, gauge *float64, observers map[string]Observation) string {
	if gauge == nil {
		return ""
	}
	if primary != nil {
		if math.Min(*primary, *gauge) <= dryMM && math.Max(*primary, *gauge) >= heavyMM {
			return GaugeDisagreement
		}
		return ""
	}
	if !NeedsObserverCheck(primary, gauge) {
		return ""
	}
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return UnverifiedGauge
	}
	dry := 0
	for offset := -1; offset <= 1; offset++ {
		o := observers[day.AddDate(0, 0, offset).Format(time.DateOnly)]
		switch {
		case o.QC == "trace":
			dry++
		case o.QC == "" && o.MM != nil:
			if *o.MM > dryMM {
				return ""
			}
			dry++
		}
	}
	if dry == 3 {
		return DryObserverWindow
	}
	return UnverifiedGauge
}

// ObserverRain includes a day on either side of the requested range.
func (s Sources) ObserverRain(station string, start, end time.Time) (map[string]Observation, error) {
	return s.read(Station{Provider: NOAA, ID: station}, Precipitation, start.AddDate(0, 0, -1), end.AddDate(0, 0, 1))
}

// ScreenRain applies the same checks to legacy snapshots without a network
// request. New snapshots already record decisions using the padded NOAA range.
func (r *Report) ScreenRain() {
	if r.Metric != Precipitation || r.RainScreened {
		return
	}
	obs := make(map[string]Observation)
	for _, day := range r.Days {
		for _, o := range day.Observations {
			if o.Station.Provider == NOAA {
				obs[day.Date] = o
			}
		}
	}
	r.screenRain(obs)
	r.summarize()
}

func (d Day) rainPair() (primary, gauge *float64) {
	for _, o := range d.Observations {
		switch o.Station.Provider {
		case CIMIS:
			if usableCIMIS(o.QC) {
				primary = o.MM
			}
		case CDEC:
			if o.QC == "" {
				gauge = o.MM
			}
		}
	}
	return
}

func (r *Report) needsObserver() bool {
	for _, day := range r.Days {
		if NeedsObserverCheck(day.rainPair()) {
			return true
		}
	}
	return false
}

func (r *Report) screenRain(observers map[string]Observation) {
	for i := range r.Days {
		d := &r.Days[i]
		c, g := d.rainPair()
		d.Anomaly = RainAnomaly(d.Date, c, g, observers)
		if d.Anomaly == DryObserverWindow {
			d.Selected = nil
		}
	}
	r.RainScreened = true
}
