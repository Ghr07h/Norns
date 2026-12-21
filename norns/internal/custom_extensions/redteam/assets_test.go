package redteam

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestURICanonicalIdentity(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		web       bool
	}{
		{"EXAMPLE.com:080", "example.com:80", false},
		{"EXAMPLE.com:080/api", "http://example.com:80/api", true},
		{"example.com:80/", "http://example.com:80/", true},
		{"HTTP://EXAMPLE.com.:080", "http://example.com:80/", true},
		{"https://example.com:443/api/", "https://example.com:443/api/", true},
		{"https://example.com:443/api//../%2f", "https://example.com:443/api//../%2F", true},
		{"LDAP://dc.example:389", "ldap://dc.example:389", false},
		{"[2001:0db8::1]:445", "[2001:db8::1]:445", false},
		{"[2001:db8::1]:8080/api", "http://[2001:db8::1]:8080/api", true},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			u, err := ParseURI(tc.raw)
			if err != nil || u.URI != tc.want || u.IsWebAsset() != tc.web {
				t.Fatalf("got %#v, %v", u, err)
			}
			again, err := ParseURI(u.URI)
			if err != nil || !reflect.DeepEqual(again, u) {
				t.Fatalf("canonical URI is not stable: %#v %v", again, err)
			}
		})
	}
	for _, raw := range []string{"", "http://example.com", "example.com:0", "example.com:65536", "http://a:bad/", "http://user:pass@host:80/", "http://host:80/path?a=1", "http://host:80/#x", "ssh://host:22/path", "ldap://dc:389/", "host:80/a b", "http://host:80/%zz", "[fe80::1%25en0]:80", "http://-bad:80/", "a_b:80", "host:80/\\path"} {
		if u, err := ParseURI(raw); err == nil {
			t.Errorf("accepted invalid URI %q: %#v", raw, u)
		}
	}
}

