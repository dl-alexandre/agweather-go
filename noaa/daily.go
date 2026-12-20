// Package noaa reads daily GHCN precipitation from NOAA's NCEI data service.
package noaa

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Record struct {
	Station       string `json:"STATION"`
	Date          string `json:"DATE"`
	Precipitation string `json:"PRCP"`
	Attributes    string `json:"PRCP_ATTRIBUTES"`
}

// FetchDaily requests millimeters. Preserve the measurement, quality, source
// and observation time fields, including trace and multi-day flags.
func FetchDaily(id string, start, end time.Time) ([]Record, error) {
	return fetch("https://www.ncei.noaa.gov/access/services/data/v1", id, start, end)
}

func fetch(endpoint, id string, start, end time.Time) ([]Record, error) {
	params := url.Values{
		"dataset": {"daily-summaries"}, "stations": {id}, "dataTypes": {"PRCP"},
		"startDate": {start.Format(time.DateOnly)}, "endDate": {end.Format(time.DateOnly)},
		"includeAttributes": {"true"}, "units": {"metric"}, "format": {"json"},
	}
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(endpoint + "?" + params.Encode())
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("NCEI HTTP %s", resp.Status)
	}
	var records []Record
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&records); err != nil {
		return nil, err
	}
	return records, nil
}
