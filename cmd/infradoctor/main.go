package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Aaditya-dubey1/infradoctor/internal/doctor"
)

// Set through -ldflags when building a release; development builds say dev.
var version = "dev"

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("infradoctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	config := fs.String("config", "", "JSON config (optional; defaults to local Linux checks)")
	format := fs.String("format", "text", "text, json, or html")
	out := fs.String("out", "", "write --format output to a new file rather than stdout")
	htmlOut := fs.String("html-out", "", "also write an HTML report to a new file, from the same capture")
	jsonOut := fs.String("json-out", "", "also write a JSON report to a new file, from the same capture")
	demo := fs.Bool("demo", false, "use synthetic fixture, never contact any endpoint")
	policy := fs.String("fail-on", "none", "none, fail, or warn (warn includes UNKNOWN)")
	showVersion := fs.Bool("version", false, "print build and report schema versions; run no checks")
	listChecks := fs.Bool("list-checks", false, "list every check with its ID; run no checks")
	checkConfig := fs.Bool("check-config", false, "validate configuration only; run no checks")
	redact := fs.Bool("redact", false, "replace hostname and configured labels in report")
	runTimeout := fs.Duration("run-timeout", 0, "optional overall cancellation deadline, e.g. 30s")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 64
	}
	files := *out != "" || *htmlOut != "" || *jsonOut != ""
	if fs.NArg() != 0 || (*format != "text" && *format != "json" && *format != "html") || (*policy != "none" && *policy != "fail" && *policy != "warn") || *runTimeout < 0 || *runTimeout > time.Hour || (*demo && (*config != "" || *checkConfig)) || (*checkConfig && (files || *redact)) || (*showVersion && fs.NFlag() != 1) || (*listChecks && fs.NFlag() != 1) || samePath(*out, *htmlOut, *jsonOut) {
		fmt.Fprintln(stderr, "Invalid arguments. Run infradoctor -h.")
		return 64
	}
	if *showVersion {
		if _, err := fmt.Fprintf(stdout, "InfraDoctor %s | report schema %s\n", version, doctor.SchemaVersion); err != nil {
			return 74
		}
		return 0
	}
	if *listChecks {
		if err := writeCheckList(stdout); err != nil {
			return 74
		}
		return 0
	}
	var c doctor.Config
	if !*demo {
		var err error
		if c, err = doctor.LoadConfig(*config); err != nil {
			fmt.Fprintln(stderr, "infradoctor:", err)
			return 64
		}
		if *checkConfig {
			if _, err := fmt.Fprintln(stdout, "Configuration valid. No checks executed."); err != nil {
				return 74
			}
			return 0
		}
	}
	// Every output renders the same collected report. Claim all output paths
	// before collecting, so an existing file does not discard a completed
	// capture that may have taken up to --run-timeout.
	var outs []output
	for _, o := range []output{{path: *out, format: *format}, {path: *htmlOut, format: "html"}, {path: *jsonOut, format: "json"}} {
		if o.path != "" {
			outs = append(outs, o)
		}
	}
	discard := func() {
		for _, o := range outs {
			if o.f != nil {
				_ = o.f.Close()
				_ = os.Remove(o.path)
			}
		}
	}
	for i := range outs {
		f, err := os.OpenFile(outs[i].path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			discard()
			fmt.Fprintln(stderr, "Cannot create output; use a new writable file path.")
			return 74
		}
		outs[i].f = f
	}
	var report doctor.Report
	var err error
	if *demo {
		report, err = doctor.DemoReport()
	} else {
		signalCtx, stop := signal.NotifyContext(context.Background(), terminationSignals()...)
		defer stop()
		// After the first signal, restore default handling so a second signal
		// requests normal OS termination even if graceful cancellation is stuck.
		// Keep this context separate: the run timeout below must not race with
		// the goroutine's access to the signal context.
		go func() { <-signalCtx.Done(); stop() }()
		ctx := signalCtx
		if *runTimeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, *runTimeout)
			defer cancel()
		}
		report, err = doctor.Collect(ctx, c)
	}
	if err != nil {
		discard()
		fmt.Fprintln(stderr, "infradoctor:", err)
		return 64
	}
	if *redact {
		report = doctor.RedactLabels(report)
	}
	// If any file cannot be written, remove every file of this run, so a
	// delivered set never mixes complete and partial reports.
	for i := range outs {
		if err == nil {
			err = doctor.WriteReport(outs[i].f, report, outs[i].format)
		}
		if e := outs[i].f.Close(); err == nil {
			err = e
		}
		outs[i].f = nil
	}
	if err != nil {
		for _, o := range outs {
			_ = os.Remove(o.path)
		}
		fmt.Fprintln(stderr, "Report output failed.")
		return 74
	}
	// Without --out, the --format output goes to stdout, for example a text
	// summary alongside --html-out and --json-out files.
	if *out == "" {
		if err := doctor.WriteReport(stdout, report, *format); err != nil {
			fmt.Fprintln(stderr, "Report output failed.")
			return 74
		}
	}
	return report.ExitCode(*policy)
}

// writeCheckList prints the check registry: what runs automatically (and can
// be disabled by ID) and what runs per configured item.
func writeCheckList(w io.Writer) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tCATEGORY\tRUNS\tNEEDS\tDESCRIPTION")
	for _, t := range doctor.CheckTypes() {
		runs := "per configured item"
		switch {
		case t.Automatic:
			runs = "automatic"
		case t.Label != "":
			runs = "with containers"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", t.ID, t.Category, runs, t.Privileges, t.Summary)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintln(w, "\nAutomatic checks can be skipped with the configuration's \"disable\" list. NEEDS \"none\" means the check runs without root.")
	return err
}

type output struct {
	path, format string
	f            *os.File
}

// samePath reports whether two non-empty output flags name the same file.
func samePath(paths ...string) bool {
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		key := filepath.Clean(p)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			return true
		}
		seen[key] = true
	}
	return false
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
