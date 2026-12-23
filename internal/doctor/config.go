package doctor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode"
)

type Endpoint struct {
	Name   string `json:"name"`
	Target string `json:"target"`
}

type Config struct {
	TimeoutSeconds int        `json:"timeout_seconds"`
	Workers        int        `json:"workers"`
	WarnPercent    float64    `json:"warn_percent"`
	FailPercent    float64    `json:"fail_percent"`
	CertWarnDays   int        `json:"cert_warn_days"`
	Mounts         []string   `json:"mounts"`
	TCP            []Endpoint `json:"tcp"`
	HTTP           []Endpoint `json:"http"`
	Services       []string   `json:"services"`
	Containers     []string   `json:"containers"`
	// Disable lists IDs of automatic checks to skip; see CheckTypes.
	Disable []string `json:"disable"`
}

func (c Config) disabled(id string) bool {
	for _, d := range c.Disable {
		if d == id {
			return true
		}
	}
	return false
}

func DefaultConfig() Config {
	return Config{TimeoutSeconds: 5, Workers: 4, WarnPercent: 80, FailPercent: 95, CertWarnDays: 14, Mounts: []string{"/"}}
}

// parseConfig applies strict JSON rules to configuration bytes, merges them
// over the defaults and validates the result.
func parseConfig(b []byte) (Config, error) {
	c := DefaultConfig()
	if err := validateJSON(b); err != nil {
		return c, err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, errors.New("invalid configuration fields or field types; see config.example.json")
	}
	return c, c.Validate()
}

// LoadConfig rejects ambiguous JSON before any checks can execute.
func LoadConfig(filename string) (Config, error) {
	c := DefaultConfig()
	if filename == "" {
		return c, c.Validate()
	}
	f, err := os.Open(filename)
	if err != nil {
		return c, errors.New("cannot open configuration file")
	}
	defer f.Close()
	const maxBytes = 1 << 20
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return c, errors.New("cannot read configuration file")
	}
	if len(b) > maxBytes {
		return c, errors.New("configuration exceeds 1 MiB")
	}
	return parseConfig(b)
}

func validateJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var value func(int) error
	value = func(depth int) error {
		if depth > 16 {
			return errors.New("configuration nesting is too deep")
		}
		token, err := d.Token()
		if err != nil {
			return errors.New("malformed configuration JSON")
		}
		if token == nil {
			return errors.New("null is not allowed in configuration; use empty arrays to disable checks")
		}
		delim, compound := token.(json.Delim)
		if depth == 0 && (!compound || delim != '{') {
			return errors.New("configuration must be a JSON object")
		}
		if !compound {
			return nil
		}
		seen := map[string]bool{}
		for d.More() {
			if delim == '{' {
				key, err := d.Token()
				if err != nil {
					return errors.New("malformed configuration JSON")
				}
				name, ok := key.(string)
				if !ok || seen[name] || name != strings.ToLower(name) {
					return errors.New("duplicate or invalid configuration key")
				}
				seen[name] = true
			}
			if err := value(depth + 1); err != nil {
				return err
			}
		}
		_, err = d.Token()
		if err != nil {
			return errors.New("malformed configuration JSON")
		}
		return nil
	}
	if err := value(0); err != nil {
		return err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return errors.New("configuration contains trailing data")
	}
	return nil
}

func validLabel(s string, limit int) bool {
	return strings.TrimSpace(s) == s && s != "" && len(s) <= limit && !strings.ContainsFunc(s, unicode.IsControl)
}

func validHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	host = strings.TrimSuffix(host, ".")
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}

