package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func invoke(t *testing.T, workspace string, args ...string) (int, string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := run(args, &out, &stderr, workspace)
	return code, out.String(), stderr.String()
}

func success(t *testing.T, workspace string, args ...string) map[string]any {
	t.Helper()
	code, out, stderr := invoke(t, workspace, args...)
	var envelope struct {
		OK   bool           `json:"ok"`
		Data map[string]any `json:"data"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &envelope) != nil || !envelope.OK {
		t.Fatalf("%v: code=%d out=%s err=%s", args, code, out, stderr)
	}
	return envelope.Data
}

func TestAssetCommandsAndInfoVisibility(t *testing.T) {
	root := t.TempDir()
	success(t, root, "asset", "add", "--uri", "HOST:80/api", "--info", "private asset schema")
	success(t, root, "asset", "add", "--uri", "ldap://dc:389", "--info", "private directory info")
	for _, filter := range [][]string{nil, {"--host", "HOST"}, {"--service", "HOST:080"}} {
		args := append([]string{"asset", "list"}, filter...)
		code, out, stderr := invoke(t, root, args...)
		if code != 0 || stderr != "" || strings.Contains(out, "private") || strings.Contains(out, `"info"`) {
			t.Fatalf("list leaked info: %s %s", out, stderr)
		}
	}
	if detail := success(t, root, "asset", "list", "--uri", "host:80/api"); detail["info"] != "private asset schema" {
		t.Fatal(detail)
	}
	success(t, root, "asset", "cover", "--uri", "http://host:80/api")
	data := success(t, root, "asset", "coverage-rate", "--full")
	if data["total"] != float64(1) || data["coverage_rate"] != float64(100) || data["meets_minimum"] != true || len(data["covered_assets"].([]any)) != 1 {
		t.Fatal(data)
	}
	if _, err := os.Stat(filepath.Join(root, ".norns")); !os.IsNotExist(err) {
		t.Fatal("extension touched core protocol state")
	}
}

func TestCSVAddCoverAndAllOrNothing(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(t.TempDir(), "assets.csv")
	if err := os.WriteFile(file, []byte("uri,info\na:80/api,one\na:80/other,two\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if result := success(t, root, "asset", "add", "--file", file); result["added"] != float64(2) {
		t.Fatal(result)
	}
	if err := os.WriteFile(file, []byte("uri\na:80/api\nz:80/missing\n"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := invoke(t, root, "asset", "cover", "--file", file)
	if code == 0 || out != "" || !strings.Contains(stderr, "ASSET_NOT_FOUND") {
		t.Fatal(code, out, stderr)
	}
	if data := success(t, root, "asset", "coverage-rate"); data["covered"] != float64(0) {
		t.Fatal(data)
	}
	if err := os.WriteFile(file, []byte("uri\na:80/api\na:80/other\n"), 0600); err != nil {
		t.Fatal(err)
	}
	success(t, root, "asset", "cover", "--file", file)
	if data := success(t, root, "asset", "coverage-rate"); data["coverage_rate"] != float64(100) {
		t.Fatal(data)
	}
}

func TestProtocolAndNullableIsWebOutput(t *testing.T) {
	root := t.TempDir()
	for _, uri := range []string{"host:8080", "ldap://host:8080", "http://host:8080/api", "https://host:8080/api"} {
		success(t, root, "asset", "add", "--uri", uri)
	}
	for _, tc := range []struct {
		uri, protocol string
		isWeb         any
	}{
		{"host:8080", "", nil},
		{"ldap://host:8080", "ldap", false},
		{"http://host:8080/api", "http", true},
		{"https://host:8080/api", "https", true},
	} {
		detail := success(t, root, "asset", "list", "--uri", tc.uri)
		web, present := detail["is_web"]
		if !present || web != tc.isWeb || detail["protocol"] != tc.protocol {
			t.Fatalf("bad classification: %#v", detail)
		}
		if _, exists := detail["scheme"]; exists {
			t.Fatal("legacy scheme field still exposed")
		}
	}
	list := success(t, root, "asset", "list", "--service", "host:8080")
	services := list["hosts"].([]any)[0].(map[string]any)["services"].([]any)
	if len(services) != 4 {
		t.Fatalf("protocols merged in service list: %#v", list)
	}
	success(t, root, "asset", "cover", "--uri", "http://host:8080/api")
	coverage := success(t, root, "asset", "coverage-rate", "--full")
	if coverage["total"] != float64(2) || coverage["coverage_rate"] != float64(50) || len(coverage["uncovered_assets"].([]any)) != 1 {
		t.Fatal(coverage)
	}
}

func TestHelpReadsAndInvalidFlagsDoNotInitializeRegistry(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"--help"}, {"asset", "--help"}, {"asset", "add", "--help"}, {"asset", "list"}, {"asset", "coverage-rate"}} {
		code, out, stderr := invoke(t, root, args...)
		if code != 0 || out == "" || stderr != "" {
			t.Fatal(args, code, out, stderr)
		}
	}
	for _, args := range [][]string{
		{"asset", "add"}, {"asset", "add", "--uri", ""}, {"asset", "add", "--file", ""},
		{"asset", "add", "--uri", "a:80", "--file", "x"},
		{"asset", "add", "--file", "x", "--info", "x"},
		{"asset", "cover", "--uri", "ssh://host:22"},
		{"asset", "list", "--host", "host", "--service", "host:80"},
		{"asset", "list", "--host", ""}, {"asset", "list", "--service", "http://host:80/"},
		{"asset", "coverage-rate", "extra"}, {"aseet", "add"},
	} {
		code, out, stderr := invoke(t, root, args...)
		if code != 2 || out != "" || !strings.Contains(stderr, "INVALID_ARGUMENT") {
			t.Fatalf("%v: %d %s %s", args, code, out, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".norns-redteam")); !os.IsNotExist(err) {
		t.Fatalf("query or invalid flags initialized registry: %v", err)
	}
}
