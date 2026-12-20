package cimis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestParseCIMISDate(t *testing.T) {
	tests := []struct {
		input   string
		wantErr bool
		want    time.Time
	}{
		{"2024-01-15", false, time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC)},
		{"2023-12-31", false, time.Date(2023, 12, 31, 0, 0, 0, 0, time.UTC)},
		{"2024-02-29", false, time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC)}, // leap year
		{"01/15/2024", false, time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC)}, // legacy CLI input
		{"", true, time.Time{}},
		{"not-a-date", true, time.Time{}},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ParseCIMISDate(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseCIMISDate(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
				return
			}
			if !tt.wantErr && !got.Equal(tt.want) {
				t.Errorf("ParseCIMISDate(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestFormatCIMISDate(t *testing.T) {
	tests := []struct {
		input time.Time
		want  string
	}{
		{time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC), "2024-01-15"},
		{time.Date(2023, 12, 31, 0, 0, 0, 0, time.UTC), "2023-12-31"},
		{time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), "2024-02-29"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			got := FormatCIMISDate(tt.input)
			if got != tt.want {
				t.Errorf("FormatCIMISDate(%v) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestFormatCIMISDateRoundTrip(t *testing.T) {
	original := time.Date(2024, 6, 15, 0, 0, 0, 0, time.UTC)
	formatted := FormatCIMISDate(original)
	parsed, err := ParseCIMISDate(formatted)
	if err != nil {
		t.Fatalf("round-trip failed: %v", err)
	}
	if !parsed.Equal(original) {
		t.Errorf("round-trip: got %v, want %v", parsed, original)
	}
}

func TestNormalizeCIMISDate(t *testing.T) {
	tests := map[string]string{
		"2024-06-15": "2024-06-15",
		"06/15/2024": "2024-06-15",
		"bad-date":   "bad-date",
	}

	for input, want := range tests {
		if got := NormalizeCIMISDate(input); got != want {
			t.Errorf("NormalizeCIMISDate(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestBuildCIMISURLValidation(t *testing.T) {
	if _, err := buildCIMISURL("://bad-url", "/StationWeb/GetAllStations", nil); err == nil {
		t.Fatal("expected parse error for malformed base URL")
	}

	if _, err := buildCIMISURL("et.water.ca.gov", "/StationWeb/GetAllStations", nil); err == nil {
		t.Fatal("expected error for base URL without scheme and host")
	}

	got, err := buildCIMISURL("https://example.test/base/", "/StationWeb/GetAllStations", nil)
	if err != nil {
		t.Fatalf("buildCIMISURL() error = %v", err)
	}
	if got != "https://example.test/base/StationWeb/GetAllStations" {
		t.Errorf("buildCIMISURL() = %q", got)
	}
}

func TestNewCIMISRequestWithoutAppKey(t *testing.T) {
	req, requestURL, err := NewRequest(t.Context(), "https://example.test", "/StationWeb/GetAllStations", nil, "")
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	if requestURL != "https://example.test/StationWeb/GetAllStations" {
		t.Fatalf("requestURL = %q", requestURL)
	}
	if got := req.Header.Get(SubscriptionKeyHeader); got != "" {
		t.Fatalf("%s = %q, want empty", SubscriptionKeyHeader, got)
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Fatalf("Accept = %q, want application/json", got)
	}
}

func TestNewCIMISRequestWithAppKey(t *testing.T) {
	req, requestURL, err := NewRequest(t.Context(), "https://example.test", "/StationWeb/GetAllStations", nil, "test-key")
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	if requestURL != "https://example.test/StationWeb/GetAllStations" {
		t.Fatalf("requestURL = %q", requestURL)
	}
	if got := req.Header.Get(SubscriptionKeyHeader); got != "test-key" {
		t.Fatalf("%s = %q, want test-key", SubscriptionKeyHeader, got)
	}
}

func TestNewCIMISRequestConstructorError(t *testing.T) {
	original := newHTTPRequest
	t.Cleanup(func() {
		newHTTPRequest = original
	})
	newHTTPRequest = func(context.Context, string, string, io.Reader) (*http.Request, error) {
		return nil, errors.New("request failed")
	}

	if _, _, err := NewRequest(t.Context(), "https://example.test", "/StationWeb/GetAllStations", nil, "test-key"); err == nil {
		t.Fatal("expected request constructor error")
	}
}

func TestFetchDailyDataHTTP(t *testing.T) {
	response := APIResponse{}
	response.Data.Providers = []Provider{
		{
			Name: "CIMIS",
			Records: []*DailyDataRecord{
				{
					Date:         "2024-06-15",
					Station:      "2",
					DayAirTmpAvg: &MeasurementValue{Value: "25.0", Qc: " ", Unit: "(C)"},
				},
				{
					Date:         "2024-06-16",
					Station:      "2",
					DayAirTmpAvg: &MeasurementValue{Value: "26.0", Qc: " ", Unit: "(C)"},
				},
			},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/StationWeb/GetDataByStationNumber" {
			t.Errorf("path = %q, want /StationWeb/GetDataByStationNumber", r.URL.Path)
		}
		if got := r.Header.Get(SubscriptionKeyHeader); got != "test-key" {
			t.Errorf("%s = %q, want test-key", SubscriptionKeyHeader, got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q, want application/json", got)
		}

		// Verify expected query params
		q := r.URL.Query()
		if q.Get("stationNbrs") != "2" {
			t.Errorf("stationNbrs = %q, want 2", q.Get("stationNbrs"))
		}
		if q.Get("startDate") != "2024-06-15" {
			t.Errorf("startDate = %q, want 2024-06-15", q.Get("startDate"))
		}
		if q.Get("endDate") != "2024-06-16" {
			t.Errorf("endDate = %q, want 2024-06-16", q.Get("endDate"))
		}
		if q.Get("isHourly") != "false" {
			t.Errorf("isHourly = %q, want false", q.Get("isHourly"))
		}
		if q.Get("unitOfMeasure") != "M" {
			t.Errorf("unitOfMeasure = %q, want M", q.Get("unitOfMeasure"))
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.baseURL = server.URL

	records, err := client.FetchDailyData(2, "06/15/2024", "06/16/2024")
	if err != nil {
		t.Fatalf("FetchDailyData() error = %v", err)
	}

	if len(records) != 2 {
		t.Fatalf("got %d records, want 2", len(records))
	}

	if records[0].Date != "2024-06-15" {
		t.Errorf("record[0].Date = %q, want 2024-06-15", records[0].Date)
	}
}

func TestFetchDailyDataHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, "Internal Server Error")
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.baseURL = server.URL

	_, err := client.FetchDailyData(2, "06/15/2024", "06/16/2024")
	if err == nil {
		t.Fatal("expected error for 500 response")
	}
}

func TestFetchDailyDataHTTPErrorIncludesEndpointAndResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/StationWeb/GetDataByStationNumber" {
			t.Errorf("path = %q, want /StationWeb/GetDataByStationNumber", r.URL.Path)
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = fmt.Fprint(w, "request rate limited")
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)
	_, err := client.FetchDailyData(2, "2024-06-15", "2024-06-16")
	if err == nil {
		t.Fatal("FetchDailyData() error = nil, want HTTP status error")
	}
	for _, want := range []string{"429", "/StationWeb/GetDataByStationNumber", "request rate limited"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("FetchDailyData() error = %q, want it to contain %q", err, want)
		}
	}
}

func TestGetJSONRequestAndTransportErrors(t *testing.T) {
	t.Run("request build error", func(t *testing.T) {
		client := NewClient("test-key")
		client.SetBaseURL("://bad-url")

		var target StationsResponse
		if err := client.getJSON(allStationsPath, nil, &target); err == nil {
			t.Fatal("expected request build error")
		}
	})

	t.Run("transport error", func(t *testing.T) {
		client := NewClient("test-key")
		client.SetHTTPClient(&http.Client{
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("network down")
			}),
		})

		var target StationsResponse
		if err := client.getJSON(allStationsPath, nil, &target); err == nil {
			t.Fatal("expected transport error")
		}
	})
}

func TestAPIErrorHints(t *testing.T) {
	tests := []struct {
		status int
		want   string
	}{
		{http.StatusForbidden, "CIMIS_APP_KEY"},
		{http.StatusTooManyRequests, "rate limited"},
		{http.StatusBadGateway, "retry later"},
	}

	for _, tt := range tests {
		err := ResponseError(tt.status, "https://example.test", []byte("body"))
		if err == nil {
			t.Fatal("ResponseError returned nil")
		}
		if !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("ResponseError(%d) = %q, want to contain %q", tt.status, err.Error(), tt.want)
		}
	}
}

func TestFetchDailyDataMalformedJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{invalid json`)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.baseURL = server.URL

	_, err := client.FetchDailyData(2, "06/15/2024", "06/16/2024")
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}

func TestFetchDailyDataEmptyProviders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"Data":{"Providers":[]}}`)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.baseURL = server.URL

	records, err := client.FetchDailyData(2, "06/15/2024", "06/16/2024")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(records) != 0 {
		t.Errorf("got %d records, want 0", len(records))
	}
}

func TestFetchHourlyDataHTTP(t *testing.T) {
	response := HourlyAPIResponse{}
	response.Data.Providers = []HourlyProvider{
		{
			Name: "CIMIS",
			Records: []*HourlyDataRecord{
				{Date: "2024-06-15", Hour: "14:00", HlyAirTmp: &MeasurementValue{Value: "28.0", Qc: " "}},
			},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/StationWeb/GetDataByStationNumber" {
			t.Errorf("path = %q, want /StationWeb/GetDataByStationNumber", r.URL.Path)
		}
		if got := r.Header.Get(SubscriptionKeyHeader); got != "test-key" {
			t.Errorf("%s = %q, want test-key", SubscriptionKeyHeader, got)
		}
		if got := r.URL.Query().Get("isHourly"); got != "true" {
			t.Errorf("isHourly = %q, want true", got)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.baseURL = server.URL

	records, err := client.FetchHourlyData(2, "06/15/2024", "06/15/2024")
	if err != nil {
		t.Fatalf("FetchHourlyData() error = %v", err)
	}

	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
	if records[0].Hour != "14:00" {
		t.Errorf("Hour = %q, want 14:00", records[0].Hour)
	}
}

func TestDataEndpointHTTPErrorBranches(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusBadGateway)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	tests := []struct {
		name string
		call func() error
	}{
		{"FetchHourlyData", func() error {
			_, err := client.FetchHourlyData(2, "2024-06-15", "2024-06-16")
			return err
		}},
		{"FetchHourlyDataByStationZipCodes", func() error {
			_, err := client.FetchHourlyDataByStationZipCodes([]string{"93624"}, "2024-06-15", "2024-06-16")
			return err
		}},
		{"FetchDailyDataBySpatialZipCodes", func() error {
			_, err := client.FetchDailyDataBySpatialZipCodes([]string{"95974"}, "2024-06-15", "2024-06-16")
			return err
		}},
		{"FetchDailyDataBySpatialCoordinates", func() error {
			_, err := client.FetchDailyDataBySpatialCoordinates([]Coordinate{{Lat: 34.99, Lng: -118.34}}, "2024-06-15", "2024-06-16")
			return err
		}},
		{"FetchDailyDataBySpatialAddresses", func() error {
			_, err := client.FetchDailyDataBySpatialAddresses([]SpatialAddress{{Name: "Capitol", Address: "Sacramento, CA"}}, "2024-06-15", "2024-06-16")
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); err == nil {
				t.Fatal("expected endpoint error")
			}
		})
	}
}

func TestFetchDailyDataByStationZipCodesHTTP(t *testing.T) {
	response := APIResponse{}
	response.Data.Providers = []Provider{
		{
			Name: "CIMIS",
			Records: []*DailyDataRecord{
				{Date: "2024-06-15", ZipCodes: "93624", DayAsceEto: &MeasurementValue{Value: "5.0", Qc: " "}},
			},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/StationWeb/GetDataByStationZipCodes" {
			t.Errorf("path = %q, want /StationWeb/GetDataByStationZipCodes", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("zipCodes") != "93624,94503" {
			t.Errorf("zipCodes = %q, want 93624,94503", q.Get("zipCodes"))
		}
		if q.Get("isHourly") != "false" {
			t.Errorf("isHourly = %q, want false", q.Get("isHourly"))
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	records, err := client.FetchDailyDataByStationZipCodes([]string{"93624", "94503"}, "2024-06-15", "2024-06-16")
	if err != nil {
		t.Fatalf("FetchDailyDataByStationZipCodes() error = %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
}

func TestFetchHourlyDataByStationZipCodesHTTP(t *testing.T) {
	response := HourlyAPIResponse{}
	response.Data.Providers = []HourlyProvider{
		{
			Name: "CIMIS",
			Records: []*HourlyDataRecord{
				{Date: "2024-06-15", Hour: "0100", ZipCodes: "93624", HlyAirTmp: &MeasurementValue{Value: "28.0", Qc: " "}},
			},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/StationWeb/GetDataByStationZipCodes" {
			t.Errorf("path = %q, want /StationWeb/GetDataByStationZipCodes", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("zipCodes") != "93624" {
			t.Errorf("zipCodes = %q, want 93624", q.Get("zipCodes"))
		}
		if q.Get("isHourly") != "true" {
			t.Errorf("isHourly = %q, want true", q.Get("isHourly"))
		}
		if q.Get("dataItems") != HourlyDataItems {
			t.Errorf("dataItems = %q, want %q", q.Get("dataItems"), HourlyDataItems)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	records, err := client.FetchHourlyDataByStationZipCodes([]string{"93624"}, "2024-06-15", "2024-06-16")
	if err != nil {
		t.Fatalf("FetchHourlyDataByStationZipCodes() error = %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
}

func TestFetchDailyDataBySpatialZipCodesUsesSpatialItems(t *testing.T) {
	response := APIResponse{}
	response.Data.Providers = []Provider{
		{
			Name:    "CIMIS",
			Type:    "spatial",
			Records: []*DailyDataRecord{{Date: "2024-06-15", ZipCodes: "95974"}},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/SpatialWeb/GetDataBySpatialZipCodes" {
			t.Errorf("path = %q, want /SpatialWeb/GetDataBySpatialZipCodes", r.URL.Path)
		}
		if got := r.URL.Query().Get("dataItems"); got != SpatialZipDataItems {
			t.Errorf("dataItems = %q, want %q", got, SpatialZipDataItems)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	records, err := client.FetchDailyDataBySpatialZipCodes([]string{"95974"}, "2024-06-15", "2024-06-16")
	if err != nil {
		t.Fatalf("FetchDailyDataBySpatialZipCodes() error = %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
}

func TestFetchDailyDataBySpatialCoordinatesHTTP(t *testing.T) {
	response := APIResponse{}
	response.Data.Providers = []Provider{
		{
			Name:    "CIMIS",
			Type:    "spatial",
			Records: []*DailyDataRecord{{Date: "2024-06-15", Coordinate: "lat=34.99,lng=-118.34"}},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/SpatialWeb/GetDataBySpatialCoordinates" {
			t.Errorf("path = %q, want /SpatialWeb/GetDataBySpatialCoordinates", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("coordinates") != "lat=34.99,lng=-118.34;lat=36.45,lng=-118.16" {
			t.Errorf("coordinates = %q", q.Get("coordinates"))
		}
		if q.Get("dataItems") != SpatialPointDataItems {
			t.Errorf("dataItems = %q, want %q", q.Get("dataItems"), SpatialPointDataItems)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	records, err := client.FetchDailyDataBySpatialCoordinates(
		[]Coordinate{{Lat: 34.99, Lng: -118.34}, {Lat: 36.45, Lng: -118.16}},
		"2024-06-15",
		"2024-06-16",
	)
	if err != nil {
		t.Fatalf("FetchDailyDataBySpatialCoordinates() error = %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
}

func TestFetchDailyDataByGeoStationZipCodesHTTP(t *testing.T) {
	response := APIResponse{}
	response.Data.Providers = []Provider{
		{Name: "CIMIS", Type: "spatial", Records: []*DailyDataRecord{{Date: "2024-06-15", ZipCodes: "94503"}}},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/GeoStationWeb/GetDataByGeoStationZipCodes" {
			t.Errorf("path = %q, want /GeoStationWeb/GetDataByGeoStationZipCodes", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("zipCodes") != "94503,95667" {
			t.Errorf("zipCodes = %q, want 94503,95667", q.Get("zipCodes"))
		}
		if q.Get("prefer") != "SCS" {
			t.Errorf("prefer = %q, want SCS", q.Get("prefer"))
		}
		if q.Get("dataItems") != SpatialZipDataItems {
			t.Errorf("dataItems = %q, want %q", q.Get("dataItems"), SpatialZipDataItems)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	records, err := client.FetchDailyDataByGeoStationZipCodes([]string{"94503", "95667"}, "2024-06-15", "2024-06-16", "SCS")
	if err != nil {
		t.Fatalf("FetchDailyDataByGeoStationZipCodes() error = %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
}

func TestFetchDailyDataBySpatialAddressesHTTP(t *testing.T) {
	response := APIResponse{}
	response.Data.Providers = []Provider{
		{Name: "CIMIS", Type: "spatial", Records: []*DailyDataRecord{{Date: "2024-06-15", Address: "1315 10th Street Sacramento, CA"}}},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/SpatialWeb/GetDataByAddresses" {
			t.Errorf("path = %q, want /SpatialWeb/GetDataByAddresses", r.URL.Path)
		}
		q := r.URL.Query()
		wantAddresses := "addr-name=State Capitol,addr=1315 10th Street Sacramento, CA;addr-name=Theatre,addr=6925 Hollywood Boulevard, Los Angeles, CA"
		if q.Get("addresses") != wantAddresses {
			t.Errorf("addresses = %q, want %q", q.Get("addresses"), wantAddresses)
		}
		if q.Get("dataItems") != SpatialPointDataItems {
			t.Errorf("dataItems = %q, want %q", q.Get("dataItems"), SpatialPointDataItems)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	records, err := client.FetchDailyDataBySpatialAddresses(
		[]SpatialAddress{
			{Name: "State Capitol", Address: "1315 10th Street Sacramento, CA"},
			{Name: "Theatre", Address: "6925 Hollywood Boulevard, Los Angeles, CA"},
		},
		"2024-06-15",
		"2024-06-16",
	)
	if err != nil {
		t.Fatalf("FetchDailyDataBySpatialAddresses() error = %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
}

func TestFetchAllStationsHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/StationWeb/GetAllStations" {
			t.Errorf("path = %q, want /StationWeb/GetAllStations", r.URL.Path)
		}
		if got := r.Header.Get(SubscriptionKeyHeader); got != "test-key" {
			t.Errorf("%s = %q, want test-key", SubscriptionKeyHeader, got)
		}

		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"Stations":[{"StationNbr":"2","Name":"FivePoints","ZipCodes":["93624"]}]}`)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	stations, err := client.FetchAllStations()
	if err != nil {
		t.Fatalf("FetchAllStations() error = %v", err)
	}
	if len(stations) != 1 {
		t.Fatalf("got %d stations, want 1", len(stations))
	}
	if stations[0].StationNbr != "2" {
		t.Errorf("StationNbr = %q, want 2", stations[0].StationNbr)
	}
}

func TestStationMetadataEndpointsHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/StationWeb/GetStationByStationNumber":
			if r.URL.Query().Get("stationNbr") != "2" {
				t.Errorf("stationNbr = %q, want 2", r.URL.Query().Get("stationNbr"))
			}
			fmt.Fprint(w, `{"Stations":[{"StationNbr":"2","Name":"FivePoints"}]}`)
		case "/StationWeb/GetAllStationsZipCodes":
			fmt.Fprint(w, `{"ZipCodes":[{"StationNbr":2,"ZipCode":"93624","IsActive":"True"}]}`)
		case "/StationWeb/GetStationZipCodeInfoByZipCode":
			if r.URL.Query().Get("zipCode") != "93624" {
				t.Errorf("zipCode = %q, want 93624", r.URL.Query().Get("zipCode"))
			}
			fmt.Fprint(w, `{"ZipCodes":[{"StationNbr":2,"ZipCode":"93624","IsActive":"True"}]}`)
		case "/SpatialWeb/GetAllSpatialZipCodes":
			fmt.Fprint(w, `{"ZipCodes":[{"ZipCode":"95974","IsActive":"True"}]}`)
		case "/SpatialWeb/GetSpatialZipCodeInfoByZipCode":
			if r.URL.Query().Get("zipCode") != "95974" {
				t.Errorf("zipCode = %q, want 95974", r.URL.Query().Get("zipCode"))
			}
			fmt.Fprint(w, `{"ZipCodes":[{"ZipCode":"95974","IsActive":"True"}]}`)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	stations, err := client.FetchStation(2)
	if err != nil {
		t.Fatalf("FetchStation() error = %v", err)
	}
	if len(stations) != 1 || stations[0].StationNbr != "2" {
		t.Fatalf("FetchStation() = %+v", stations)
	}

	stationZips, err := client.FetchAllStationZipCodes()
	if err != nil {
		t.Fatalf("FetchAllStationZipCodes() error = %v", err)
	}
	if len(stationZips) != 1 || stationZips[0].StationNbr != 2 {
		t.Fatalf("FetchAllStationZipCodes() = %+v", stationZips)
	}

	stationZip, err := client.FetchStationZipCodeInfo("93624")
	if err != nil {
		t.Fatalf("FetchStationZipCodeInfo() error = %v", err)
	}
	if len(stationZip) != 1 || stationZip[0].ZipCode != "93624" {
		t.Fatalf("FetchStationZipCodeInfo() = %+v", stationZip)
	}

	spatialZips, err := client.FetchAllSpatialZipCodes()
	if err != nil {
		t.Fatalf("FetchAllSpatialZipCodes() error = %v", err)
	}
	if len(spatialZips) != 1 || spatialZips[0].ZipCode != "95974" {
		t.Fatalf("FetchAllSpatialZipCodes() = %+v", spatialZips)
	}

	spatialZip, err := client.FetchSpatialZipCodeInfo("95974")
	if err != nil {
		t.Fatalf("FetchSpatialZipCodeInfo() error = %v", err)
	}
	if len(spatialZip) != 1 || spatialZip[0].ZipCode != "95974" {
		t.Fatalf("FetchSpatialZipCodeInfo() = %+v", spatialZip)
	}
}

func TestStationMetadataEndpointsHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}))
	defer server.Close()

	client := NewClient("test-key")
	client.SetBaseURL(server.URL)

	tests := []struct {
		name string
		call func() error
	}{
		{"FetchAllStations", func() error {
			_, err := client.FetchAllStations()
			return err
		}},
		{"FetchStation", func() error {
			_, err := client.FetchStation(2)
			return err
		}},
		{"FetchAllStationZipCodes", func() error {
			_, err := client.FetchAllStationZipCodes()
			return err
		}},
		{"FetchStationZipCodeInfo", func() error {
			_, err := client.FetchStationZipCodeInfo("93624")
			return err
		}},
		{"FetchAllSpatialZipCodes", func() error {
			_, err := client.FetchAllSpatialZipCodes()
			return err
		}},
		{"FetchSpatialZipCodeInfo", func() error {
			_, err := client.FetchSpatialZipCodeInfo("95974")
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestSetHTTPClient(t *testing.T) {
	client := NewClient("test-key")
	custom := &http.Client{}
	client.SetHTTPClient(custom)
	if client.httpClient != custom {
		t.Fatal("SetHTTPClient did not replace client")
	}
}
