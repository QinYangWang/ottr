package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"ottr/internal/asr"
)

type clip struct {
	ID, Group, Ref, Hash string
	paths                []string
}

var tags = regexp.MustCompile(`<[^>]*>`)

func reference(stem string) (string, error) {
	data, err := os.ReadFile(stem + ".txt")
	if err == nil {
		return strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff")), nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	data, err = os.ReadFile(stem + ".srt")
	if err != nil {
		return "", err
	}
	var lines []string
	active := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			active = false
		case strings.Contains(line, "-->"):
			active = true
		case active:
			lines = append(lines, tags.ReplaceAllString(line, ""))
		}
	}
	return strings.Join(lines, " "), nil
}

func corpus(o options) ([]clip, error) {
	var clips []clip
	groups := map[string][]clip{}
	err := filepath.WalkDir(o.data, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := filepath.Ext(path)
		switch strings.ToLower(ext) {
		case ".wav", ".m4a", ".mp3", ".mp4", ".flac":
		default:
			return nil
		}
		id, err := filepath.Rel(o.data, path)
		if err != nil {
			return err
		}
		id = filepath.ToSlash(id)
		group, _, nested := strings.Cut(id, "/")
		if !nested {
			group = "local"
		}
		if !strings.Contains(id, o.filter) || (o.limit > 0 && len(groups[group]) >= o.limit) {
			return nil
		}
		var ref string
		if group != "silence" {
			ref, err = reference(strings.TrimSuffix(path, ext))
			if err != nil {
				return err
			}
			if len(tokens(ref, metric(group))) == 0 {
				return fmt.Errorf("empty reference for %s", id)
			}
		}
		sum, err := digest(path)
		if err != nil {
			return err
		}
		c := clip{id, group, ref, fmt.Sprintf("%x", sha256.Sum256([]byte(sum+"\n"+ref))), []string{path}}
		groups[group] = append(groups[group], c)
		clips = append(clips, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(clips) == 0 {
		return nil, fmt.Errorf("no matching clips in %s", o.data)
	}
	// Sentence switches are a separate diagnostic, never counted as natural mixed speech.
	if o.filter == "" && o.synthetic {
		for _, lang := range []string{"ja", "en"} {
			for i := range min(len(groups["zh"]), len(groups[lang])) {
				a, b := groups["zh"][i], groups[lang][i]
				if i%2 != 0 {
					a, b = b, a
				}
				clips = append(clips, clip{a.ID+" + "+b.ID, "synthetic-zh-"+lang,
					a.Ref+" "+b.Ref, a.Hash+b.Hash, []string{a.paths[0], b.paths[0]}})
			}
		}
	}
	return clips, nil
}

func (c clip) load(ctx context.Context) ([]float32, error) {
	var audio []float32
	for i, path := range c.paths {
		pcm, err := asr.BenchmarkInput(ctx, path)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			audio = append(audio, make([]float32, 6400)...)
		}
		audio = append(audio, pcm...)
	}
	return audio, nil
}

func mix(src, noise []float32, level string) ([]float32, error) {
	if level == "clean" {
		return src, nil
	}
	db, err := strconv.ParseFloat(level, 64)
	if err != nil || math.IsNaN(db) || db < -10 || db > 60 {
		return nil, fmt.Errorf("invalid SNR %q", level)
	}
	result := make([]float32, len(src))
	rng := rand.New(rand.NewPCG(17, 29))
	var signalPower, noisePower float64
	for i, v := range src {
		if len(noise) > 0 {
			result[i] = noise[i%len(noise)]
		} else {
			result[i] = float32(rng.NormFloat64())
		}
		signalPower += float64(v) * float64(v)
		noisePower += float64(result[i]) * float64(result[i])
	}
	if noisePower == 0 || signalPower == 0 {
		return nil, fmt.Errorf("SNR requires non-silent inputs")
	}
	scale := math.Sqrt(signalPower/noisePower) * math.Pow(10, -db/20)
	for i, v := range src {
		result[i] = float32(max(-1, min(1, float64(v)+scale*float64(result[i]))))
	}
	return result, nil
}

func metric(group string) string {
	switch group {
	case "en":
		return "WER"
	case "zh-en", "synthetic-zh-en":
		return "MER"
	case "silence":
		return "FP"
	default:
		return "CER"
	}
}

func tokens(s, unit string) []string {
	var out []string
	var word strings.Builder
	flush := func() {
		if word.Len() > 0 {
			out = append(out, word.String())
			word.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		if r == '\'' || r == '’' {
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			flush()
		} else if unit == "WER" || (unit == "MER" && (unicode.Is(unicode.Latin, r) || unicode.IsDigit(r))) {
			word.WriteRune(r)
		} else {
			flush()
			out = append(out, string(r))
		}
	}
	flush()
	return out
}

func edits(a, b []string) int {
	row := make([]int, len(b)+1)
	for i := range row {
		row[i] = i
	}
	for i, x := range a {
		prev := row[0]
		row[0] = i + 1
		for j, y := range b {
			cost := 0
			if x != y {
				cost = 1
			}
			old := row[j+1]
			row[j+1] = min(prev+cost, row[j]+1, old+1)
			prev = old
		}
	}
	return row[len(b)]
}
