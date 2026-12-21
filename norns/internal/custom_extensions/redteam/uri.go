package redteam

import (
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/Ghr07h/norns/norns/internal/domain"
)

// URI identifies a Web endpoint or a non-Web Service. Web paths are case
// sensitive: do not clean dot segments, repeated slashes, or trailing slashes.
type URI struct {
	URI      string `json:"uri"`
	Host     string `json:"host"`
	Service  string `json:"service"`
	Protocol string `json:"protocol"`
	IsWeb    *bool  `json:"is_web"`
	Path     string `json:"path,omitempty"`
}

func invalid(message string) error { return domain.NewError("INVALID_ARGUMENT", message) }

func ParseURI(raw string) (URI, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\\?#") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return URI{}, invalid("asset URI must be nonempty and cannot contain credentials, whitespace, queries, fragments, or backslashes; put request parameters in info")
	}
	explicit := strings.Contains(raw, "://")
	input := raw
	if !explicit {
		input = "//" + raw
	}
	u, err := url.Parse(input)
	if err != nil || u.Opaque != "" || u.Host == "" || u.User != nil || (explicit && u.Scheme == "") {
		return URI{}, invalid("asset URI must use [protocol://]host:port[/path]")
	}
	host, err := NormalizeHost(u.Hostname())
	if err != nil {
		return URI{}, err
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return URI{}, invalid("asset URI requires an explicit port between 1 and 65535")
	}
	scheme := strings.ToLower(u.Scheme)
	if !explicit && u.Path != "" {
		scheme = "http"
	}
	web := scheme == "http" || scheme == "https"
	if !web && u.Path != "" {
		return URI{}, invalid("non-Web assets stop at Service level and cannot contain a path")
	}
	path := u.EscapedPath()
	if web && path == "" {
		path = "/"
	}
	// Escaped path hex digits are case insensitive; normalize only these bytes.
	var escaped strings.Builder
	for i := 0; i < len(path); i++ {
		if path[i] == '%' && i+2 < len(path) {
			escaped.WriteString(strings.ToUpper(path[i : i+3]))
			i += 2
		} else {
			escaped.WriteByte(path[i])
		}
	}
	path = escaped.String()
	service := net.JoinHostPort(host, strconv.Itoa(port))
	canonical := service
	if scheme != "" {
		canonical = scheme + "://" + service + path
	}
	var isWeb *bool
	if scheme != "" {
		isWeb = &web
	}
	return URI{URI: canonical, Host: host, Service: service, Protocol: scheme, IsWeb: isWeb, Path: path}, nil
}

func (u URI) IsWebAsset() bool { return u.IsWeb != nil && *u.IsWeb }

func NormalizeHost(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if ip, err := netip.ParseAddr(raw); err == nil && ip.Zone() == "" {
		return ip.String(), nil
	}
	name := strings.ToLower(strings.TrimSuffix(raw, "."))
	if name == "" || len(name) > 253 {
		return "", invalid("host must be an IP address or domain without a port or path")
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", invalid("invalid asset host")
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", invalid("host must be an IP address or domain without a port or path")
			}
		}
	}
	return name, nil
}

func NormalizeService(raw string) (string, error) {
	u, err := ParseURI(raw)
	if err != nil {
		return "", err
	}
	if u.Protocol != "" || u.Path != "" {
		return "", invalid("service filter must use host:port without a scheme or path")
	}
	return u.Service, nil
}
