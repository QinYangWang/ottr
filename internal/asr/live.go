package asr

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode"

	"ottr/internal/models"
)

const (
	// liveQueueAudio is how much audio may wait for the recognizer before live
	// audio is dropped; liveWarnAudio is how much must be dropped before the
	// window says the live text is behind. The recording itself keeps every
	// sample: this only ever costs preview text.
	liveQueueAudio = 20 * 1000 // ms
	liveWarnAudio  = 4 * 1000  // ms

	// utteranceTailMs keeps a line on screen long enough to read after its
	// last word.
	utteranceTailMs = 250
)

// livestream recognizes the audio of one recording with one recognizer whose
// state runs the whole recording, so words are not cut at chunk boundaries.
type livestream struct {
	emit func(LiveSubtitle)
	// open borrows the recognizer the stream decodes with.
	open func(models.ASRModel) (*streamer, error)

	// queue holds converted 16 kHz mono audio for the owner goroutine.
	queue chan []float32
	done  chan struct{}

	mu      sync.Mutex
	closed  bool
	queued  int64 // ms of audio waiting for the owner
	dropped int64 // ms of audio dropped for being behind
	warned  bool
}

// StartLive returns a sink for the PCM of a recording, which recognizes it into
// subtitles as it comes and calls emit for each revision, provisional ones
// included. Close the sink when the recording ends.
//
// The sink never blocks the capture thread: audio the recognizer cannot keep up
// with is dropped after a warning, and the post-recording pass over the file is
// what the transcript is built from.
func (s *Service) StartLive(rate, channels int, emit func(LiveSubtitle)) (io.WriteCloser, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	// A live transcript is provisional, so it runs on the smallest installed
	// model: the difference against the chosen one is most of a gigabyte, and
	// the full pass afterwards still uses the chosen model.
	mdl, err := s.models.SmallestASRModel()
	if err != nil {
		return nil, err
	}
	_, crispPath, err := s.readyFor(*mdl)
	if err != nil {
		return nil, err
	}
	if mdl.IsCrispASR() {
		// Dedicated spawn-and-kill streaming subprocess via `crispasr --stream --stream-json`.
		// Bypasses livePool and streamer; terminates immediately on Close().
		s.pool.freeIfIdle()
		s.livePool.freeIfIdle()
		return startCrispASRStream(crispPath, *mdl, s.defaultLanguage(), rate, channels, emit)
	}
	l := &livestream{emit: emit, open: s.newStreamer, queue: make(chan []float32, 64), done: make(chan struct{})}
	// Conversion happens on the capture thread, so the owner only ever sees
	// 16 kHz mono samples, and its Flush in Close flushes the last of them.
	sink := &liveSink{l: l, conv: NewConverter(rate, channels)}
	go l.work(mdl)
	return sink, nil
}

type liveSink struct {
	l    *livestream
	conv *Converter
}

// Write takes interleaved f32le samples at the sink's rate. It never blocks on
// recognition.
func (s *liveSink) Write(pcm []byte) (int, error) {
	s.l.push(s.conv.Feed(f32le(pcm)))
	return len(pcm), nil
}

// Close flushes the converter, publishes the last revision and waits for the
// recognizer to be freed.
func (s *liveSink) Close() error {
	s.l.push(s.conv.Flush())
	s.l.close()
	return nil
}

// push hands samples to the owner goroutine, or drops them when live text is
// already behind. It never waits: the queue is bounded by audio duration and by
// capacity, and either bound being hit drops the buffer. Samples are copied
// because the caller reuses its buffer.
func (l *livestream) push(samples []float32) {
	if len(samples) == 0 {
		return
	}
	ms := int64(len(samples)) * 1000 / 16000
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	fits := l.queued+ms <= liveQueueAudio
	if fits {
		l.queued += ms
	}
	l.mu.Unlock()
	if fits {
		select {
		case l.queue <- samples:
			return
		default:
		}
		l.mu.Lock()
		l.queued -= ms
		l.mu.Unlock()
	}
	l.mu.Lock()
	l.dropped += ms
	warn := !l.warned && l.dropped >= liveWarnAudio
	if warn {
		l.warned = true
	}
	l.mu.Unlock()
	if warn && l.emit != nil {
		l.emit(LiveSubtitle{Warn: "Live text is behind the recording; it catches up when the audio pauses"})
	}
}

// close marks the input finished once and waits for the recognizer to go.
func (l *livestream) close() {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		<-l.done
		return
	}
	l.closed = true
	l.mu.Unlock()
	close(l.queue)
	<-l.done
}

