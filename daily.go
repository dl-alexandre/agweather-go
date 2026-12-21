package weather

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/dl-alexandre/agweather-go/cdec"
	"github.com/dl-alexandre/agweather-go/cimis"
	"github.com/dl-alexandre/agweather-go/noaa"
)

const (
	Precipitation = "precipitation"
	ReferenceET   = "eto"
	PacificDay    = "midnight PST"
	ObserverDay   = "station observation day"
)

// Observation holds one source's reading, including a flagged numeric value.
// A nil amount is unknown. Never substitute a trace for a dry day.
type Observation struct {
	Station    Station  `json:"station"`
	Date       string   `json:"date"`
	Metric     string   `json:"metric"`
	MM         *float64 `json:"mm"`
	QC         string   `json:"qc"`
	Attributes string   `json:"attributes,omitempty"`
	Kind       string   `json:"kind"`
	Boundary   string   `json:"day_boundary"`
}

type Day struct {
	Anomaly      string        `json:"precipitation_anomaly,omitempty"`
	Date         string        `json:"date"`
	Observations []Observation `json:"observations"`
	Selected     *Observation  `json:"selected"`
}

type Report struct {
	RainScreened bool        `json:"rain_screened,omitempty"`
	Irrigation   *Irrigation `json:"irrigation,omitempty"`
	Site         Site        `json:"site"`
	Metric       string      `json:"metric"`
	Days         []Day       `json:"days"`
	Covered      int         `json:"covered_days"`
	TotalMM      *float64    `json:"total_mm"`
	Warnings     []string    `json:"warnings,omitempty"`
}

// Sources may be replaced independently for testing, cache reads or offline use.
type Sources struct {
	CIMIS *cimis.Client
	Gauge func(string, time.Time, time.Time) (map[string]cdec.GaugeDay, error)
	NOAA  func(string, time.Time, time.Time) ([]noaa.Record, error)
}

func NewSources(key string) Sources {
	s := Sources{Gauge: cdec.FetchGaugeRain, NOAA: noaa.FetchDaily}
	if key != "" {
		s.CIMIS = cimis.NewClient(key)
	}
	return s
}

// Daily queries each configured source independently. Date labels use UTC
// midnight for arithmetic only. A failed provider cannot erase another's data.
func (s Sources) Daily(site Site, metric string, start, end time.Time, compare bool) (Report, error) {
	report := Report{Site: site, Metric: metric}
	if metric != Precipitation && metric != ReferenceET {
		return report, fmt.Errorf("unknown metric %q", metric)
	}
	start, end = dayLabel(start), dayLabel(end)
	if end.Before(start) || end.After(start.AddDate(0, 0, 365)) {
		return report, errors.New("select 1 to 366 days")
	}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		report.Days = append(report.Days, Day{Date: d.Format(time.DateOnly)})
	}
	var stations []Station
	if st, ok := site.Station(CIMIS); ok {
		stations = append(stations, st)
	}
	if metric == ReferenceET {
		stations = append(stations, Station{Spatial, site.Name, site.Name, site.Latitude, site.Longitude})
	} else {
		if st, ok := site.Station(CDEC); ok {
			stations = append(stations, st)
		}
		if st, ok := site.Station(NOAA); ok {
			stations = append(stations, st)
		}
	}
	available := false
	var observers map[string]Observation
	for _, st := range stations {
		var data map[string]Observation
		var err error
		if st.Provider == NOAA {
			if !compare && !report.needsObserver() {
				continue
			}
			data, err = s.ObserverRain(st.ID, start, end)
			observers = data
		} else {
			data, err = s.read(st, metric, start, end)
		}
		if err != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s %s: %v", st.Provider, st.ID, err))
			continue
		}
		available = true
		for i := range report.Days {
			day := &report.Days[i]
			obs := data[day.Date]
			obs.Station, obs.Metric, obs.Date = st, metric, day.Date
			obs.Kind, obs.Boundary = "measured", PacificDay
			if metric == ReferenceET {
				obs.Kind = "calculated"
			}
			if st.Provider == Spatial {
				obs.Kind = "modeled"
			}
			if st.Provider == NOAA {
				obs.Boundary = ObserverDay
			}
			if obs.MM == nil && obs.QC == "" {
				obs.QC = "missing"
			}
			day.Observations = append(day.Observations, obs)
			// Provider order is deliberate. NOAA daily reports may cover a
			// different period and are always retained for comparison only.
			if day.Selected == nil && obs.MM != nil && obs.Boundary == PacificDay && (obs.QC == "" || st.Provider != CDEC && usableCIMIS(obs.QC)) {
				day.Selected = &obs
			}
		}
	}
	if len(stations) == 0 {
		return report, errors.New("no applicable station at this location")
	}
	if !available {
		return report, errors.New(strings.Join(report.Warnings, " | "))
	}
	if metric == Precipitation {
		report.screenRain(observers)
	}
	report.summarize()
	return report, nil
}

