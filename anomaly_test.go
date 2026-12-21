package weather_test

import (
	"testing"
	"time"

	"github.com/dl-alexandre/agweather-go"
	"github.com/dl-alexandre/agweather-go/cdec"
	"github.com/dl-alexandre/agweather-go/noaa"
)

func TestRainScreen(t *testing.T) {
	zero, one, ten, small := 0., 1., 10., 9.999
	date := "2026-07-15"
	for _, tc := range []struct {
		c, g *float64
		want string
	}{
		{&one, &ten, weather.GaugeDisagreement}, {&ten, &zero, weather.GaugeDisagreement},
		{&zero, &small, ""}, {&zero, nil, ""}, {&ten, &ten, ""},
		{nil, &ten, weather.UnverifiedGauge}, {nil, &small, ""},
	} {
		if got := weather.RainAnomaly(date, tc.c, tc.g, nil); got != tc.want {
			t.Fatalf("got %q want %q", got, tc.want)
		}
	}
	obs := map[string]weather.Observation{
		"2026-07-14": {QC: "trace"}, date: {MM: &zero}, "2026-07-16": {MM: &one},
	}
	r := weather.Rainfall{}.WithGauge("DR2", cdec.GaugeDay{MM: 25.654})
	r.Screen(date, obs)
	if r.MM != nil || r.Source != "" || *r.GaugeMM != 25.654 || r.Anomaly != weather.DryObserverWindow {
		t.Fatal(r)
	}
	obs[date] = weather.Observation{MM: &zero, QC: "X"}
	if weather.RainAnomaly(date, nil, &ten, obs) != weather.UnverifiedGauge {
		t.Fatal("used failed NOAA QC")
	}
	obs["2026-07-16"] = weather.Observation{MM: &ten}
	if weather.RainAnomaly(date, nil, &ten, obs) != "" {
		t.Fatal("ignored offset observation day")
	}
}

func TestGaugeFallbackAndReplay(t *testing.T) {
	day := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	s := weather.Sources{
		Gauge: func(string, time.Time, time.Time) (map[string]cdec.GaugeDay, error) {
			return map[string]cdec.GaugeDay{"2026-07-15": {MM: 25.654}}, nil
		},
		NOAA: func(id string, from, to time.Time) ([]noaa.Record, error) {
			if from.Day() != 14 || to.Day() != 16 {
				t.Fatal(from, to)
			}
			return []noaa.Record{
				{Station: id, Date: "2026-07-14", Attributes: "T,,N"},
				{Station: id, Date: "2026-07-15", Precipitation: "0"},
				{Station: id, Date: "2026-07-16", Precipitation: "0"},
			}, nil
		},
	}
	for _, compare := range []bool{false, true} {
		r, err := s.Daily(weather.DefaultCatalog()[0], weather.Precipitation, day, day, compare)
		if err != nil {
			t.Fatal(err)
		}
		r.ScreenRain()
		if r.Covered != 0 || r.TotalMM != nil || r.Days[0].Selected != nil || r.Days[0].Anomaly != weather.DryObserverWindow {
			t.Fatalf("%+v", r)
		}
	}
	s.NOAA = nil
	r, err := s.Daily(weather.DefaultCatalog()[0], weather.Precipitation, day, day, false)
	if err != nil || r.Covered != 1 || r.Days[0].Anomaly != weather.UnverifiedGauge || *r.TotalMM != 25.654 {
		t.Fatal(r, err)
	}
}
