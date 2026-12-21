package redteam

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strings"
)

type Input struct {
	URI  string
	Info string
}

// ParseCSV validates every row before a mutation is attempted. Standard CSV
// quoting supports commas and newlines inside info, including JSON schemas.
func ParseCSV(r io.Reader) ([]Input, error) {
	reader := csv.NewReader(r)
	header, err := reader.Read()
	if err != nil {
		return nil, invalid("CSV requires a uri header")
	}
	columns := map[string]int{}
	for i, name := range header {
		if i == 0 {
			name = strings.TrimPrefix(name, "\ufeff")
		}
		if _, exists := columns[name]; exists || (name != "uri" && name != "info") {
			return nil, invalid("CSV headers must be uri and optionally info, without duplicates")
		}
		columns[name] = i
	}
	uriColumn, ok := columns["uri"]
	if !ok {
		return nil, invalid("CSV requires a uri header")
	}
	inputs := []Input{}
	for row := 2; ; row++ {
		values, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, invalid(fmt.Sprintf("invalid CSV record %d: %v", row, err))
		}
		u, err := ParseURI(values[uriColumn])
		if err != nil {
			return nil, invalid(fmt.Sprintf("invalid CSV record %d: %v", row, err))
		}
		item := Input{URI: u.URI}
		if column, ok := columns["info"]; ok {
			item.Info = values[column]
		}
		inputs = append(inputs, item)
	}
	if len(inputs) == 0 {
		return nil, invalid("CSV must contain at least one asset")
	}
	return inputs, nil
}

type Asset struct {
	URI
	Info      string `json:"info,omitempty"`
	Covered   bool   `json:"covered"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type URISummary struct {
	URI      string `json:"uri"`
	Protocol string `json:"protocol"`
	IsWeb    *bool  `json:"is_web"`
	Covered  bool   `json:"covered"`
}

type ServiceGroup struct {
	Service  string       `json:"service"`
	Protocol string       `json:"protocol"`
	IsWeb    *bool        `json:"is_web"`
	URIs     []URISummary `json:"uris,omitempty"`
}

type HostGroup struct {
	Host     string         `json:"host"`
	Services []ServiceGroup `json:"services"`
}

type Listing struct {
	AssetCount int         `json:"asset_count"`
	Hosts      []HostGroup `json:"hosts"`
}

func Group(assets []Asset, host, service string) Listing {
	result := Listing{Hosts: []HostGroup{}}
	// Assets are sorted by canonical URI in storage. Maps locate groups; sorted
	// keys make output stable independently of insertion or protocol order.
	groups := map[string]map[string]*ServiceGroup{}
	for _, a := range assets {
		if host != "" && host != a.Host || service != "" && service != a.Service {
			continue
		}
		result.AssetCount++
		if groups[a.Host] == nil {
			groups[a.Host] = map[string]*ServiceGroup{}
		}
		// One address can serve several protocols. Keep each protocol and the
		// protocol-unspecified Service separate, including its tri-state is_web.
		key := a.Service + "\x00" + a.Protocol
		g := groups[a.Host][key]
		if g == nil {
			g = &ServiceGroup{Service: a.Service, Protocol: a.Protocol, IsWeb: a.IsWeb}
			groups[a.Host][key] = g
		}
		if a.IsWebAsset() {
			g.URIs = append(g.URIs, URISummary{URI: a.URI.URI, Protocol: a.Protocol, IsWeb: a.IsWeb, Covered: a.Covered})
		}
	}
	hosts := sortedKeys(groups)
	for _, hostname := range hosts {
		h := HostGroup{Host: hostname, Services: []ServiceGroup{}}
		for _, service := range sortedKeys(groups[hostname]) {
			g := groups[hostname][service]
			sort.Slice(g.URIs, func(i, j int) bool { return g.URIs[i].URI < g.URIs[j].URI })
			h.Services = append(h.Services, *g)
		}
		result.Hosts = append(result.Hosts, h)
	}
	return result
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

type Coverage struct {
	Total           int       `json:"total"`
	Covered         int       `json:"covered"`
	Uncovered       int       `json:"uncovered"`
	CoverageRate    float64   `json:"coverage_rate"`
	MinimumRequired int       `json:"minimum_required"`
	MeetsMinimum    bool      `json:"meets_minimum"`
	CoveredAssets   *[]string `json:"covered_assets,omitempty"`
	UncoveredAssets *[]string `json:"uncovered_assets,omitempty"`
}

func CoverageRate(assets []Asset, full bool) Coverage {
	result := Coverage{MinimumRequired: 70}
	covered, uncovered := []string{}, []string{}
	for _, a := range assets {
		if !a.IsWebAsset() {
			continue
		}
		result.Total++
		if a.Covered {
			result.Covered++
			covered = append(covered, a.URI.URI)
		} else {
			result.Uncovered++
			uncovered = append(uncovered, a.URI.URI)
		}
	}
	if result.Total > 0 {
		result.CoverageRate = 100 * float64(result.Covered) / float64(result.Total)
		result.MeetsMinimum = int64(result.Covered)*10 >= int64(result.Total)*7
	}
	if full {
		sort.Strings(covered)
		sort.Strings(uncovered)
		result.CoveredAssets, result.UncoveredAssets = &covered, &uncovered
	}
	return result
}
