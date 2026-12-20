package noaa

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMetricDailyRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("stations") != "US1CADN0006" || q.Get("dataTypes") != "PRCP" || q.Get("units") != "metric" || q.Get("includeAttributes") != "true" || q.Get("startDate") != "2026-11-21" || q.Get("endDate") != "2026-11-22" {
			t.Errorf("invalid query %v", q)
		}
		fmt.Fprint(w, `[{"DATE":"2026-11-21","STATION":"US1CADN0006","PRCP":"0.0","PRCP_ATTRIBUTES":"T,,N"}]`)
	}))
	defer srv.Close()
	start := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	rows, err := fetch(srv.URL, "US1CADN0006", start, start.AddDate(0, 0, 1))
	if err != nil || len(rows) != 1 || rows[0].Attributes != "T,,N" || rows[0].Precipitation != "0.0" {
		t.Fatal(rows, err)
	}
}
