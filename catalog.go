// Package weather combines agricultural station observations without depending
// on a CLI, database or binary storage layout. Dates are civil day labels.
package weather

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	CIMIS   = "CIMIS"
	CDEC    = "CDEC"
	NOAA    = "NOAA"
	Spatial = "Spatial CIMIS"
)

type Station struct {
	Provider  string  `json:"provider"`
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type Site struct {
	Name      string    `json:"name"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Stations  []Station `json:"stations"`
}

type Catalog []Site

//go:embed sites.json
var defaultSites string

// DefaultCatalog returns a fresh copy so callers may customize station pairings.
func DefaultCatalog() Catalog {
	catalog, err := ReadCatalog(strings.NewReader(defaultSites))
	if err != nil {
		panic("invalid embedded station catalog: " + err.Error())
	}
	return catalog
}

var gaugeID = regexp.MustCompile("^[A-Z0-9]{3}$")
var noaaID = regexp.MustCompile("^[A-Z0-9]{11}$")

func ValidPoint(lat, lon float64) bool {
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

// ReadCatalog accepts one station per network at a site. The same station
// can be used by several sites, but its coordinates must agree.
func ReadCatalog(r io.Reader) (Catalog, error) {
	var sites Catalog
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sites); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF || len(sites) == 0 {
		return nil, fmt.Errorf("expected one nonempty site array")
	}
	names := map[string]bool{}
	stations := map[string]Station{}
	for _, site := range sites {
		if strings.TrimSpace(site.Name) == "" || names[site.Name] || !ValidPoint(site.Latitude, site.Longitude) || len(site.Stations) == 0 {
			return nil, fmt.Errorf("invalid or duplicate site %q", site.Name)
		}
		names[site.Name] = true
		seen := map[string]bool{}
		for _, s := range site.Stations {
			number, err := strconv.ParseUint(s.ID, 10, 16)
			valid := s.Provider == CIMIS && err == nil && number > 0 || s.Provider == CDEC && gaugeID.MatchString(s.ID) || s.Provider == NOAA && noaaID.MatchString(s.ID)
			if !valid || seen[s.Provider] || s.Name == "" || !ValidPoint(s.Latitude, s.Longitude) {
				return nil, fmt.Errorf("invalid or duplicate station for %s: %s %s", site.Name, s.Provider, s.ID)
			}
			key := s.Provider + ":" + s.ID
			if other, ok := stations[key]; ok && other != s {
				return nil, fmt.Errorf("conflicting metadata for %s", key)
			}
			stations[key] = s
			seen[s.Provider] = true
		}
	}
	return sites, nil
}

func (c Catalog) Lookup(name string) (Site, error) {
	for _, site := range c {
		if site.Name == name {
			return site, nil
		}
	}
	return Site{}, fmt.Errorf("unknown location %q (see stations list)", name)
}

func (s Site) Station(provider string) (Station, bool) {
	for _, st := range s.Stations {
		if st.Provider == provider {
			return st, true
		}
	}
	return Station{}, false
}

func (c Catalog) RainGauge(station uint16, option string) (string, error) {
	switch id := strings.ToUpper(strings.TrimSpace(option)); id {
	case "", "AUTO":
		for _, site := range c {
			st, ok := site.Station(CIMIS)
			if ok && st.ID == strconv.Itoa(int(station)) {
				if gauge, found := site.Station(CDEC); found {
					return gauge.ID, nil
				}
			}
		}
		return "", nil
	case "OFF":
		return "", nil
	default:
		if !gaugeID.MatchString(id) {
			return "", fmt.Errorf("cdec-station must be auto, off or a three-character CDEC station ID")
		}
		return id, nil
	}
}

type Match struct {
	Station
	Miles float64 `json:"miles"`
}

func (c Catalog) Nearby(lat, lon float64) []Match {
	const rad = math.Pi / 180
	var matches []Match
	seen := map[Station]bool{}
	for _, site := range c {
		for _, st := range site.Stations {
			if seen[st] {
				continue
			}
			seen[st] = true
			dlat := math.Sin((st.Latitude - lat) * rad / 2)
			dlon := math.Sin((st.Longitude - lon) * rad / 2)
			h := dlat*dlat + math.Cos(lat*rad)*math.Cos(st.Latitude*rad)*dlon*dlon
			matches = append(matches, Match{st, 2 * 3958.8 * math.Asin(math.Sqrt(min(1, h)))})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].Miles < matches[j].Miles })
	return matches
}
