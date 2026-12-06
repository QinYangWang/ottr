package asr

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"ottr/internal/asr/native"
)

// diarization is what the diarizer found and which model made its vectors.
type diarization struct {
	ranges    []native.SpeakerSegment
	embedding string
}

// diarizeFor runs the local diarizer over the samples. Missing models mean no
// speaker labels, which is not an error. When worker mode is enabled, an
// ephemeral worker subprocess runs diarization so its ONNX memory is reclaimed
// as soon as diarization finishes while running in parallel with ASR.
func (s *Service) diarizeFor(libPath string, samples []float32) (diarization, error) {
	segmentation, embedding, err := s.models.DiarizationModels()
	if err != nil {
		return diarization{}, nil
	}
	var ranges []native.SpeakerSegment
	threads := diarizeThreads()
	if workerSupported.Load() && libPath != "" {
		w, err := startWorker()
		if err != nil {
			return diarization{}, err
		}
		defer w.close()
		ranges, err = w.diarize(libPath, segmentation, embedding, samples, threads)
		if err != nil {
			return diarization{}, err
		}
	} else {
		ranges, err = native.Diarize(segmentation, embedding, samples, threads)
		if err != nil {
			return diarization{}, err
		}
	}
	return diarization{ranges: ranges, embedding: embedding}, nil
}

// diarizeFile runs the local diarizer on a temporary raw float32 PCM file.
// In worker mode, only the file path is sent over RPC so the main process
// neither holds nor pipes the full recording's PCM. Cancelling ctx terminates
// the ephemeral worker promptly so the temp file can be removed on Windows.
func (s *Service) diarizeFile(ctx context.Context, libPath, pcmPath string) (diarization, error) {
	segmentation, embedding, err := s.models.DiarizationModels()
	if err != nil {
		return diarization{}, nil
	}
	var ranges []native.SpeakerSegment
	threads := diarizeThreads()
	if workerSupported.Load() && libPath != "" {
		w, err := startWorker()
		if err != nil {
			return diarization{}, err
		}
		stop := context.AfterFunc(ctx, w.close)
		defer func() {
			stop()
			w.close()
		}()
		ranges, err = w.diarizeFile(libPath, segmentation, embedding, pcmPath, threads)
		if err != nil {
			return diarization{}, err
		}
	} else {
		samples, err := readPCMFloat32File(pcmPath)
		if err != nil {
			return diarization{}, err
		}
		ranges, err = native.Diarize(segmentation, embedding, samples, threads)
		if err != nil {
			return diarization{}, err
		}
	}
	return diarization{ranges: ranges, embedding: embedding}, nil
}

