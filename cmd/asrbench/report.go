package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"slices"
	"time"
)

//go:embed report.html
var reportFiles embed.FS

type summary struct {
	Model, Config, Group, SNR, Unit string
	N, Failed, Errors, Units        int
	FirstN, FinalN, Rewrites       int
	Rate, PeakMS, DropMS, RTF      float64
	CPUSeconds, PacerMS, RSSMiB            float64
	FirstP50, FinalP95             int64
	Change, Drift                  string
}

func (s summary) key() string {
	return fmt.Sprintf("%s | %s | %s | %s | %s", s.Model, s.Config, s.Group, s.SNR, s.Unit)
}

func percentile(values []int64, p int) int64 {
	if len(values) == 0 {
		return -1
	}
	slices.Sort(values)
	return values[(len(values)*p-1)/100]
}

func (r *report) summarize(old *report, o options) {
	base := map[string]summary{}
	if old != nil {
		for _, b := range old.Summary {
			base[b.key()] = b
		}
	}
	buckets := map[string][]int{}
	for i, row := range r.Rows {
		s := summary{Model: row.Model, Config: row.Config, Group: row.Group, SNR: row.SNR, Unit: row.Unit}
		k := s.key()
		if _, ok := buckets[k]; !ok {
			r.Summary = append(r.Summary, s)
		}
		buckets[k] = append(buckets[k], i)
	}
	for i := range r.Summary {
		s := &r.Summary[i]
		k := s.key()
		var first, final []int64
		var duration float64
		var early, late, ne, nl int
		window := min(5, r.Rounds/2)
		for _, j := range buckets[k] {
			row := r.Rows[j]
			s.N++
			if row.Failure != "" {
				s.Failed++
			}
			s.Errors += row.Errors
			s.Units += row.Units
			s.Rewrites += row.Rewrites
			s.PeakMS = max(s.PeakMS, row.PeakMS)
			s.RSSMiB = max(s.RSSMiB, row.RSSMiB)
			s.PacerMS = max(s.PacerMS, row.PacerMS)
			s.DropMS += row.DropMS
			s.CPUSeconds += row.CPUSeconds
			s.RTF += row.RTF * row.Seconds
			duration += row.Seconds
			if row.FirstMS >= 0 {
				first = append(first, row.FirstMS)
			}
			final = append(final, row.FinalMS...)
			if row.Round <= window {
				early += row.Errors
				ne += row.Units
			}
			if row.Round > r.Rounds-window {
				late += row.Errors
				nl += row.Units
			}
		}
		s.Rate = 100 * float64(s.Errors) / float64(s.Units)
		s.RTF /= duration
		s.FirstN, s.FinalN = len(first), len(final)
		s.FirstP50, s.FinalP95 = percentile(first, 50), percentile(final, 95)
		s.Change, s.Drift = "—", "—"
		if ne > 0 && nl > 0 {
			s.Drift = fmt.Sprintf("%+.2f", 100*(float64(late)/float64(nl)-float64(early)/float64(ne)))
		}
		if s.Failed > 0 {
			r.Issues = append(r.Issues, fmt.Sprintf("%s: %d failed samples", k, s.Failed))
		}
		if o.maxError >= 0 && s.Rate > o.maxError {
			r.Issues = append(r.Issues, fmt.Sprintf("%s: %.2f%% exceeds %.2f%%", k, s.Rate, o.maxError))
		}
		if old != nil {
			prev, ok := base[k]
			if !ok || prev.Failed != 0 || prev.N != s.N || prev.Units != s.Units {
				r.Issues = append(r.Issues, k+": missing or invalid baseline group")
			} else {
				rise := s.Rate - prev.Rate
				s.Change = fmt.Sprintf("%+.2f", rise)
				if rise > o.delta {
					r.Issues = append(r.Issues, fmt.Sprintf("%s: +%.2f pp exceeds %.2f pp", k, rise, o.delta))
				}
			}
			delete(base, k)
		}
		fmt.Printf("%s  %.2f%%  n=%d  failed=%d\n", k, s.Rate, s.N, s.Failed)
	}
	for k := range base {
		r.Issues = append(r.Issues, k+": group missing from current run")
	}
}

func save(root string, r report) error {
	dir := filepath.Join(root, "runs", time.Now().UTC().Format("20060102T150405.000000000Z"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "results.json"), data, 0600); err != nil {
		return err
	}
	return render(dir, &r)
}

func readReport(path string) (*report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r report
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if len(r.Summary) == 0 || r.Corpus == "" {
		return nil, fmt.Errorf("invalid benchmark report %s", path)
	}
	return &r, nil
}

func regenerate(o options) error {
	if o.input == "" {
		entries, err := os.ReadDir(filepath.Join(o.root, "runs"))
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() {
				o.input = filepath.Join(o.root, "runs", e.Name(), "results.json")
			}
		}
	}
	r, err := readReport(o.input)
	if err != nil {
		return err
	}
	return render(filepath.Dir(o.input), r)
}

func render(dir string, r *report) error {
	t, err := template.ParseFS(reportFiles, "report.html")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "report.html")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if err := t.Execute(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Println("Report:", path)
	return nil
}
