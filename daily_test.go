package weather_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dl-alexandre/agweather-go"
	"github.com/dl-alexandre/agweather-go/cdec"
	"github.com/dl-alexandre/agweather-go/cimis"
	"github.com/dl-alexandre/agweather-go/noaa"
)

func TestCIMISRainUnits(t *testing.T) {
	for _, unit := range []string{"(mm)", "mm", " (MM) ", ""} {
		r := weather.CIMISRain(&cimis.MeasurementValue{Value: "5.60", Qc: " ", Unit: unit})
		if r.MM == nil || *r.MM != 5.6 || r.Source != weather.CIMIS {
			t.Errorf("unit %q: %+v", unit, r)
		}
	}
	for _, unit := range []string{"(in)", "(mm", "mm/day"} {
		if weather.CIMISRain(&cimis.MeasurementValue{Value: "1", Unit: unit}).MM != nil {
			t.Errorf("unexpected metric amount for %q", unit)
		}
	}
}

func testSources(t *testing.T) weather.Sources {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Ocp-Apim-Subscription-Key") != "fixture" || r.URL.Query().Get("unitOfMeasure") != "M" {
			t.Error("expected authenticated metric request")
		}
		switch r.URL.Path {
		case "/StationWeb/GetDataByStationNumber":
			if r.URL.Query().Get("stationNbrs") != "263" {
				t.Error("wrong station")
			}
			fmt.Fprint(w, `{"Data":{"Providers":[{"Records":[
            {"Date":"2026-12-14","Station":"263","DayPrecip":{"Value":"0","Unit":"(mm)"},"DayAsceEto":{"Value":"2.3","Unit":"(mm)"}},
            {"Date":"2026-12-15","Station":"263","DayPrecip":{"Value":"1.4","Qc":"H"},"DayAsceEto":{"Value":"","Qc":"M"}}
            ]}]}}`)
		case "/SpatialWeb/GetDataBySpatialCoordinates":
			if !strings.Contains(r.URL.Query().Get("coordinates"), "41.894") {
				t.Error("wrong spatial query")
			}
			fmt.Fprint(w, `{"Data":{"Providers":[{"Records":[
            {"Date":"2026-12-14","DayAsceEto":{"Value":"3.2"}},
            {"Date":"2026-12-15","DayAsceEto":{"Value":"2.7"}}
            ]}]}}`)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	s := weather.NewSources("fixture")
	s.CIMIS.SetBaseURL(srv.URL)
	s.Gauge = func(id string, start, end time.Time) (map[string]cdec.GaugeDay, error) {
		if id != "DR2" || start.Day() != 14 || end.Day() != 16 {
			t.Errorf("wrong gauge query %s %s %s", id, start, end)
		}
		return map[string]cdec.GaugeDay{
			"2026-12-14": {MM: 9}, "2026-12-15": {MM: 3.1}, "2026-12-16": {MM: 4.572},
		}, nil
	}
	s.NOAA = func(id string, start, end time.Time) ([]noaa.Record, error) {
		return []noaa.Record{{Station: id, Date: "2026-12-14", Precipitation: "0.0", Attributes: "T,,N"}, {Station: id, Date: "2026-12-16", Precipitation: "8.1", Attributes: ",,N"}}, nil
	}
	return s
}

func TestFullRangeSelection(t *testing.T) {
	s := testSources(t)
	first := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	r, err := s.Daily(weather.DefaultCatalog()[0], weather.Precipitation, first, first.AddDate(0, 0, 2), true)
	if err != nil || r.Covered != 3 || r.TotalMM == nil || *r.TotalMM != 7.672 {
		t.Fatalf("unexpected report %+v, %v", r, err)
	}
	if r.Days[0].Selected.Station.Provider != weather.CIMIS || *r.Days[0].Selected.MM != 0 {
		t.Fatal("overwrote dry day")
	}
	if o := r.Days[0].Observations[2]; o.QC != "trace" || o.MM != nil || o.Boundary != weather.ObserverDay {
		t.Fatalf("lost trace: %+v", o)
	}
	if o := r.Days[1].Observations[0]; o.QC != "H" || *o.MM != 1.4 {
		t.Fatalf("lost partial: %+v", o)
	}
	for _, d := range r.Days[1:] {
		if d.Selected.Station.ID != "DR2" {
			t.Fatal("CDEC must work for partial and absent dates")
		}
	}
}

func TestOutagesAndMissingTotals(t *testing.T) {
	s := testSources(t)
	first := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	site := weather.DefaultCatalog()[0]
	s.Gauge = func(string, time.Time, time.Time) (map[string]cdec.GaugeDay, error) {
		return nil, errors.New("offline")
	}
	r, err := s.Daily(site, weather.Precipitation, first, first.AddDate(0, 0, 2), true)
	if err != nil || r.TotalMM != nil || len(r.Warnings) != 1 || r.Covered != 1 || r.Days[2].Selected != nil {
		t.Fatalf("NOAA filled a PST gap or missing was counted: %+v %v", r, err)
	}
	s.CIMIS = nil
	if _, err := s.Daily(site, weather.Precipitation, first, first, false); err == nil {
		t.Fatal("all providers failed")
	}
	if _, err := s.Daily(site, weather.ReferenceET, first, first, false); err == nil {
		t.Fatal("missing CIMIS key")
	}
}

func TestSpatialET(t *testing.T) {
	s := testSources(t)
	first := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	r, err := s.Daily(weather.DefaultCatalog()[0], weather.ReferenceET, first, first.AddDate(0, 0, 1), true)
	if err != nil || r.TotalMM == nil || *r.TotalMM != 5 || r.Days[0].Selected.Station.Provider != weather.CIMIS || r.Days[1].Selected.Kind != "modeled" {
		t.Fatalf("unexpected ET: %+v %v", r, err)
	}
}

func TestCatalog(t *testing.T) {
	data, _ := json.Marshal(weather.DefaultCatalog())
	catalog, err := weather.ReadCatalog(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	m := catalog.Nearby(41.894592, -124.165043)
	if len(m) != 3 || m[0].ID != "263" || m[1].ID != "DR2" || m[1].Miles < 1.3 || m[1].Miles > 1.33 {
		t.Fatalf("stations: %+v", m)
	}
	for _, bad := range []string{"[]", string(data) + "[]", strings.Replace(string(data), "DR2", "DR2,ABC", 1), strings.Replace(string(data), "-124.165043", "190", 1)} {
		if _, err := weather.ReadCatalog(strings.NewReader(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}
