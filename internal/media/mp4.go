// Package media writes media files in process, with no FFmpeg: the shared
// fragmented MP4 muxer here, and the native encoders that feed it.
package media

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
	"time"

	"github.com/Eyevinn/mp4ff/aac"
	"github.com/Eyevinn/mp4ff/mp4"
)

const (
	videoTimescale = 90000
	// audioTimescale is AAC's: the encoder is asked for 48 kHz stereo, the
	// rate the mixer and the live subtitles work in.
	audioTimescale          = 48000
	maxFragmentAudioSamples = 5 * audioTimescale / 1024
)

// Config describes the tracks of one file. They never change while it is
// written: a caller that resizes its canvas letterboxes into it instead.
type Config struct {
	// SPS and PPS are the H.264 parameter sets the encoder started with; the
	// picture size comes from the SPS, so it is not a separate field.
	SPS, PPS [][]byte
	// Audio adds a 48 kHz stereo AAC-LC track.
	Audio bool
}

// MP4 writes a fragmented file: the init segment first, fragments split at
// keyframes or the audio buffer limit, and the real duration patched into the header
// at Close. A file whose process dies is playable up to its last complete
// fragment; a file that closes cleanly also reports its length.
//
// Why it is written this way: FFmpeg's recording path spends a whole file's
// index at the end, so a crash leaves nothing playable. Media Foundation and
// AVFoundation read the duration from the movie header, so a fragmented file
// with a zero duration seeks badly — hence the patch at Close rather than a
// second header at the end.
type MP4 struct {
	// mu guards everything below: video frames and AAC audio arrive on
	// different goroutines (the capture thread and the encoder callback).
	mu sync.Mutex

	file    *os.File
	path    string
	init    *mp4.InitSegment
	initLen int

	tracks  []uint32
	videoID uint32
	audioID uint32

	frag   *mp4.Fragment
	audio  []mp4.FullSample // AAC frames waiting for the fragment to close
	seq    uint32
	decode map[uint32]uint64 // decode time reached per track, in its timescale
}

// NewMP4 creates path and writes the init segment, which fixes the tracks for
// the whole file.
func NewMP4(path string, cfg Config) (*MP4, error) {
	if len(cfg.SPS) == 0 || len(cfg.PPS) == 0 {
		return nil, errors.New("media: no H.264 parameter sets")
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	m := &MP4{file: file, path: path, decode: map[uint32]uint64{}}

	init := mp4.CreateEmptyInit()
	video := init.AddEmptyTrack(videoTimescale, "video", "und")
	if err := video.SetAVCDescriptor("avc1", cfg.SPS, cfg.PPS, true); err != nil {
		file.Close()
		os.Remove(path)
		return nil, fmt.Errorf("media: avcC: %w", err)
	}
	m.videoID = video.Tkhd.TrackID
	m.tracks = append(m.tracks, m.videoID)
	if cfg.Audio {
		audio := init.AddEmptyTrack(audioTimescale, "audio", "und")
		if err := audio.SetAACDescriptor(aac.AAClc, audioTimescale); err != nil {
			file.Close()
			os.Remove(path)
			return nil, fmt.Errorf("media: AAC config: %w", err)
		}
		m.audioID = audio.Tkhd.TrackID
		m.tracks = append(m.tracks, m.audioID)
	}
	m.init = init
	if m.initLen, err = m.writeInit(); err != nil {
		file.Close()
		os.Remove(path)
		return nil, err
	}
	return m, nil
}

// Video adds one encoded picture. key starts a new fragment, so that a file cut
// short loses at most the group it was in.
func (m *MP4) Video(data []byte, dur time.Duration, key bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if key && m.frag != nil {
		if err := m.flush(); err != nil {
			return err
		}
	}
	if m.file == nil {
		return errors.New("media: the file is closed")
	}
	sample := mp4.Sample{Dur: ticks(dur, videoTimescale), Size: uint32(len(data)), Flags: mp4.NonSyncSampleFlags}
	if key {
		sample.Flags = mp4.SyncSampleFlags
	}
	if m.frag == nil {
		if err := m.newFragment(); err != nil {
			return err
		}
	}
	base := m.decode[m.videoID]
	if err := m.frag.AddFullSampleToTrack(mp4.FullSample{Sample: sample, DecodeTime: base, Data: data}, m.videoID); err != nil {
		return err
	}
	m.decode[m.videoID] = base + uint64(sample.Dur)
	return nil
}

// Audio adds one encoded AAC frame. Frames are grouped into one track run
// rather than interleaved with video, and flush even if no keyframe arrives.
func (m *MP4) Audio(data []byte, dur time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.file == nil {
		return errors.New("media: the file is closed")
	}
	if m.audioID == 0 {
		return errors.New("media: the file has no audio track")
	}
	sample := mp4.Sample{
		Dur: ticks(dur, audioTimescale), Size: uint32(len(data)), Flags: mp4.SyncSampleFlags,
	}
	base := m.decode[m.audioID]
	m.decode[m.audioID] = base + uint64(sample.Dur)
	m.audio = append(m.audio, mp4.FullSample{Sample: sample, DecodeTime: base, Data: data})
	if len(m.audio) >= maxFragmentAudioSamples {
		return m.flush()
	}
	return nil
}

func (m *MP4) newFragment() error {
	if m.frag != nil {
		return nil
	}
	frag, err := mp4.CreateMultiTrackFragment(m.seq, m.tracks)
	if err != nil {
		return err
	}
	m.frag = frag
	return nil
}

// flush writes the fragment collected so far, picture track first, if any.
func (m *MP4) flush() error {
	if m.frag == nil && len(m.audio) == 0 {
		return nil
	}
	if m.frag == nil {
		frag, err := mp4.CreateMultiTrackFragment(m.seq, []uint32{m.audioID})
		if err != nil {
			return err
		}
		m.frag = frag
	}
	for _, sample := range m.audio {
		if err := m.frag.AddFullSampleToTrack(sample, m.audioID); err != nil {
			return err
		}
	}
	m.audio = nil
	err := m.frag.Encode(m.file)
	m.frag = nil
	m.seq++
	return err
}

// Close writes the last fragment, the real durations and the file size, and
// leaves a playable file behind.
func (m *MP4) Close() (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.file == nil {
		return Info{}, errors.New("media: the file is closed")
	}
	if err := m.flush(); err != nil {
		m.release()
		return Info{}, err
	}
	m.setDurations()
	if _, err := m.file.Seek(0, io.SeekStart); err != nil {
		m.release()
		return Info{}, err
	}
	n, err := m.writeInit()
	if err != nil {
		m.release()
		return Info{}, err
	}
	// Same bytes, longer duration: anything else means the header moved.
	if n != m.initLen {
		m.release()
		return Info{}, fmt.Errorf("media: init segment grew from %d to %d bytes", m.initLen, n)
	}
	if err := m.file.Sync(); err != nil {
		m.release()
		return Info{}, err
	}
	st, statErr := m.file.Stat()
	if err := m.release(); err != nil {
		return Info{}, err
	}
	info := Info{HasVideo: true, HasAudio: m.audioID != 0}
	if statErr == nil && st != nil {
		info.Size = st.Size()
	}
	video := m.init.Moov.Traks[0]
	info.Width = int(video.Mdia.Minf.Stbl.Stsd.AvcX.Width)
	info.Height = int(video.Mdia.Minf.Stbl.Stsd.AvcX.Height)
	info.DurationMs = int64(math.Round(m.seconds() * 1000))
	return info, nil
}

// Abort closes the file and removes it: nothing was recorded.
func (m *MP4) Abort() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.file == nil {
		return nil
	}
	err := m.release()
	if rm := os.Remove(m.path); rm != nil && !errors.Is(rm, os.ErrNotExist) && err == nil {
		return rm
	}
	return err
}