func (report *Report) summarize() {
	report.Covered = 0
	report.TotalMM = nil
	var sum float64
	for _, day := range report.Days {
		if day.Selected != nil {
			report.Covered++
			sum += *day.Selected.MM
		}
	}
	if report.Covered == len(report.Days) {
		total := math.Round(sum*1000) / 1000
		report.TotalMM = &total
	}
}

func dayLabel(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s Sources) read(st Station, metric string, start, end time.Time) (map[string]Observation, error) {
	values := map[string]Observation{}
	switch st.Provider {
	case CIMIS, Spatial:
		if s.CIMIS == nil {
			return nil, errors.New("CIMIS_APP_KEY is unset")
		}
		var rows []*cimis.DailyDataRecord
		var err error
		from, to := start.Format(time.DateOnly), end.Format(time.DateOnly)
		if st.Provider == Spatial {
			rows, err = s.CIMIS.FetchDailyDataBySpatialCoordinates([]cimis.Coordinate{{Lat: st.Latitude, Lng: st.Longitude}}, from, to)
		} else {
			id, parseErr := strconv.Atoi(st.ID)
			if parseErr != nil {
				return nil, parseErr
			}
			rows, err = s.CIMIS.FetchDailyData(id, from, to)
		}
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r == nil || (st.Provider == CIMIS && r.Station != "" && r.Station != st.ID) {
				return nil, errors.New("unexpected CIMIS record")
			}
			m := r.DayPrecip
			if metric == ReferenceET {
				m = r.DayAsceEto
			}
			v, qc := cimisAmount(m)
			if _, ok := values[r.Date]; ok {
				return nil, fmt.Errorf("duplicate date %s", r.Date)
			}
			values[r.Date] = Observation{MM: v, QC: qc}
		}
	case CDEC:
		if s.Gauge == nil {
			return nil, errors.New("gauge source disabled")
		}
		days, err := s.Gauge(st.ID, start, end)
		if err != nil {
			return nil, err
		}
		for date, d := range days {
			rain := Rainfall{}.WithGauge(st.ID, d)
			values[date] = Observation{MM: rain.MM, QC: rain.GaugeQC}
		}
	case NOAA:
		if s.NOAA == nil {
			return nil, errors.New("NOAA source disabled")
		}
		rows, err := s.NOAA(st.ID, start, end)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.Station != st.ID {
				return nil, errors.New("unexpected NOAA station")
			}
			if _, ok := values[r.Date]; ok {
				return nil, fmt.Errorf("duplicate date %s", r.Date)
			}
			o := Observation{MM: millimeters(r.Precipitation), Attributes: r.Attributes}
			flags := strings.Split(r.Attributes, ",")
			if len(flags) > 1 {
				o.QC = flags[1]
			}
			if flags[0] == "T" && o.QC == "" {
				o.MM = nil
				o.QC = "trace"
			}
			values[r.Date] = o
		}
	}
	return values, nil
}