// assignSpeakersFromFile labels subtitles locally, then maps each cluster to
// the persistent speaker library by reading at most 20 s of audio per speaker
// from pcmPath via ReadAt.
func (s *Service) assignSpeakersFromFile(libPath, pcmPath string, totalSamples int64, d diarization, segments []Segment) ([]Segment, error) {
	if len(segments) == 0 || len(d.ranges) == 0 {
		return segments, nil
	}
	f, err := os.Open(pcmPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return s.assignSpeakersWith(libPath, d, segments, func(ranges []native.SpeakerSegment, speaker int) ([]float32, error) {
		return collectSpeakerAudioFromFile(f, totalSamples, ranges, speaker)
	})
}

// assignSpeakers labels subtitles locally, then maps each cluster to the
// persistent speaker library using its embedding.
func (s *Service) assignSpeakers(libPath string, samples []float32, d diarization, segments []Segment) ([]Segment, error) {
	return s.assignSpeakersWith(libPath, d, segments, func(ranges []native.SpeakerSegment, speaker int) ([]float32, error) {
		return collectSpeakerAudio(samples, ranges, speaker), nil
	})
}

func (s *Service) assignSpeakersWith(libPath string, d diarization, segments []Segment, collect func([]native.SpeakerSegment, int) ([]float32, error)) ([]Segment, error) {
	if len(segments) == 0 || len(d.ranges) == 0 {
		return segments, nil
	}
	ranges := d.ranges
	segments = speakerRanges(segments, ranges)
	s.speakerMu.Lock()
	defer s.speakerMu.Unlock()
	var embedWorker *workerClient
	var localEx *native.SpeakerExtractor
	threads := asrThreads()
	if workerSupported.Load() && libPath != "" {
		w, err := startWorker()
		if err != nil {
			return nil, err
		}
		embedWorker = w
		defer w.close()
	} else {
		ex, err := native.NewSpeakerExtractor(d.embedding, threads)
		if err != nil {
			return nil, err
		}
		localEx = ex
		defer ex.Destroy()
	}
	localIDs := make([]int, len(segments))
	for i := range segments {
		localIDs[i] = segments[i].Speaker
	}
	seen := map[int]bool{}
	for i := range segments {
		local := segments[i].Speaker
		if seen[local] {
			continue
		}
		seen[local] = true
		audio, err := collect(ranges, local)
		if err != nil {
			return nil, err
		}
		vector, err := speakerVectorFromAudio(embedWorker, localEx, libPath, d.embedding, audio, local, threads)
		if err != nil {
			return nil, err
		}
		id, err := s.matchSpeaker(vector)
		if err != nil {
			return nil, err
		}
		for j := range segments {
			if localIDs[j] == local {
				segments[j].Speaker = id
			}
		}
	}
	return segments, nil
}

func speakerRanges(segments []Segment, ranges []native.SpeakerSegment) []Segment {
	labels := map[int]int{}
	for i := range segments {
		bestSpeaker, bestOverlap := 0, int64(0)
		for _, r := range ranges {
			overlap := min(segments[i].EndMs, r.EndMs) - max(segments[i].StartMs, r.StartMs)
			if overlap > bestOverlap {
				bestSpeaker, bestOverlap = r.Speaker, overlap
			}
		}
		label, ok := labels[bestSpeaker]
		if !ok {
			label = len(labels)
			labels[bestSpeaker] = label
		}
		segments[i].Speaker = label
	}
	return segments
}

// maxSpeakerEmbedSamples caps how much audio is fed to the speaker embedding
// model per cluster (20 s at 16 kHz). Voiceprint embeddings converge within
// 10-20 s; feeding 20 minutes of concatenated speech is ~60x slower with no
// accuracy gain.
const maxSpeakerEmbedSamples = 16000 * 20

func collectSpeakerAudio(samples []float32, ranges []native.SpeakerSegment, speaker int) []float32 {
	type segSlice struct{ start, end int64 }
	var segs []segSlice
	for _, r := range ranges {
		if r.Speaker != speaker {
			continue
		}
		start := max(int64(0), r.StartMs*16)
		end := min(int64(len(samples)), r.EndMs*16)
		if start < end {
			segs = append(segs, segSlice{start: start, end: end})
		}
	}
	if len(segs) == 0 {
		return nil
	}
	// Prefer the longest uninterrupted turns so the 20 s cap captures clean speech.
	sort.SliceStable(segs, func(i, j int) bool {
		return (segs[i].end - segs[i].start) > (segs[j].end - segs[j].start)
	})
	audio := make([]float32, 0, min(len(samples), maxSpeakerEmbedSamples))
	for _, seg := range segs {
		rem := maxSpeakerEmbedSamples - len(audio)
		if rem <= 0 {
			break
		}
		take := min(int64(rem), seg.end-seg.start)
		audio = append(audio, samples[seg.start:seg.start+take]...)
	}
	return audio
}

func speakerVectorFromAudio(w *workerClient, ex *native.SpeakerExtractor, libPath, model string, audio []float32, speaker, threads int) ([]float32, error) {
	if len(audio) == 0 {
		return nil, fmt.Errorf("speaker %d has no audio", speaker+1)
	}
	if w != nil {
		return w.speakerEmbedding(libPath, model, audio, threads)
	}
	if ex != nil {
		return ex.Compute(audio)
	}
	return native.SpeakerEmbedding(model, audio, threads)
}

func (s *Service) matchSpeaker(vector []float32) (int, error) {
	db, err := s.store()
	if err != nil {
		return 0, err
	}
	rows, err := db.Query(`SELECT id, embedding FROM speaker`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	bestID, bestScore := 0, 0.65
	for rows.Next() {
		var id int
		var blob []byte
		if err := rows.Scan(&id, &blob); err != nil {
			return 0, err
		}
		candidate := decodeEmbedding(blob)
		if score := cosine(vector, candidate); score > bestScore {
			bestID, bestScore = id, score
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if bestID != 0 {
		return bestID, nil
	}
	res, err := db.Exec(`INSERT INTO speaker (name, embedding, created_at) VALUES ('', ?, datetime('now'))`, encodeEmbedding(vector))
	if err != nil {
		return 0, err
	}
	id64, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	id := int(id64)
	if _, err := db.Exec(`UPDATE speaker SET name = ? WHERE id = ?`, fmt.Sprintf("Speaker %d", id), id); err != nil {
		return 0, err
	}
	return id, nil
}

func encodeEmbedding(vector []float32) []byte {
	out := make([]byte, len(vector)*4)
	for i, value := range vector {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(value))
	}
	return out
}

func decodeEmbedding(data []byte) []float32 {
	out := make([]float32, len(data)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return out
}

func cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, aa, bb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		aa += float64(a[i]) * float64(a[i])
		bb += float64(b[i]) * float64(b[i])
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return dot / math.Sqrt(aa*bb)
}

// speakerNames is what a recording's speakers are called: the library's
// names, and the recording's own for a speaker who is no library voice.
func (s *Service) speakerNames(mediaID int64) (map[int]string, error) {
	db, err := s.store()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT speaker, name, 0 AS library FROM speaker_label WHERE media_id = ?
		UNION ALL SELECT id, name, 1 FROM speaker ORDER BY library`, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var id, library int
		var name string
		if err := rows.Scan(&id, &name, &library); err != nil {
			return nil, err
		}
		out[id] = name // the library's rows come last and win
	}
	return out, rows.Err()
}

// RenameSpeaker renames a library voice on every recording it was heard on.
// A voice the library does not have is an error, not a rename of nothing.
func (s *Service) RenameSpeaker(id int, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("speaker name cannot be empty")
	}
	db, err := s.store()
	if err != nil {
		return err
	}
	res, err := db.Exec(`UPDATE speaker SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("speaker %d is not in the speaker library", id)
	}
	return nil
}

// RenameSpeakerIn renames a speaker as heard on one recording: a library
// voice everywhere it was heard, and a speaker who is no voice — every line
// of a recording transcribed without the diarization models, or a voice since
// forgotten — on that recording only.
func (s *Service) RenameSpeakerIn(mediaID int64, speaker int, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("speaker name cannot be empty")
	}
	db, err := s.store()
	if err != nil {
		return err
	}
	var voice int
	err = db.QueryRow(`SELECT COUNT(*) FROM speaker WHERE id = ?`, speaker).Scan(&voice)
	if err != nil {
		return err
	}
	if voice > 0 {
		return s.RenameSpeaker(speaker, name)
	}
	_, err = db.Exec(`INSERT INTO speaker_label (media_id, speaker, name) VALUES (?, ?, ?)
		ON CONFLICT(media_id, speaker) DO UPDATE SET name = excluded.name`, mediaID, speaker, name)
	return err
}

// Speaker is one row of the global speaker library, with what the library
// knows about them: on how many recordings they were heard, for how long, and
// when last.
type Speaker struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Recordings int    `json:"recordings"`
	DurationMs int64  `json:"durationMs"`
	LastHeard  string `json:"lastHeard,omitempty"` // the newest recording's date
	// Named is a name given on recordings to a speaker who is no voice — a
	// recording transcribed without the diarization models. It has no ID and
	// no voiceprint: it is the recordings that carry that name.
	Named bool `json:"named,omitempty"`
}

