//go:build linux

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBlockedOutputSignalHelper(t *testing.T) {
	if os.Getenv("INFRADOCTOR_SIGNAL_HELPER") != "1" {
		return
	}
	os.Exit(run([]string{"--config", os.Getenv("INFRADOCTOR_SIGNAL_CONFIG"), "--format", "json"}, os.Stdout, os.Stderr))
}

// A full stdout pipe provides a safe, deterministic blocked run. This verifies
// restored signal handling without creating a hung mount or modifying services.
func TestSecondTerminationSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			mounts := make([]string, 200)
			for i := range mounts {
				mounts[i] = fmt.Sprintf("/infradoctor-signal-%03d-%s", i, strings.Repeat("x", 3800))
			}
			configPath := filepath.Join(t.TempDir(), "config.json")
			body, err := json.Marshal(map[string]any{"mounts": mounts})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(configPath, body, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestBlockedOutputSignalHelper$")
			cmd.Env = append(os.Environ(), "INFRADOCTOR_SIGNAL_HELPER=1", "INFRADOCTOR_SIGNAL_CONFIG="+configPath)
			output, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			finished := false
			waited := make(chan error, 1)
			go func() { waited <- cmd.Wait() }()
			t.Cleanup(func() {
				if !finished {
					_ = cmd.Process.Kill()
					<-waited
				}
				_ = output.Close()
			})
			started := make(chan error, 1)
			go func() { _, err := io.ReadFull(output, make([]byte, 1)); started <- err }()
			select {
			case err := <-started:
				if err != nil {
					t.Fatalf("no report output: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("helper did not start writing its report")
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			// Allow the signal goroutine to restore defaults. Output remains unread
			// and larger than the pipe buffer, so graceful completion stays blocked.
			select {
			case err := <-waited:
				finished = true
				t.Fatalf("first signal unexpectedly ended the blocked run: %v", err)
			case <-time.After(200 * time.Millisecond):
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-waited:
				finished = true
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatalf("expected signal termination, got %v", err)
				}
				state, ok := exit.Sys().(syscall.WaitStatus)
				if !ok || !state.Signaled() || state.Signal() != sig {
					t.Fatalf("unexpected exit status: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("second signal did not terminate the blocked run")
			}
		})
	}
}
