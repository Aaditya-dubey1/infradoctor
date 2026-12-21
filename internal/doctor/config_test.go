package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStrictJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	for _, body := range []string{
		`null`, `[]`, `true`, ``, `{"workers":4,}`, `{"workers":2} trailing`,
		`{"workers":2,"workers":4}`, `{"workers":2,"Workers":4}`, `{"Workers":2}`,
		`{"workers":null}`, `{"mounts":null}`, `{"mounts":[null]}`,
		`{"tcp":[{"name":"x","target":"localhost:80","target":"localhost:81"}]}`,
		`{"http":[{"name":"x","target":"http://localhost","extra":1}]}`,
		`{"workers":"2"}`, `{"workers":2} {}`, `{"workers":2} null`,
		strings.Repeat(" ", 1<<20) + `{}`,
	} {
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(p); err == nil {
			t.Errorf("accepted invalid JSON (prefix): %.100q", body)
		}
	}
	for _, body := range []string{`{}`, `{"mounts":[],"tcp":[],"http":[]}`, `{"workers":2} `} {
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(p); err != nil {
			t.Errorf("rejected valid %s: %v", body, err)
		}
	}
}

func TestEndpointValidation(t *testing.T) {
	for _, target := range []string{":80", "localhost:0", "localhost:65536", "localhost:http", "localhost:+80", "localhost:", "::1:80", "[not-ip]:80", "bad host:80", "-host:80", "host\n:80"} {
		c := DefaultConfig()
		c.TCP = []Endpoint{{Name: "endpoint", Target: target}}
		if err := c.Validate(); err == nil {
			t.Errorf("accepted TCP %q", target)
		}
	}
	for _, target := range []string{"localhost:1", "127.0.0.1:65535", "[::1]:8080", "[fe80::1%eth0]:80", "example.test.:443"} {
		c := DefaultConfig()
		c.TCP = []Endpoint{{Name: "endpoint", Target: target}}
		if err := c.Validate(); err != nil {
			t.Errorf("rejected TCP %q: %v", target, err)
		}
	}
	for _, target := range []string{"http://:80", "http://localhost:0", "http://localhost:65536", "http://localhost:", "http://[localhost]", "http://[127.0.0.1]", "http://localhost:abc", "https://user:password@localhost/health", "http://localhost/#fragment", "file:///health", "//localhost/health", "http://bad_host/health", "http://::1/health"} {
		c := DefaultConfig()
		c.HTTP = []Endpoint{{Name: "endpoint", Target: target}}
		if err := c.Validate(); err == nil {
			t.Errorf("accepted HTTP %q", target)
		}
	}
	for _, target := range []string{"http://localhost/health", "https://example.test:443/ready?verbose=false", "http://[::1]:8080/health", "http://[::1]/health"} {
		c := DefaultConfig()
		c.HTTP = []Endpoint{{Name: "endpoint", Target: target}}
		if err := c.Validate(); err != nil {
			t.Errorf("rejected HTTP %q: %v", target, err)
		}
	}
}

func TestConfigBoundsAndLabels(t *testing.T) {
	for _, mutate := range []func(*Config){
		func(c *Config) { c.Workers = 33 }, func(c *Config) { c.TimeoutSeconds = 0 }, func(c *Config) { c.TimeoutSeconds = 61 },
		func(c *Config) { c.WarnPercent = c.FailPercent }, func(c *Config) { c.FailPercent = 101 },
		func(c *Config) { c.Mounts = []string{"relative"} }, func(c *Config) { c.Mounts = []string{"/tmp/../tmp"} },
		func(c *Config) { c.Mounts = []string{"/", "/"} }, func(c *Config) { c.Services = []string{"CPU utilization"} },
		func(c *Config) {
			c.TCP = []Endpoint{{Name: "same", Target: "localhost:80"}}
			c.HTTP = []Endpoint{{Name: "same", Target: "http://localhost"}}
		},
		func(c *Config) { c.Services = []string{"*.service"} }, func(c *Config) { c.Containers = []string{"name\nsecret"} },
		func(c *Config) { c.Mounts = make([]string, 201) }, func(c *Config) { c.Services = []string{" name"} },
	} {
		c := DefaultConfig()
		mutate(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("accepted invalid config: %+v", c)
		}
	}
}

func TestConfigErrorDoesNotExposeTarget(t *testing.T) {
	c := DefaultConfig()
	c.HTTP = []Endpoint{{Name: "safe label", Target: "https://user:private-password@internal.invalid/secret"}}
	err := c.Validate()
	if err == nil || strings.Contains(err.Error(), "private-password") || strings.Contains(err.Error(), "internal.invalid") {
		t.Fatalf("unsafe error: %v", err)
	}
}
