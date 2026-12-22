package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"ottr/internal/asr"
)

type result struct {
	Model, Config, Group, SNR, Unit, Clip string
	Reference, Text, Failure             string
	Round, Errors, Units, Rewrites       int
	FirstMS                              int64
	FinalMS                              []int64
	Seconds, RTF, PeakMS, DropMS, PacerMS float64
	CPUSeconds, RSSMiB                   float64
}

type report struct {
	When, Platform, Profile, Preset, Language string
	Corpus, Engine, VAD, Noise                string
	CPUs, Rounds                              int
	Models                                   map[string]string
	Settings                                 map[string][]string
	Rows                                     []result
	Summary                                  []summary
	Issues                                   []string
}

func validate(o *options) error {
	switch o.profile {
	case "smoke":
		if o.limit == 0 {
			o.limit = 1
		}
	case "accuracy":
		if o.threads != "" || o.steps != "" {
			return errors.New("thread and step sweeps require a live profile")
		}
	case "performance":
		if o.repeat == 0 {
			o.repeat = 3
		}
	case "endurance":
		if o.repeat == 0 {
			o.repeat = 30
		}
	default:
		return fmt.Errorf("unknown profile %q", o.profile)
	}
	if o.repeat == 0 {
		o.repeat = 1
	}
	if o.minutes < 0 || o.repeat < 1 || o.repeat > 500 || o.limit < 0 || o.delta < 0 || math.IsNaN(o.delta) || math.IsNaN(o.maxError) {
		return errors.New("invalid duration, repeat, limit or regression threshold")
	}
	return nil
}

func sweep(s string, low, high int) ([]string, error) {
	if s == "" {
		return []string{""}, nil
	}
	var out []string
	for _, v := range strings.Split(s, ",") {
		n, err := strconv.Atoi(v)
		if err != nil || n < low || n > high {
			return nil, fmt.Errorf("expected %d..%d, got %q", low, high, v)
		}
		if !slices.Contains(out, strconv.Itoa(n)) {
			out = append(out, strconv.Itoa(n))
		}
	}
	return out, nil
}

func streamScores(stream asr.BenchmarkStream, count int) []result {
	rows := make([]result, count)
	texts := make([][]string, count)
	for i := range rows {
		rows[i].FirstMS = -1
	}
	last := map[int64]string{}
	for _, ev := range stream.Events {
		if strings.TrimSpace(ev.Text) == "" {
			continue
		}
		i := min(count-1, max(0, int(ev.StartMs/stream.PeriodMS)))
		row := &rows[i]
		if row.FirstMS < 0 {
			row.FirstMS = ev.AtMS - int64(i)*stream.PeriodMS
		}
		if prev := last[ev.Utterance]; prev != "" && !strings.HasPrefix(ev.Text, prev) {
			row.Rewrites++
		}
		last[ev.Utterance] = ev.Text
		if ev.Final {
			delete(last, ev.Utterance)
			texts[i] = append(texts[i], ev.Text)
			row.FinalMS = append(row.FinalMS, ev.AtMS-ev.EndMs)
		}
	}
	for i := range rows {
		rows[i].Text = strings.Join(texts[i], " ")
		rows[i].PeakMS = stream.PeakMS
		rows[i].PacerMS = stream.PacerMS
		if i < len(stream.RoundRSS) {
			rows[i].RSSMiB = float64(stream.RoundRSS[i]) / (1 << 20)
		}
	}
	// Attribute whole-process counters once. Drops invalidate the session clock.
	rows[0].CPUSeconds = stream.CPUSeconds
	rows[0].DropMS = stream.DroppedMS
	if stream.DroppedMS > 0 {
		for i := range rows {
			rows[i].Failure = "audio dropped, timeline invalid"
		}
	}
	return rows
}

func measure(ctx context.Context, e asr.BenchmarkEngine, pcm []float32, o options) ([]result, error) {
	if o.profile != "accuracy" {
		stream, err := e.Replay(ctx, pcm, o.repeat)
		if err != nil {
			return nil, err
		}
		return streamScores(stream, o.repeat), nil
	}
	var rows []result
	for range o.repeat {
		segs, elapsed, err := e.Offline(ctx, pcm)
		if err != nil {
			return nil, err
		}
		var lines []string
		for _, seg := range segs {
			lines = append(lines, seg.Text)
		}
		rows = append(rows, result{FirstMS: -1, Text: strings.Join(lines, " "), RTF: elapsed.Seconds()*16000/float64(len(pcm))})
	}
	return rows, nil
}