// work owns the recognizer and the stream: every native call happens here.
func (l *livestream) work(mdl *models.ASRModel) {
	defer close(l.done)
	if err := l.run(mdl); err != nil && l.emit != nil {
		l.emit(LiveSubtitle{Error: err.Error()})
	}
}

func (l *livestream) run(mdl *models.ASRModel) error {
	st, err := l.open(*mdl)
	if err != nil {
		return err
	}
	defer st.close()
	// A provisional decode waits while audio is still queued for the
	// recognizer: only the lines' ends must keep up.
	st.behind = func() bool { return len(l.queue) >= liveBehind }
	for samples := range l.queue {
		l.mu.Lock()
		l.queued -= int64(len(samples)) * 1000 / 16000
		l.mu.Unlock()
		l.publish(st.feed(samples))
	}
	// The queue was closed after the sink flushed its converter. Decode the last
	// of the audio, so the final line has every word.
	l.publish(st.finish())
	return nil
}

// publish sends the revisions the stream made, in order.
func (l *livestream) publish(subs []LiveSubtitle) {
	for _, sub := range subs {
		if l.emit != nil {
			l.emit(sub)
		}
	}
}

// BroadcastLive sends a live subtitle to the pages of the app.
func BroadcastLive(sub LiveSubtitle) { LiveEvent.Broadcast(sub) }

