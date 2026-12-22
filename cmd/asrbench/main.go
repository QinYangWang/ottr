// Command asrbench compares local Ottr ASR models without opening the app database.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"

	"ottr/internal/asr"
	"ottr/internal/models"
)

const nano = "crispasr-cohere-transcribe-2-nano-q8_0"

type options struct {
	root, bin, models, data, ids, sets, profile, preset, language string
	snr, noise, baseline, input, filter, threads, steps            string
	count, repeat, minutes, limit                                int
	maxError, delta                                              float64
	assets, synthetic                                            bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := cli(ctx, os.Args[1:]); err != nil && err != flag.ErrHelp {
		fmt.Fprintln(os.Stderr, "asrbench:", err)
		os.Exit(1)
	}
}

func cli(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println("asrbench prepare | run | report   (use --help after a command)")
		return nil
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	var o options
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.StringVar(&o.root, "root", filepath.Join(root, "ottr-asrbench"), "isolated cache, data and results")
	if args[0] == "prepare" || args[0] == "run" {
		fs.StringVar(&o.bin, "bin-dir", "", "directory with CrispASR and FireRed VAD")
		fs.StringVar(&o.models, "model-dir", "", "GGUF directory (recursive)")
		fs.StringVar(&o.ids, "models", "nano", "nano,2b-q4,2b-q8,sensevoice, catalog IDs or all installed models (run)")
	}
	switch args[0] {
	case "prepare":
		fs.StringVar(&o.sets, "sets", "zh,ja,en", "comma-separated FLEURS languages zh,ja,en or w3c or none")
		fs.IntVar(&o.count, "count", 10, "clips per FLEURS language")
		fs.BoolVar(&o.assets, "assets", true, "install pinned runtime, VAD and selected model(s)")
	case "run":
		fs.BoolVar(&o.synthetic, "synthetic", true, "include paired zh + ja/en sentence switches")
		fs.StringVar(&o.profile, "profile", "smoke", "smoke, accuracy, performance or endurance")
		fs.StringVar(&o.data, "data", "", "input directory of media + matching .srt or .txt")
		fs.StringVar(&o.filter, "filter", "", "only relative paths containing this string")
		fs.StringVar(&o.preset, "preset", "mixed_speech", "Ottr tuning preset ID")
		fs.StringVar(&o.language, "language", "auto", "recognizer language, independent of scoring")
		fs.StringVar(&o.snr, "snr", "clean", "comma-separated clean or SNRs in dB")
		fs.StringVar(&o.noise, "noise", "", "background audio instead of seeded white noise")
		fs.StringVar(&o.threads, "threads", "", "live thread sweep, e.g. 2,4,6")
		fs.StringVar(&o.steps, "steps", "", "live step sweep in ms, e.g. 800,1200")
		fs.IntVar(&o.minutes, "minutes", 0, "endurance duration (whole rounds, overrides --repeat)")
		fs.IntVar(&o.repeat, "repeat", 0, "rounds (default 1, performance 3, endurance 30)")
		fs.IntVar(&o.limit, "limit", 0, "positive cap per language, default smoke 1, otherwise all")
		fs.StringVar(&o.baseline, "baseline", "", "previous results.json for matched comparisons")
		fs.Float64Var(&o.maxError, "max-error", -1, "absolute error percentage limit per group")
		fs.Float64Var(&o.delta, "max-rise", 1, "allowed increase in percentage points against baseline")
	case "report":
		fs.StringVar(&o.input, "input", "", "results.json, defaults to most recent run")
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %v", fs.Args())
	}
	if o.bin == "" {
		o.bin = filepath.Join(o.root, "bin", asr.CurrentCrispASR.Tag, runtime.GOOS+"-"+runtime.GOARCH)
	}
	if o.models == "" {
		o.models = filepath.Join(o.root, "models")
	}
	if o.data == "" {
		o.data = filepath.Join(o.root, "data")
	}
	switch args[0] {
	case "prepare":
		return prepare(ctx, o)
	case "report":
		return regenerate(o)
	default:
		return run(ctx, o)
	}
}

func modelID(id string) string {
	switch id {
	case "nano":
		return nano
	case "2b-q4":
		return "crispasr-cohere-transcribe-2-q4_k"
	case "2b-q8":
		return "crispasr-cohere-transcribe-2-q8_0"
	case "sensevoice":
		return "crispasr-sensevoice-small-q8_0"
	}
	return id
}

func selected(selection string, mdl models.ASRModel) bool {
	if selection == "all" {
		return true
	}
	for _, id := range strings.Split(selection, ",") {
		if id == filepath.Base(mdl.GGUF) {
			return true
		}
		for _, entry := range models.SupportedModels() {
			if entry.ID == modelID(id) && entry.FileName == filepath.Base(mdl.GGUF) {
				return true
			}
		}
	}
	return false
}

func discover(o options) ([]models.ASRModel, error) {
	var result []models.ASRModel
	seen := make(map[string]bool)
	err := filepath.WalkDir(o.models, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".gguf") {
			return nil
		}
		m, err := models.BenchmarkModel(path)
		if err == nil && selected(o.ids, m) {
			if seen[d.Name()] {
				return fmt.Errorf("duplicate model name %s, narrow --model-dir", d.Name())
			}
			seen[d.Name()] = true
			result = append(result, m)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, id := range strings.Split(o.ids, ",") {
		found := false
		for _, m := range result {
			found = found || selected(id, m)
		}
		if !found {
			return nil, fmt.Errorf("no model for %q in %s, run prepare or specify --model-dir", id, o.models)
		}
	}
	return result, nil
}
