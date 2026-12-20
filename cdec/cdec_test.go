package cdec

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestGaugeRain(t *testing.T) {
	day := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, wantFlag string
		wantMM         float64
	}{
		{"rain", "", 5.842}, {"dry", "", 0}, {"reset", "reset", 0}, {"gap", "missing", 0},
		{"no end", "missing", 0}, {"bad", "missing", 0}, {"flag", "B", 0}, {"duplicate", "duplicate", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			b.WriteString("STATION_ID,DURATION,SENSOR_NUMBER,SENSOR_TYPE,DATE TIME,OBS DATE,VALUE,DATA_FLAG,UNITS\r\n")
			for h := 0; h <= 24; h++ {
				ts := day.Add(time.Duration(h) * time.Hour).Format("20060102 1504")
				value, flag := "20.21", " "
				if h == 24 && tc.name != "dry" {
					value = "20.44"
				}
				if h == 24 && tc.name == "no end" {
					break
				}
				if h == 2 {
					switch tc.name {
					case "gap":
						continue
					case "bad":
						value = "---"
					case "flag":
						flag = "B"
					case "reset":
						value = "0.01"
					}
				}
				line := fmt.Sprintf("DR2,H,16,RAINTIP,%s,%s,%s,%s,INCHES\r\n", ts, ts, value, flag)
				b.WriteString(line)
				if h == 2 && tc.name == "duplicate" {
					b.WriteString(line)
				}
			}
			days, err := parseGaugeRain(strings.NewReader(b.String()), "DR2", day, day)
			if err != nil {
				t.Fatal(err)
			}
			if got, ok := days["2026-12-15"]; !ok || got.Flag != tc.wantFlag || got.MM != tc.wantMM {
				t.Fatalf("unexpected result: %+v", days)
			}
			if _, err := parseGaugeRain(strings.NewReader(b.String()), "XYZ", day, day); err == nil {
				t.Fatal("accepted the wrong gauge")
			}
		})
	}
}