// f32le decodes interleaved little-endian float samples.
func f32le(b []byte) []float32 {
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

// How live audio becomes lines. Loudness tells where speech is; while it goes
// on, the utterance so far is decoded again every liveStep and the words two
// decodes in a row agree on show as the provisional line. The line is made
// final at a pause of liveGap, at the end of a sentence with more speech after
// it, or at liveLongest, whichever comes first. Every value is in 16 kHz
// samples.
const (
	liveWindow   = 512              // what one loudness decision covers, 32 ms
	livePreroll  = 16000 * 2 / 5    // kept before the first loud window, a word's onset
	liveMinVoice = 16000 / 4        // loud audio an utterance needs to be decoded at all
	liveStep     = 16000 * 2 / 5    // between provisional decodes
	liveGap      = 16000 * 38 / 100 // quiet that ends an utterance (380 ms)
	liveLongest  = 16000 * 6        // an utterance longer than this is cut (6 s)
	liveBehind   = 8                // queued buffers at which a provisional decode may be deferred
	liveMaxSkip  = 16000 * 6 / 5    // max audio skipped while behind before forcing a decode (1.2 s)
)

// piece is one recognized token and where it starts, in seconds from the
// start of the audio it was decoded from.
type piece struct {
	text string
	at   float64
}

// streamer cuts one recording's audio into utterances and recognizes them
// with one offline recognizer, on the recording's timeline.
type streamer struct {
	decode func([]float32) []piece // recognizes one stretch of audio
	give   func()                  // returns the pooled recognizer
	behind func() bool             // whether the recognizer is behind the audio
	// voice tells whether one window holds speech: Silero VAD's answer when
	// its model is installed, else nil, and loudness decides (silent).
	voice    func([]float32) bool
	vadClose func()

	audio   []float32 // audio from base on
	base    int64     // the recording's sample at audio[0]
	total   int64     // samples fed
	stepped int64     // samples whose loudness is decided

	open       bool
	start      int64 // where the open utterance begins
	lastLoud   int64 // where the last loud window ended
	loud       int64 // loud samples in the open utterance
	decoded    int64 // where the last provisional step ran
	lastDecode int64 // where the last actual provisional decode ran
	last       []piece
	agreed     []piece
	utterance  int64 // 1 for the first utterance, then counting up
	published  LiveSubtitle
}

// newStreamer borrows a recognizer from the dedicated live pool (2 threads,
// isolated from offline transcription) so live subtitles and recording preview
// captions share one lean worker without competing with background offline jobs.
func (s *Service) newStreamer(mdl models.ASRModel) (*streamer, error) {
	// Release any idle offline worker before spawning the live worker so both
	// model copies do not stay resident simultaneously.
	s.pool.freeIfIdle()
	lang := s.defaultLanguage()
	rec, give, err := s.livePool.borrow(mdl, lang)
	if err != nil {
		return nil, fmt.Errorf("sherpa-onnx could not load the model in %s: %w", mdl.Dir, err)
	}
	st := &streamer{decode: offlineDecoder(rec, streamLanguage(mdl.Kind, lang)), give: give, utterance: 1}
	if path := s.VADModel(); path != "" {
		// Silero hears the pauses between sentences under music, which
		// loudness cannot: there every line ran to liveLongest. Voice is on
		// after two windows and off after three, as Tomoru has it; liveGap
		// still decides when a pause ends a line. A threshold of 0.6 rather
		// than Silero's 0.5 cut lines under loud music a third more often
		// and changed nothing over speech alone (0.7 was later and worse).
		if vad := s.livePool.openVAD(path); vad != nil {
			st.voice = func(w []float32) bool {
				if speech, err := vad.Accept(w); err == nil && len(speech) > 0 {
					return speech[0]
				}
				return !silent(w)
			}
			st.vadClose = vad.Close
		}
	}
	return st, nil
}

// offlineDecoder recognizes a stretch of audio with a fresh stream of rec.
func offlineDecoder(rec recognizer, optLang string) func([]float32) []piece {
	return func(samples []float32) []piece {
		results, err := rec.DecodeBatch(16000, optLang, [][]float32{samples})
		if err != nil || len(results) == 0 {
			return nil
		}
		res := results[0]
		if len(res.Tokens) == 0 {
			if text := strings.TrimSpace(res.Text); text != "" {
				return []piece{{text: text}}
			}
			return nil
		}
		out := make([]piece, len(res.Tokens))
		for i, t := range res.Tokens {
			out[i].text = t
			if len(res.Stamps) == len(res.Tokens) {
				out[i].at = res.Stamps[i]
			}
		}
		return out
	}
}

// feed takes mono 16 kHz samples and returns the revisions they made.
func (s *streamer) feed(samples []float32) []LiveSubtitle {
	s.audio = append(s.audio, samples...)
	s.total += int64(len(samples))
	var out []LiveSubtitle
	for s.total-s.stepped >= liveWindow {
		at := s.stepped - s.base
		window := s.audio[at : at+liveWindow]
		loud := !silent(window)
		if s.voice != nil {
			loud = s.voice(window)
		}
		s.stepped += liveWindow
		out = append(out, s.step(loud)...)
	}
	return out
}

// step moves the utterance on by one window of loudness.
func (s *streamer) step(loud bool) []LiveSubtitle {
	if loud {
		s.lastLoud = s.stepped
	}
	if !s.open {
		if !loud {
			// Only the preroll is kept while nobody speaks.
			if keep := int64(livePreroll + liveWindow); s.stepped-s.base > 2*keep {
				s.cut(s.stepped - keep)
			}
			return nil
		}
		s.open, s.loud = true, liveWindow
		s.start = max(s.base, s.stepped-liveWindow-livePreroll)
		s.decoded, s.lastDecode = s.stepped, s.stepped
		s.last, s.agreed = nil, nil
		return nil
	}
	if loud {
		s.loud += liveWindow
	}
	switch {
	case s.stepped-s.lastLoud >= liveGap:
		return s.final(s.stepped)
	case s.stepped-s.start >= liveLongest:
		return s.long()
	case s.stepped-s.decoded >= liveStep:
		s.decoded = s.stepped
		if s.loud < liveMinVoice {
			return nil
		}
		if s.behind != nil && s.behind() && s.stepped-s.lastDecode < liveMaxSkip {
			return nil
		}
		s.lastDecode = s.stepped
		cur := s.decodeRange(s.start, s.stepped)
		agreed := s.settle(cur)
		if n := sentences(agreed); n > 0 {
			return s.split(agreed, n, s.start+int64((agreed[n-1].at+agreed[n].at)/2*16000))
		}
		// Speech that runs on without a full stop or a pause is cut where a
		// line is full, at a comma or between words, and goes on from there.
		if n := clauseCutAt(agreed, liveMaxWidth); n > 0 {
			return s.split(agreed, n, s.start+int64(agreed[n].at*16000))
		}
		// If an early unstable token froze settle() while the recognizer's
		// current hypothesis already exceeds a full line, split on cur so the
		// caption never stalls silently until liveLongest.
		if cells(joinPieces(cur)) > liveMaxWidth {
			if n := sentences(cur); n > 0 {
				return s.split(cur, n, s.start+int64((cur[n-1].at+cur[n].at)/2*16000))
			}
			if n := clauseCutAt(cur, liveMaxWidth); n > 0 {
				return s.split(cur, n, s.start+int64(cur[n].at*16000))
			}
		}
		return s.revision(agreed, s.stepped, false)
	}
	return nil
}

// finish makes the open utterance final, decoding all of the audio left.
func (s *streamer) finish() []LiveSubtitle {
	if !s.open {
		return nil
	}
	return s.final(s.total)
}

// final ends the open utterance at end. An utterance that was hardly loud,
// a click or a cough, is dropped without a decode.
func (s *streamer) final(end int64) []LiveSubtitle {
	var out []LiveSubtitle
	if s.loud >= liveMinVoice {
		out = s.commit(s.decodeRange(s.start, end), end, false)
	} else {
		s.cut(end)
	}
	s.open, s.last, s.agreed = false, nil, nil
	return out
}

// long cuts an utterance that ran past liveLongest before its last word,
// which may still be going on, and goes on from there.
func (s *streamer) long() []LiveSubtitle {
	pieces := s.decodeRange(s.start, s.stepped)
	end := s.stepped
	if n := len(pieces); n > 1 {
		end = s.start + int64(pieces[n-1].at*16000)
		pieces = pieces[:n-1]
	}
	return s.commit(pieces, end, true)
}

// commit publishes pieces as the final revision of the current utterance,
// which ends at end, and starts the next one there; still marks speech that
// goes on. Pieces too wide for one line become several, each its own
// utterance, cut as clauseCut cuts them.
func (s *streamer) commit(pieces []piece, end int64, still bool) []LiveSubtitle {
	var out []LiveSubtitle
	for n := clauseCutAt(pieces, liveMaxWidth); n > 0; n = clauseCutAt(pieces, liveMaxWidth) {
		out = append(out, s.finalLine(pieces[:n], s.start+int64(pieces[n].at*16000))...)
		pieces = pieces[n:]
	}
	out = append(out, s.finalLine(pieces, end)...)
	s.cut(end)
	if still {
		s.start, s.decoded, s.lastDecode = end, s.stepped, s.stepped
		s.last, s.agreed = nil, nil
	}
	return out
}

// split makes the first n agreed pieces a final line ending at end, and the
// next utterance start there with the rest, shown at once: two decodes agreed
// on those words already, and making them agree again hid the words on screen
// for two decodes.
func (s *streamer) split(agreed []piece, n int, end int64) []LiveSubtitle {
	end = min(max(end, s.start), s.stepped)
	rest, shift := slices.Clone(agreed[n:]), float64(end-s.start)/16000
	out := s.commit(agreed[:n], end, true)
	for i := range rest {
		rest[i].at = max(0, rest[i].at-shift)
	}
	s.last, s.agreed = rest, rest
	return append(out, s.revision(rest, s.stepped, false)...)
}

// finalLine publishes pieces as the final revision of the current utterance,
// ending at end, and moves on to the next utterance.
func (s *streamer) finalLine(pieces []piece, end int64) []LiveSubtitle {
	out := s.revision(pieces, end, true)
	if len(out) > 0 {
		s.utterance++
		s.published = LiveSubtitle{}
	}
	return out
}

// revision is the current utterance as pieces recognized from its start up
// to end, or nothing when it has no text or did not change.
func (s *streamer) revision(pieces []piece, end int64, final bool) []LiveSubtitle {
	text := tidy(joinPieces(pieces))
	if !hasSpeech(text) {
		return nil
	}
	startMs, endMs := s.start*1000/16000, end*1000/16000
	if len(pieces) > 0 {
		startMs += int64(pieces[0].at * 1000)
	}
	endMs = max(endMs, startMs+utteranceTailMs)
	sub := LiveSubtitle{Utterance: s.utterance, StartMs: startMs, EndMs: endMs, Text: text, Final: final}
	if sub == s.published {
		return nil
	}
	s.published = sub
	return []LiveSubtitle{sub}
}

// settle keeps the words the last two decodes agree on, which a further
// decode is unlikely to change: the provisional line then grows rather than
// flickers.
func (s *streamer) settle(cur []piece) []piece {
	if s.last != nil {
		n := 0
		for n < len(s.last) && n < len(cur) && s.last[n].text == cur[n].text {
			n++
		}
		if n >= len(s.agreed) {
			s.agreed = slices.Clone(cur[:n])
		}
	}
	s.last = cur
	return s.agreed
}

// sentences is how many pieces make up the whole sentences in ps that have
// more speech after them, 0 for none.
func sentences(ps []piece) int {
	n := 0
	for i := 1; i+1 < len(ps); i++ {
		if strings.ContainsAny(strings.TrimSpace(ps[i].text), "。．.！!？?") &&
			hasSpeech(joinPieces(ps[:i])) && hasSpeech(joinPieces(ps[i+1:])) {
			n = i + 1
		}
	}
	return n
}

func (s *streamer) decodeRange(from, to int64) []piece {
	if to <= from {
		return nil
	}
	return s.decode(s.audio[from-s.base : to-s.base])
}

// cut forgets the audio before the recording's sample to.
func (s *streamer) cut(to int64) {
	s.audio = append(s.audio[:0], s.audio[to-s.base:]...)
	s.base = to
}

// close frees the voice detector and gives the recognizer back to the pool,
// which decides when the model is freed.
func (s *streamer) close() {
	if s.vadClose != nil {
		s.vadClose()
		s.vadClose = nil
	}
	if s.give != nil {
		s.give()
		s.give = nil
	}
}

func joinPieces(ps []piece) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.text)
	}
	return b.String()
}