// Speakers lists the library, the speakers heard on most recordings first.
func (s *Service) Speakers() ([]Speaker, error) {
	db, err := s.store()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`
		SELECT sp.id, sp.name, COUNT(x.media_id) AS recordings,
		       COALESCE(SUM(m.duration_ms), 0), COALESCE(MAX(m.created_at), '')
		FROM speaker sp
		LEFT JOIN (
		    SELECT DISTINCT s.speaker AS speaker, t.media_id AS media_id
		    FROM segment s JOIN transcript t ON t.id = s.transcript_id
		    WHERE s.speaker > 0
		) x ON x.speaker = sp.id
		LEFT JOIN media m ON m.id = x.media_id
		GROUP BY sp.id, sp.name
		ORDER BY recordings DESC, sp.name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Speaker
	for rows.Next() {
		var sp Speaker
		if err := rows.Scan(&sp.ID, &sp.Name, &sp.Recordings, &sp.DurationMs, &sp.LastHeard); err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	named, err := s.namedSpeakers()
	if err != nil {
		return nil, err
	}
	out = append(out, named...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Recordings != out[j].Recordings {
			return out[i].Recordings > out[j].Recordings
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// namedSpeakers are the names given on recordings to speakers who are no
// voice, one per name, with the recordings that carry it.
func (s *Service) namedSpeakers() ([]Speaker, error) {
	db, err := s.store()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`
		SELECT l.name, COUNT(*), COALESCE(SUM(m.duration_ms), 0), COALESCE(MAX(m.created_at), '')
		FROM (SELECT DISTINCT media_id, name FROM speaker_label) l
		JOIN media m ON m.id = l.media_id
		GROUP BY l.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Speaker
	for rows.Next() {
		sp := Speaker{Named: true}
		if err := rows.Scan(&sp.Name, &sp.Recordings, &sp.DurationMs, &sp.LastHeard); err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// RenameNamed renames a name given on recordings, on every recording that
// carries it.
func (s *Service) RenameNamed(old, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("speaker name cannot be empty")
	}
	db, err := s.store()
	if err != nil {
		return err
	}
	res, err := db.Exec(`UPDATE speaker_label SET name = ? WHERE name = ?`, name, old)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("no recording names a speaker %q", old)
	}
	return nil
}

// RemoveNamed forgets a name given on recordings; their lines go back to
// Speaker N.
func (s *Service) RemoveNamed(name string) error {
	db, err := s.store()
	if err != nil {
		return err
	}
	_, err = db.Exec(`DELETE FROM speaker_label WHERE name = ?`, name)
	return err
}

// RemoveSpeaker drops one speaker from the library.
func (s *Service) RemoveSpeaker(id int) error {
	db, err := s.store()
	if err != nil {
		return err
	}
	// shortcut: transcripts keep the removed id and fall back to a numbered
	// label; merging two voices into one is what the library still needs.
	_, err = db.Exec(`DELETE FROM speaker WHERE id = ?`, id)
	return err
}