func validPort(port string) bool {
	if port == "" {
		return false
	}
	for _, ch := range port {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}

func (c Config) Validate() error {
	if c.TimeoutSeconds < 1 || c.TimeoutSeconds > 60 {
		return errors.New("timeout_seconds must be 1-60")
	}
	if c.Workers < 1 || c.Workers > 32 {
		return errors.New("workers must be 1-32")
	}
	if !(c.WarnPercent > 0 && c.WarnPercent < c.FailPercent && c.FailPercent <= 100) {
		return errors.New("thresholds must satisfy 0 < warn_percent < fail_percent <= 100")
	}
	if c.CertWarnDays < 0 || c.CertWarnDays > 365 {
		return errors.New("cert_warn_days must be 0-365 (0 disables certificate expiry warnings)")
	}
	if len(c.Mounts)+len(c.TCP)+len(c.HTTP)+len(c.Services)+len(c.Containers) > 200 {
		return errors.New("maximum 200 configured checks, in addition to the built-in host checks")
	}
	seenDisable := map[string]bool{}
	for _, id := range c.Disable {
		if t, ok := checkType(id); !ok || !t.Automatic || seenDisable[id] {
			return errors.New("disable must list distinct IDs of automatic checks; run infradoctor --list-checks")
		}
		seenDisable[id] = true
	}
	labels := map[string]bool{}
	claim := func(name string, limit int) error {
		if !validLabel(name, limit) || labels[name] || builtInLabel(name) {
			return errors.New("check labels must be unique, non-empty, bounded and contain no control characters or surrounding whitespace")
		}
		labels[name] = true
		return nil
	}
	for _, mount := range c.Mounts {
		if !path.IsAbs(mount) || path.Clean(mount) != mount {
			return errors.New("mounts must be clean absolute Linux paths")
		}
		if err := claim(mount, 4096); err != nil {
			return err
		}
		// Each mount also produces an inode check; reserve its label.
		if err := claim(inodeLabel(mount), 4096+len(inodeLabel(""))); err != nil {
			return err
		}
	}
	for i, e := range c.TCP {
		if err := claim(e.Name, 128); err != nil {
			return err
		}
		host, port, err := net.SplitHostPort(e.Target)
		if len(e.Target) > 8192 || err != nil || !validHost(host) || !validPort(port) {
			return fmt.Errorf("invalid TCP target at index %d: use host:port with port 1-65535 and bracket IPv6 addresses", i)
		}
		if strings.HasPrefix(e.Target, "[") {
			if addr, err := netip.ParseAddr(host); err != nil || !addr.Is6() {
				return fmt.Errorf("bracketed TCP host must be IPv6 at index %d", i)
			}
		}
	}
	for i, e := range c.HTTP {
		if err := claim(e.Name, 128); err != nil {
			return err
		}
		u, err := url.Parse(e.Target)
		if len(e.Target) > 8192 || err != nil || u.User != nil || u.Opaque != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || !validHost(u.Hostname()) || strings.HasSuffix(u.Host, ":") || (u.Port() != "" && !validPort(u.Port())) {
			return fmt.Errorf("invalid HTTP endpoint at index %d: use http/https with a valid host/port, no credentials or fragment", i)
		}
		if strings.HasPrefix(u.Host, "[") {
			if addr, err := netip.ParseAddr(u.Hostname()); err != nil || !addr.Is6() {
				return fmt.Errorf("invalid bracketed HTTP host at index %d", i)
			}
		}
		// Parsing alone permits malformed bracketed authorities. Reparse an explicit port.
		port := u.Port()
		if port == "" {
			port = "443"
		}
		if _, _, err := net.SplitHostPort(u.Host); err != nil && u.Host != u.Hostname() && u.Host != "["+u.Hostname()+"]" {
			return fmt.Errorf("invalid HTTP authority at index %d", i)
		}
		if !validPort(port) {
			return fmt.Errorf("invalid HTTP port at index %d", i)
		}
	}
	for _, group := range [][]string{c.Services, c.Containers} {
		for _, name := range group {
			if err := claim(name, 128); err != nil {
				return err
			}
			if strings.HasPrefix(name, "-") || strings.ContainsAny(name, " /\\*?[]") {
				return errors.New("service/container names must be explicit names, without options, whitespace, paths or wildcards")
			}
		}
	}
	return nil
}
