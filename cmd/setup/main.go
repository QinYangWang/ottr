// Command setup fetches the CrispASR sidecar binary and FireRed VAD GGUF model
// into resources/<os>-<arch>/bin for the platforms Ottr is built for.
// Run once before `go run ./cmd/studio` or `mygo build`.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"

	"ottr/internal/asr"
)

func main() {
	var (
		platforms = flag.String("platform", "", "comma-separated os/arch list, or \"all\" (default: this machine)")
		out       = flag.String("out", "resources", "the resources directory the platform directories go in")
		cache     = flag.String("cache", "", "where archives are cached (default: the user cache directory)")
		check     = flag.Bool("check", false, "only report whether the files are there, downloading nothing")
		force     = flag.Bool("force", false, "replace files that are already installed")
		quiet     = flag.Bool("quiet", false, "print only warnings and errors")
		targets   = flag.Bool("targets", false, "list the platforms that can be installed, and exit")
		engine    = flag.String("engine", "crispasr", "ASR engine runtime to install (crispasr)")
	)
	flag.Usage = usage
	flag.Parse()

	logf := func(format string, args ...any) {
		if !*quiet {
			fmt.Printf(format+"\n", args...)
		}
	}

	if *targets {
		for _, t := range asr.Targets() {
			fmt.Println(t)
		}
		return
	}

	eng := strings.ToLower(strings.TrimSpace(*engine))
	if eng != "" && eng != "crispasr" {
		fail(fmt.Errorf("only -engine crispasr is supported (got %q)", *engine))
	}

	rel := asr.CurrentCrispASR
	want, err := parsePlatforms(*platforms, rel)
	if err != nil {
		fail(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	failed := false
	for _, t := range want {
		dir := filepath.Join(*out, t.Dir(), "bin")
		if *check {
			if err := asr.CheckCrispASR(rel, dir, t); err != nil {
				fmt.Println("missing:", err)
				failed = true
			} else {
				logf("%s: crispasr ok in %s", t, dir)
			}
			if err := asr.CheckFireRedVAD(dir); err != nil {
				fmt.Println("missing:", err)
				failed = true
			} else {
				logf("%s: %s ok in %s", t, asr.FireRedVADFile, dir)
			}
			continue
		}
		if err := asr.InstallCrispASR(ctx, rel, t, dir, *cache, *force, logf); err != nil {
			fmt.Fprintf(os.Stderr, "setup: crispasr %s: %v\n", t, err)
			failed = true
		}
		if err := asr.InstallFireRedVAD(ctx, dir, *cache, *force, logf); err != nil {
			fmt.Fprintf(os.Stderr, "setup: %s %s: %v\n", asr.FireRedVADFile, t, err)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
	if !*check && !*quiet {
		fmt.Printf("ready; run `go tool mygo build -platform %s` or `go run ./cmd/studio`\n", platformFlag(want))
	}
}

func parsePlatforms(s string, rel asr.CrispASRVersion) ([]asr.Target, error) {
	switch strings.TrimSpace(s) {
	case "":
		return []asr.Target{{OS: runtime.GOOS, Arch: runtime.GOARCH}}, nil
	case "all":
		var all []asr.Target
		for t := range rel.Targets {
			all = append(all, t)
		}
		sort.Slice(all, func(i, j int) bool { return all[i].String() < all[j].String() })
		return all, nil
	}
	var out []asr.Target
	for _, part := range strings.Split(s, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		t, err := asr.ParseTarget(part)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func platformFlag(ts []asr.Target) string {
	names := make([]string, len(ts))
	for i, t := range ts {
		names[i] = t.String()
	}
	return strings.Join(names, ",")
}

func usage() {
	fmt.Fprintf(os.Stderr, `Usage: setup [flags]

Fetch the CrispASR sidecar binary (%s) and FireRed VAD model (%s) for the
platforms Ottr is built for. Files land in <out>/<os>-<arch>/bin, which
`+"`mygo build`"+` merges into the app.

Flags:
`, asr.CurrentCrispASR.Tag, asr.FireRedVADFile)
	flag.PrintDefaults()
	fmt.Fprintf(os.Stderr, "\nTargets: %s\n", strings.Join(mapTargets(asr.Targets()), ", "))
}

func mapTargets(ts []asr.Target) []string {
	names := make([]string, len(ts))
	for i, t := range ts {
		names[i] = t.String()
	}
	return names
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "setup: %v\n", err)
	os.Exit(2)
}