func (m *MP4) release() error {
	if m.file == nil {
		return nil
	}
	err := m.file.Close()
	m.file = nil
	return err
}

func (m *MP4) writeInit() (int, error) {
	counter := countingWriter{w: m.file}
	if err := m.init.Encode(&counter); err != nil {
		return 0, err
	}
	return int(counter.n), nil
}

// setDurations puts the real length in every place a player reads it: the movie
// header's duration and timescale, each track's, and the fragments' total.
//
// shortcut: version 0 boxes hold a 32-bit duration, so at this 90 kHz timescale
// a file longer than 13.2 hours wraps; write version 1 boxes when they do.
func (m *MP4) setDurations() {
	moov := m.init.Moov
	scale := int64(moov.Mvhd.Timescale)
	longest := int64(0)
	for i, trak := range moov.Traks {
		var trackID uint32
		if i == 0 {
			trackID = m.videoID
		} else {
			trackID = m.audioID
		}
		dur := m.decode[trackID]
		if mdhd := trak.Mdia.Mdhd; mdhd != nil {
			mdhd.Duration = dur
			if scaled := int64(dur) * scale / int64(mdhd.Timescale); scaled > longest {
				longest = scaled
			}
		}
		trak.Tkhd.Duration = dur
	}
	moov.Mvhd.Duration = uint64(longest)
	if moov.Mvex != nil && moov.Mvex.Mehd != nil {
		moov.Mvex.Mehd.FragmentDuration = longest
	}
}

// seconds is the longest track, for the Info a caller records.
func (m *MP4) seconds() float64 {
	longest := 0.0
	for i, trak := range m.init.Moov.Traks {
		var trackID uint32
		if i == 0 {
			trackID = m.videoID
		} else {
			trackID = m.audioID
		}
		mdhd := trak.Mdia.Mdhd
		if mdhd == nil || mdhd.Timescale == 0 {
			continue
		}
		if s := float64(m.decode[trackID]) / float64(mdhd.Timescale); s > longest {
			longest = s
		}
	}
	return longest
}

// ticks converts a duration to a track's timescale, never to zero.
func ticks(d time.Duration, timescale uint32) uint32 {
	n := math.Round(d.Seconds() * float64(timescale))
	if n < 1 {
		return 1
	}
	if n > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(n)
}

// countingWriter counts what an encode wrote, so that the header can be written
// twice — once with zero durations, once with the real ones — and its length
// compared.
type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
