package doctor

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRedirectIsNotFollowed(t *testing.T) {
	var hits atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, http.StatusFound) }))
	defer source.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got := httpCheck(ctx, Endpoint{Name: "redirect", Target: source.URL}, 14)
	if got.Status != Warn || hits.Load() != 0 {
		t.Fatalf("result=%+v redirect hits=%d", got, hits.Load())
	}
}

func TestTLSVerificationAndPrivateErrors(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got := httpCheck(ctx, Endpoint{Name: "TLS", Target: s.URL + "/private-path?token=private-token"}, 14)
	if got.Status != Fail || !strings.Contains(got.Detail, "TLS certificate") {
		t.Fatalf("untrusted TLS result: %+v", got)
	}
	for _, private := range []string{s.URL, "private-path", "private-token"} {
		if strings.Contains(got.Detail, private) || strings.Contains(got.Value, private) {
			t.Fatalf("private diagnostic leaked: %+v", got)
		}
	}
}

func TestNetworkCancellationAndTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, got := range []Check{tcp(ctx, Endpoint{Name: "tcp", Target: "127.0.0.1:1"}), httpCheck(ctx, Endpoint{Name: "http", Target: "http://127.0.0.1:1"}, 14)} {
		if got.Status != Unknown {
			t.Errorf("canceled network check: %+v", got)
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer s.Close()
	deadline, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	got := httpCheck(deadline, Endpoint{Name: "slow", Target: s.URL}, 14)
	if got.Status != Fail || !strings.Contains(got.Detail, "deadline") {
		t.Fatalf("timeout: %+v", got)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	l.Close()
	bounded, finish := context.WithTimeout(context.Background(), time.Second)
	defer finish()
	if got := tcp(bounded, Endpoint{Name: "closed", Target: address}); got.Status != Fail {
		t.Fatalf("closed listener: %+v", got)
	}
}
