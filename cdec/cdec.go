package cdec

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const cdecCSV = "https://cdec.water.ca.gov/dynamicapp/req/CSVDataServlet"

type GaugeDay struct {
	MM   float64
	Flag string
}

// FetchGaugeRain retrieves hourly cumulative RAINTIP readings. Dates label
// Pacific standard days, without applying the host timezone or daylight saving.
// The last day's total requires the following midnight.
func FetchGaugeRain(station string, start, end time.Time) (map[string]GaugeDay, error) {
	params := url.Values{
		"Stations": {station}, "SensorNums": {"16"}, "dur_code": {"H"},
		"Start": {start.Format(time.DateOnly)}, "End": {end.AddDate(0, 0, 1).Format(time.DateOnly)},
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(cdecCSV + "?" + params.Encode())
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CDEC HTTP %s", resp.Status)
	}
	return parseGaugeRain(io.LimitReader(resp.Body, 4<<20), station, start, end)
}

func parseGaugeRain(r io.Reader, station string, start, end time.Time) (map[string]GaugeDay, error) {
	reader := csv.NewReader(r)
	header, err := reader.Read()
	if err != nil || len(header) != 9 || strings.Join(header, ",") != "STATION_ID,DURATION,SENSOR_NUMBER,SENSOR_TYPE,DATE TIME,OBS DATE,VALUE,DATA_FLAG,UNITS" {
		return nil, fmt.Errorf("unexpected CDEC rain CSV header")
	}
	type reading struct {
		inches float64
		flag   string
	}
	hours := make(map[time.Time]reading)
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if row[0] != station || row[1] != "H" || row[2] != "16" || row[3] != "RAINTIP" || row[8] != "INCHES" {
			return nil, fmt.Errorf("unexpected CDEC station, sensor or units for %s", station)
		}
		ts, err := time.Parse("20060102 1504", row[4])
		if err != nil || ts.Minute() != 0 {
			return nil, fmt.Errorf("invalid CDEC hour %q", row[4])
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(row[6]), 64)
		flag := strings.TrimSpace(row[7])
		if _, duplicate := hours[ts]; duplicate {
			flag = "duplicate"
		} else if flag == "" && (err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0)) {
			flag = "missing"
		}
		hours[ts] = reading{v, flag}
	}
	days := make(map[string]GaugeDay)
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		var result GaugeDay
		var last float64
		// Check every step, including resets that could be hidden by later rain.
		for h := 0; h <= 24; h++ {
			value, ok := hours[day.Add(time.Duration(h)*time.Hour)]
			if !ok {
				result.Flag = "missing"
				break
			}
			if value.flag != "" {
				result.Flag = value.flag
				break
			}
			if value.inches < last {
				result.Flag = "reset"
				break
			}
			last = value.inches
		}
		if result.Flag == "" {
			result.MM = math.Round((last-hours[day].inches)*25.4*1000) / 1000
		}
		days[day.Format(time.DateOnly)] = result
	}
	return days, nil
}
