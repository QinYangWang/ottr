package media

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"

	"ottr/internal/tools"
)

// probeFFprobe is the prober for the containers this package does not read:
// MKV and WebM today. It fails with the finder's clear message when ffprobe is
// not installed, which is what a machine without it sees for those imports.
func probeFFprobe(ctx context.Context, path string) (Info, error) {
	ffprobe, err := tools.FFprobe()
	if err != nil {
		return Info{}, fmt.Errorf("%w: %v", errNoProbe, err)
	}
	cmd := exec.CommandContext(ctx, ffprobe,
		"-v", "error", "-show_format", "-show_streams", "-of", "json", path)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return Info{}, fmt.Errorf("ffprobe failed on %s: %w", path, err)
	}
	var po ffprobeOutput
	if err := json.Unmarshal(out, &po); err != nil {
		return Info{}, fmt.Errorf("ffprobe output: %w", err)
	}
	var info Info
	if secs, err := strconv.ParseFloat(po.Format.Duration, 64); err == nil {
		info.DurationMs = int64(secs * 1000)
	}
	info.Size, _ = strconv.ParseInt(po.Format.Size, 10, 64)
	if info.Size == 0 {
		if st, err := os.Stat(path); err == nil {
			info.Size = st.Size()
		}
	}
	for _, s := range po.Streams {
		switch s.CodecType {
		case "video":
			if !info.HasVideo {
				info.Width, info.Height = s.Width, s.Height
			}
			info.HasVideo = true
		case "audio":
			info.HasAudio = true
		}
	}
	return info, nil
}

// ffprobeOutput is the part of ffprobe's JSON this package reads.
type ffprobeOutput struct {
	Format struct {
		Duration string `json:"duration"`
		Size     string `json:"size"`
	} `json:"format"`
	Streams []struct {
		CodecType string `json:"codec_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
	} `json:"streams"`
}