func TestProtocolAndWebClassificationInStorageAndGroups(t *testing.T) {
	ctx := context.Background()
	s := Store{Root: t.TempDir()}
	inputs := []Input{{URI: "http://host:8080/api"}, {URI: "https://host:8080/api"}, {URI: "ldap://host:8080"}, {URI: "host:8080"}}
	if _, err := s.Add(ctx, inputs); err != nil {
		t.Fatal(err)
	}
	assets, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	listing := Group(assets, "", "")
	if len(listing.Hosts) != 1 || len(listing.Hosts[0].Services) != 4 {
		t.Fatalf("protocol groups were merged: %#v", listing)
	}
	for _, service := range listing.Hosts[0].Services {
		switch service.Protocol {
		case "http", "https":
			if service.IsWeb == nil || !*service.IsWeb || len(service.URIs) != 1 || service.URIs[0].Protocol != service.Protocol {
				t.Fatalf("bad Web protocol group: %#v", service)
			}
		case "ldap":
			if service.IsWeb == nil || *service.IsWeb || len(service.URIs) != 0 {
				t.Fatalf("bad non-Web protocol group: %#v", service)
			}
		case "":
			if service.IsWeb != nil || len(service.URIs) != 0 {
				t.Fatalf("unknown service classification: %#v", service)
			}
		default:
			t.Fatalf("unexpected protocol: %s", service.Protocol)
		}
	}
	encoded, _ := json.Marshal(listing)
	if !strings.Contains(string(encoded), `"is_web":null`) || strings.Contains(string(encoded), `"scheme"`) {
		t.Fatalf("unknown protocol must remain explicit: %s", encoded)
	}
	if rate := CoverageRate(assets, true); rate.Total != 2 || len(*rate.UncoveredAssets) != 2 {
		t.Fatalf("non-Web/unknown counted as Web: %#v", rate)
	}
	// Classification uses the independent field, never a protocol fallback.
	for i := range assets {
		assets[i].IsWeb = nil
	}
	if rate := CoverageRate(assets, false); rate.Total != 0 {
		t.Fatalf("unknown assets counted by their protocol: %#v", rate)
	}
	db, err := s.open(false, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var protocol string
	var web sql.NullBool
	if err := db.QueryRow("SELECT protocol,is_web FROM assets WHERE uri='host:8080'").Scan(&protocol, &web); err != nil || protocol != "" || web.Valid {
		t.Fatalf("unknown must be stored as NULL: %q %#v %v", protocol, web, err)
	}
}

func TestCSVQuotedInfoAndValidation(t *testing.T) {
	inputs, err := ParseCSV(strings.NewReader("\ufeffuri,info\r\nexample.com:80/api,\"schema: a,b\nHeader: X-Test\"\r\nssh://host:22,\r\n"))
	if err != nil || len(inputs) != 2 || inputs[0].URI != "http://example.com:80/api" || inputs[0].Info != "schema: a,b\nHeader: X-Test" {
		t.Fatalf("CSV: %#v %v", inputs, err)
	}
	for _, raw := range []string{"", "info\ntext\n", "uri,uri\na:80,a:80\n", "uri,other\na:80,x\n", "uri\n", "uri\nhttp://valid:80/\ninvalid\n", "uri,info\na:80\n"} {
		if _, err := ParseCSV(strings.NewReader(raw)); err == nil {
			t.Errorf("accepted invalid CSV %q", raw)
		}
	}
}

func TestStoreAppendDeduplicateAndCoverage(t *testing.T) {
	ctx := context.Background()
	s := Store{Root: t.TempDir()}
	result, err := s.Add(ctx, []Input{{"HOST:80/api", "first"}, {"http://host:80/api", "second"}, {"HOST:80/api", "first"}, {"ldap://dc:389", "directory"}})
	if err != nil || result.Added != 2 || result.Updated != 0 {
		t.Fatalf("add: %#v %v", result, err)
	}
	if _, err := s.Cover(ctx, []Input{{URI: "host:80/api"}, {URI: "http://HOST:80/api"}}); err != nil {
		t.Fatal(err)
	}
	result, err = s.Add(ctx, []Input{{"host:80/api", "third"}, {"http://HOST:80/api", "second"}})
	if err != nil || result.Added != 0 || result.Updated != 1 {
		t.Fatalf("append: %#v %v", result, err)
	}
	result, err = s.Add(ctx, []Input{{"host:80/api", "third"}})
	if err != nil || result.Unchanged != 1 {
		t.Fatalf("idempotence: %#v %v", result, err)
	}
	assets, err := s.Read(ctx)
	if err != nil || len(assets) != 2 || assets[0].Info != "first\n\nsecond\n\nthird" || !assets[0].Covered {
		t.Fatalf("read: %#v %v", assets, err)
	}
	coverage := CoverageRate(assets, true)
	if coverage.Total != 1 || coverage.Covered != 1 || coverage.CoverageRate != 100 || !coverage.MeetsMinimum || len(*coverage.UncoveredAssets) != 0 {
		t.Fatalf("coverage: %#v", coverage)
	}
	grouped := Group(assets, "", "")
	encoded, err := json.Marshal(grouped)
	if err != nil || grouped.AssetCount != 2 || len(grouped.Hosts) != 2 || strings.Contains(string(encoded), "info") || strings.Contains(string(encoded), "first") || strings.Contains(string(encoded), "ldap://") {
		t.Fatalf("grouped: %s %v", encoded, err)
	}
	if g := Group(assets, "host", ""); g.AssetCount != 1 || len(g.Hosts[0].Services[0].URIs) != 1 {
		t.Fatalf("host filter: %#v", g)
	}
}

func TestBatchMutationsRollback(t *testing.T) {
	ctx := context.Background()
	s := Store{Root: t.TempDir()}
	if _, err := s.Add(ctx, []Input{{"http://a:80/", "valid"}, {"invalid", "invalid"}}); err == nil {
		t.Fatal("invalid batch accepted")
	}
	if _, err := os.Stat(filepath.Join(s.Root, ".norns-redteam")); !os.IsNotExist(err) {
		t.Fatalf("invalid add touched disk: %v", err)
	}
	if _, err := s.Add(ctx, []Input{{"http://a:80/", "original"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cover(ctx, []Input{{URI: "http://a:80/"}, {URI: "http://z:80/"}}); err == nil {
		t.Fatal("unknown asset accepted")
	}
	assets, err := s.Read(ctx)
	if err != nil || assets[0].Covered {
		t.Fatalf("failed cover applied partially: %#v %v", assets, err)
	}
	if _, err := s.Cover(ctx, []Input{{URI: "a:80"}}); err == nil {
		t.Fatal("non-Web asset covered")
	}
}

func TestReadDoesNotInitializeAndUnknownSchemaIsPreserved(t *testing.T) {
	s := Store{Root: t.TempDir()}
	assets, err := s.Read(context.Background())
	if err != nil || len(assets) != 0 {
		t.Fatal(assets, err)
	}
	if _, err := os.Stat(filepath.Join(s.Root, ".norns-redteam")); !os.IsNotExist(err) {
		t.Fatalf("read initialized state: %v", err)
	}
	directory := filepath.Join(s.Root, ".norns-redteam")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "assets.sqlite")
	if err := os.WriteFile(path, []byte("not an asset registry"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(context.Background(), []Input{{URI: "host:80"}}); err == nil {
		t.Fatal("corrupt database replaced")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "not an asset registry" {
		t.Fatal("corrupt file changed")
	}
}

func TestConcurrentAssetAddsDoNotLoseInfo(t *testing.T) {
	s := Store{Root: t.TempDir()}
	var wg sync.WaitGroup
	errors := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.Add(context.Background(), []Input{{"host:8080/api", fmt.Sprintf("info-%02d", i)}})
			errors <- err
		}(i)
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	assets, err := s.Read(context.Background())
	if err != nil || len(assets) != 1 || len(strings.Split(assets[0].Info, "\n\n")) != 12 {
		t.Fatalf("lost writes: %#v %v", assets, err)
	}
}

func TestCoverageThresholdAndEmptyRegistry(t *testing.T) {
	assets := []Asset{}
	for i := 0; i < 10; i++ {
		u, _ := ParseURI(fmt.Sprintf("http://host:80/api/%d", i))
		assets = append(assets, Asset{URI: u, Covered: i < 7})
	}
	u, _ := ParseURI("ssh://host:22")
	assets = append(assets, Asset{URI: u})
	if rate := CoverageRate(assets, false); rate.Total != 10 || rate.CoverageRate != 70 || !rate.MeetsMinimum || rate.CoveredAssets != nil {
		t.Fatalf("70%% boundary: %#v", rate)
	}
	assets[0].Covered = false
	if rate := CoverageRate(assets, false); rate.CoverageRate != 60 || rate.MeetsMinimum {
		t.Fatalf("below boundary: %#v", rate)
	}
	if rate := CoverageRate(nil, true); rate.Total != 0 || rate.CoverageRate != 0 || rate.MeetsMinimum || rate.CoveredAssets == nil {
		t.Fatalf("empty registry must not pass: %#v", rate)
	}
}