func hasSpeech(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) >= 0
}

// silenceRMS is where a block counts as silence: about -50 dBFS, which is below
// any speech and above the dither of a quiet room. A recognizer runs over
// silence at the same cost as over speech, so skipping it is the difference
// between a live transcript that costs nothing while nobody talks and one that
// burns a core through a silent meeting.
const silenceRMS = 0.003

// silent reports whether a block of mono samples is quiet enough to skip.
func silent(samples []float32) bool {
	if len(samples) == 0 {
		return true
	}
	var sum float64
	for _, v := range samples {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum/float64(len(samples))) < silenceRMS
}

// tidy drops the spaces a recognizer leaves between the tokens of Chinese
// and Japanese, which are written without them, and keeps those of words.
func tidy(text string) string {
	rs := []rune(strings.TrimSpace(text))
	out := rs[:0:0]
	for i, r := range rs {
		if unicode.IsSpace(r) && (len(out) > 0 && unspaced(out[len(out)-1]) || i+1 < len(rs) && unspaced(rs[i+1]) || len(out) > 0 && unicode.IsSpace(out[len(out)-1])) {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// unspaced reports whether r is of a script, or the punctuation, written
// without spaces between words.
func unspaced(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) || r >= 0x3000 && r <= 0x303F || r >= 0xFF00 && r <= 0xFFEF
}

// offlineMaxWidth is the line width offline transcription uses when cutting
// long sentences. liveMaxWidth is tighter (30 CJK chars / 60 letters) so live
// subtitles finalize promptly and fit cleanly with their translation.
const (
	offlineMaxWidth = 90
	liveMaxWidth    = 60
)

// clauseCut cuts ps at offlineMaxWidth for offline transcript grouping.
func clauseCut(ps []piece) int {
	return clauseCutAt(ps, offlineMaxWidth)
}

// clauseCutAt is how many of ps make a line of their own when they are wider
// than maxWidth: up to the last comma (or other clause mark) that fits, or the
// last space between words, else at the widest gap between two tokens. A comma
// is preferred when what comes before it fills a third of the line. 0 when ps
// fit, or carry no times to find a gap by.
func clauseCutAt(ps []piece, maxWidth int) int {
	if cells(joinPieces(ps)) <= maxWidth {
		return 0
	}
	fits := 0
	for fits < len(ps) && cells(joinPieces(ps[:fits+1])) <= maxWidth {
		fits++
	}
	clause, word, breath := 0, 0, 0
	for i := 1; i <= fits && i < len(ps); i++ { // a cut before ps[i]
		if letters(joinPieces(ps[:i])) < 6 || !hasSpeech(joinPieces(ps[i:])) {
			continue
		}
		if gap := ps[i].at - ps[i-1].at; gap > 0 && (breath == 0 || gap >= ps[breath].at-ps[breath-1].at) {
			breath = i
		}
		prev := []rune(strings.TrimRightFunc(ps[i-1].text, unicode.IsSpace))
		if len(prev) > 0 && strings.ContainsRune("，、,；;：:。．.！!？?", prev[len(prev)-1]) {
			clause = i
		} else if next := ps[i].text; next != "" && unicode.IsSpace([]rune(next)[0]) && len(prev) > 0 && !unspaced(prev[len(prev)-1]) {
			word = i
		}
	}
	switch {
	case clause > 0 && cells(joinPieces(ps[:clause]))*3 >= maxWidth:
		return clause
	case word > 0:
		return word
	case clause > 0:
		return clause
	}
	// Chinese and Japanese often run a long while with no comma: the widest
	// gap between two tokens that fits is where the speaker drew breath.
	// Tomoru does not cut there, and such a line ran to liveLongest.
	return breath
}

// cells is how wide text shows: two cells for a wide character, one for any
// other, as a terminal counts them.
func cells(text string) int {
	n := 0
	for _, r := range text {
		switch {
		case unicode.IsSpace(r) && n == 0:
		case unspaced(r) || unicode.Is(unicode.Hangul, r):
			n += 2
		default:
			n++
		}
	}
	return n
}

// letters counts the letters and digits of text.
func letters(text string) int {
	n := 0
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			n++
		}
	}
	return n
}
