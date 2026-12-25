package doctor

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"
	"time"
)

// tlsRoots overrides the system trust store in tests only; nil uses system roots.
var tlsRoots *x509.CertPool

func canceled(name, category string, err error) Check {
	detail, reason := "Run canceled; state was not established.", reasonCanceled
	if errors.Is(err, context.DeadlineExceeded) {
		detail, reason = "Run deadline reached; state was not established.", reasonTimeout
	}
	r := result(name, category, Unknown, "—", detail)
	r.Reason = reason
	r.NextStep = "Run the agreed checks again when ready; do not infer an outage from cancellation."
	r.interrupted = true
	return r
}

func networkFailure(name, category string, ctx context.Context, err error) Check {
	if errors.Is(ctx.Err(), context.Canceled) {
		return canceled(name, category, ctx.Err())
	}
	detail := "Connection failed; verify target and network access. No application diagnosis was established."
	var timeout net.Error
	var dns *net.DNSError
	var certificate x509.CertificateInvalidError
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		detail = "Endpoint did not respond within the per-check deadline."
	case errors.As(err, &dns):
		detail = "DNS resolution failed; endpoint availability was not established."
	case errors.Is(err, syscall.ECONNREFUSED):
		detail = "Connection refused; no accepting listener was reached."
	case errors.As(err, &unknownAuthority), errors.As(err, &hostname), errors.As(err, &certificate):
		detail = "TLS certificate verification failed; review trust, hostname and validity."
	}
	r := result(name, category, Fail, "Unreachable", detail)
	// If the run itself ended, the runner reports this as UNKNOWN instead.
	r.interrupted = ctx.Err() != nil
	return r
}

func tcp(ctx context.Context, e Endpoint) Check {
	start := time.Now()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", e.Target)
	if err != nil {
		return networkFailure(e.Name, "Network", ctx, err)
	}
	conn.Close()
	return result(e.Name, "Network", Pass, fmt.Sprintf("%d ms", time.Since(start).Milliseconds()), "TCP connection established; application protocol not tested.")
}

// chainExpiry returns the earliest expiry in the verified chain, falling back
// to the presented certificates.
func chainExpiry(state *tls.ConnectionState) (time.Time, bool) {
	chain := state.PeerCertificates
	if len(state.VerifiedChains) > 0 {
		chain = state.VerifiedChains[0]
	}
	var earliest time.Time
	for _, c := range chain {
		if earliest.IsZero() || c.NotAfter.Before(earliest) {
			earliest = c.NotAfter
		}
	}
	return earliest, !earliest.IsZero()
}

// daysUntil counts whole days remaining; an expiry later today is 0.
func daysUntil(t, now time.Time) int {
	return int(t.Sub(now).Hours() / 24)
}

func httpCheck(ctx context.Context, e Endpoint, certWarnDays int) Check {
	start := time.Now()
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: tlsRoots, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.Target, nil)
	if err != nil {
		return result(e.Name, "HTTP", Unknown, "—", "Invalid HTTP request.")
	}
	resp, err := client.Do(req)
	if err != nil {
		return networkFailure(e.Name, "HTTP", ctx, err)
	}
	resp.Body.Close()
	status := Fail
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		status = Pass
	} else if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		status = Warn
	}
	detail := "GET response status; redirects are not followed and response bodies are not recorded."
	threshold := "2xx PASS; 3xx WARN; other statuses FAIL"
	if resp.TLS != nil && certWarnDays > 0 {
		threshold += fmt.Sprintf("; certificate expiring within %d days WARN", certWarnDays)
		if expiry, ok := chainExpiry(resp.TLS); ok {
			days := daysUntil(expiry, time.Now())
			detail += fmt.Sprintf(" TLS certificate chain expires in %d days (%s).", days, expiry.UTC().Format("2006-01-02"))
			if days < certWarnDays && status == Pass {
				status = Warn
			}
		}
	}
	r := result(e.Name, "HTTP", status, fmt.Sprintf("%d · %d ms", resp.StatusCode, time.Since(start).Milliseconds()), detail)
	r.Threshold = threshold
	if status == Warn && resp.StatusCode < 300 {
		r.NextStep = "Renew the TLS certificate before it expires and confirm automated renewal; do not disable certificate verification."
	}
	return r
}
