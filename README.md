# agweather-go

Install with `go get github.com/dl-alexandre/agweather-go@v0.1.0`. The package name is `weather`. This package and its provider clients use the standard library and have no dependency on a command, TSDB, SQLite, or a process environment. Callers decide how to load credentials, render reports and persist observations.

```go
package example

import (
    "time"

    "github.com/dl-alexandre/agweather-go"
)

func rainfall(key string, start, end time.Time) (weather.Report, error) {
    site, err := weather.DefaultCatalog().Lookup("smith-river")
    if err != nil {
        return weather.Report{}, err
    }
    return weather.NewSources(key).Daily(site, weather.Precipitation, start, end, true)
}
```

Dates are inclusive calendar labels. The last argument includes NOAA observation days for comparison. An empty key allows CDEC and NOAA to run independently. Check the report warnings, the selected source each day and the number of covered days. The total is present only for full coverage. The raw observations retain the station, units in mm, day boundary, quality information and measurement or estimate type.

- `ReadCatalog` accepts a JSON array like [sites.json](sites.json). `Catalog.Nearby` sorts the configured stations by great-circle distance.
- [`cimis`](cimis) implements CIMIS station and spatial requests. [`cdec`](cdec) checks hourly gauge continuity and converts inches to mm. [`noaa`](noaa) retrieves metric daily precipitation and attributes.
- `CIMISRain` and `Rainfall.WithGauge` support the existing CIMIS storage format. The original CLI keeps its binary adapters in `internal/api`.
- `CalculateIrrigation` accepts reference ET in mm, a crop coefficient and effective rainfall in mm.

Run `go test -race ./...` from this module root. See [agweather-cli](https://github.com/dl-alexandre/agweather-cli) for the command-line application.