func (r *report) evaluate(ctx context.Context, e asr.BenchmarkEngine, o options, cases []clip, noise []float32, cfg string) error {
	name := filepath.Base(e.Model.GGUF)
	args := e.Args(o.profile != "accuracy")
	for i, arg := range args {
		if arg == e.Model.GGUF || arg == e.VAD {
			args[i] = filepath.Base(arg)
		}
	}
	r.Settings[name+" "+cfg] = args
	for _, c := range cases {
		src, err := c.load(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", c.ID, err)
		}
		unit := metric(c.Group)
		ref := tokens(c.Ref, unit)
		for _, level := range strings.Split(o.snr, ",") {
			if unit == "FP" && level != "clean" {
				continue
			}
			pcm, err := mix(src, noise, level)
			if err != nil {
				return err
			}
			fmt.Printf("%s %s %s %s ×%d\n", name, cfg, c.ID, level, o.repeat)
			rows, err := measure(ctx, e, pcm, o)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				rows = []result{{FirstMS: -1, Failure: "recognizer failed, see console"}}
			}
			for i, row := range rows {
				row.Model, row.Config, row.Group, row.SNR, row.Unit = name, cfg, c.Group, level, unit
				row.Clip, row.Round, row.Reference = c.ID, i+1, c.Ref
				row.Seconds = float64(len(pcm)) / 16000
				got := tokens(row.Text, unit)
				row.Units, row.Errors = len(ref), edits(ref, got)
				if unit == "FP" {
					row.Units, row.Errors = 1, min(1, len(got))
				} else if len(got) == 0 && row.Failure == "" {
					row.Failure = "no final text"
				}
				r.Rows = append(r.Rows, row)
			}
		}
	}
	return nil
}

func run(ctx context.Context, o options) error {
	if err := validate(&o); err != nil {
		return err
	}
	var tuning asr.Tuning
	for _, p := range asr.BuiltinTuningPresets() {
		if p.ID == o.preset {
			tuning = p.Tuning
		}
	}
	if tuning.PresetID == "" {
		return fmt.Errorf("unknown preset %q", o.preset)
	}
	threads, err := sweep(o.threads, 1, 16)
	if err != nil {
		return err
	}
	steps, err := sweep(o.steps, 500, 3000)
	if err != nil {
		return err
	}
	cases, err := corpus(o)
	if err != nil {
		return err
	}
	if o.profile == "endurance" {
		if o.filter != "" && len(cases) > 1 {
			return errors.New("endurance needs a single clip, narrow --filter")
		}
		cases = cases[:1]
	}
	if o.minutes > 0 {
		if o.profile != "endurance" || o.minutes > 720 {
			return errors.New("--minutes requires endurance and a maximum of 720 minutes")
		}
		pcm, err := cases[0].load(ctx)
		if err != nil {
			return err
		}
		o.repeat = int(math.Ceil(float64(o.minutes*60*50) / float64((len(pcm)+319)/320+150)))
	}
	models, err := discover(o)
	if err != nil {
		return err
	}
	engine := asr.BenchmarkEngine{
		Bin: filepath.Join(o.bin, asr.CrispASRBinaryName(runtime.GOOS)),
		VAD: filepath.Join(o.bin, asr.FireRedVADFile), Language: o.language, Tuning: tuning,
	}
	r := report{When: time.Now().UTC().Format(time.RFC3339), Platform: runtime.GOOS+"/"+runtime.GOARCH,
		CPUs: runtime.NumCPU(), Rounds: o.repeat, Profile: o.profile, Preset: o.preset, Language: o.language,
		Models: map[string]string{}, Settings: map[string][]string{}, Noise: "white-pcg-17-29"}
	if r.Engine, err = digest(engine.Bin); err != nil {
		return err
	}
	if r.VAD, err = digest(engine.VAD); err != nil {
		return err
	}
	var noise []float32
	if o.noise != "" {
		if noise, err = asr.BenchmarkInput(ctx, o.noise); err != nil {
			return err
		}
		if r.Noise, err = digest(o.noise); err != nil {
			return err
		}
	}
	h := sha256.New()
	for _, c := range cases {
		fmt.Fprintf(h, "%q %s\n", c.ID, c.Hash)
	}
	r.Corpus = fmt.Sprintf("%x", h.Sum(nil))
	var old *report
	if o.baseline != "" {
		if old, err = readReport(o.baseline); err != nil {
			return err
		}
		if old.Corpus != r.Corpus || old.Noise != r.Noise || old.Profile != r.Profile || old.Rounds != r.Rounds {
			return errors.New("baseline corpus, noise, profile or repeat count differs")
		}
	}
	for _, key := range []string{"OTTR_LIVE_THREADS", "OTTR_LIVE_STEP_MS"} {
		if v, ok := os.LookupEnv(key); ok {
			defer os.Setenv(key, v)
		} else {
			defer os.Unsetenv(key)
		}
	}
	for _, m := range models {
		engine.Model = m
		sum, err := digest(m.GGUF)
		if err != nil {
			return err
		}
		r.Models[filepath.Base(m.GGUF)] = sum
		for _, t := range threads {
			for _, step := range steps {
				cfg := "default"
				if t != "" {
					if err := os.Setenv("OTTR_LIVE_THREADS", t); err != nil {
						return err
					}
					cfg = t+"t"
				}
				if step != "" {
					if err := os.Setenv("OTTR_LIVE_STEP_MS", step); err != nil {
						return err
					}
					cfg += "/"+step+"ms"
				}
				if err := r.evaluate(ctx, engine, o, cases, noise, cfg); err != nil {
					return err
				}
			}
		}
	}
	if len(r.Rows) == 0 {
		return errors.New("no cases scored, include clean for silence")
	}
	r.summarize(old, o)
	if err := save(o.root, r); err != nil {
		return err
	}
	if len(r.Issues) != 0 {
		return fmt.Errorf("%d failed checks, see report", len(r.Issues))
	}
	return nil
}
