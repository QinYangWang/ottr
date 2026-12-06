package asr

import (
	"math"
	"strings"
	"testing"
)

// scripted recognizes one character of script per quarter second of audio, as
// if the speech were the script read at that pace.
func scripted(script string, calls *int) func([]float32) []piece {
	chars := []rune(script)
	return func(samples []float32) []piece {
		*calls++
		var out []piece
		for i := 0; i < len(samples)/4000 && i < len(chars); i++ {
			out = append(out, piece{text: string(chars[i]), at: float64(i) * 0.25})
		}
		return out
	}
}

func tone(seconds float64, amp float32) []float32 {
	out := make([]float32, int(seconds*16000))
	for i := range out {
		out[i] = amp * float32(math.Sin(float64(i)*2*math.Pi*220/16000))
	}
	return out
}

// feedAt feeds audio in 100 ms buffers, as capture does, and notes how much
// audio had been fed when each revision came.
func feedAt(st *streamer, audio []float32) (subs []LiveSubtitle, at []float64) {
	for i := 0; i < len(audio); i += 1600 {
		for _, sub := range st.feed(audio[i:min(i+1600, len(audio))]) {
			subs, at = append(subs, sub), append(at, float64(min(i+1600, len(audio)))/16000)
		}
	}
	for _, sub := range st.finish() {
		subs, at = append(subs, sub), append(at, float64(len(audio))/16000)
	}
	return subs, at
}

func TestLiveLineShowsWhileSpeechGoesOn(t *testing.T) {
	calls := 0
	st := &streamer{decode: scripted("今天天气很好。我们去公园吧", &calls), utterance: 1}
	audio := append(tone(0.5, 0), tone(4, 0.1)...)
	audio = append(audio, tone(1, 0)...)
	subs, at := feedAt(st, audio)
	if len(subs) == 0 || subs[0].Final {
		t.Fatalf("no provisional line before the first final: %+v", subs)
	}
	if at[0] > 0.5+1.2 {
		t.Errorf("the first words showed %.1f s into the audio, %.1f s after speech began", at[0], at[0]-0.5)
	}
	var finals []LiveSubtitle
	for i, sub := range subs {
		if sub.Final {
			finals = append(finals, sub)
			if len(finals) == 1 && at[i] >= 4.5 {
				t.Errorf("the first sentence waited for the pause: final at %.1f s", at[i])
			}
		}
	}
	if len(finals) < 2 || finals[0].Text != "今天天气很好。" {
		t.Fatalf("the first sentence was not its own final line: %+v", finals)
	}
	if finals[1].Utterance <= finals[0].Utterance {
		t.Errorf("the next line did not get a new utterance: %+v", finals)
	}
	if last := subs[len(subs)-1]; !last.Final {
		t.Errorf("the last revision is not final: %+v", last)
	}
}

func TestLiveIgnoresClicksAndSilence(t *testing.T) {
	calls := 0
	st := &streamer{decode: scripted("あ", &calls), utterance: 1}
	audio := append(tone(2, 0), tone(0.1, 0.2)...)
	audio = append(audio, tone(2, 0)...)
	if subs, _ := feedAt(st, audio); len(subs) != 0 || calls != 0 {
		t.Fatalf("a click made %d revisions with %d decodes", len(subs), calls)
	}
	if held := len(st.audio); held > 16000 {
		t.Errorf("%d samples of silence held", held)
	}
}

func TestLiveCutsLongSpeech(t *testing.T) {
	calls := 0
	st := &streamer{decode: scripted(strings.Repeat("あ", 100), &calls), utterance: 1}
	subs, at := feedAt(st, tone(20, 0.1))
	for i, sub := range subs {
		if sub.Final {
			if at[i] > 12.5 {
				t.Errorf("the first final came %.1f s in", at[i])
			}
			return
		}
	}
	t.Fatalf("no final line in 20 s of speech: %d revisions", len(subs))
}

func TestTidyDropsSpacesInsideCJK(t *testing.T) {
	for in, want := range map[string]string{
		"うち の 中学 は 50 円 の パン": "うちの中学は50円のパン",
		" hello  world. ":     "hello world.",
		"안녕 하세요":              "안녕 하세요",
		"开饭 时间 。":             "开饭时间。",
	} {
		if got := tidy(in); got != want {
			t.Errorf("tidy(%q) = %q, want %q", in, got, want)
		}
	}
}

// With a voice detector, lines end at the pauses it hears even where music
// keeps the audio loud throughout.
func TestLiveCutsWhereTheDetectorHearsAPause(t *testing.T) {
	calls := 0
	st := &streamer{decode: scripted("今天天气很好我们去公园吧", &calls), utterance: 1}
	fed := 0
	st.voice = func(w []float32) bool {
		fed += len(w)
		at := float64(fed) / 16000
		return at < 2 || at >= 3 // a second's pause from 2 s
	}
	subs, _ := feedAt(st, tone(5, 0.1))
	var finals []LiveSubtitle
	for _, sub := range subs {
		if sub.Final {
			finals = append(finals, sub)
		}
	}
	if len(finals) != 2 || finals[0].EndMs > 3000 || finals[1].StartMs < 2000 {
		t.Fatalf("the lines did not end at the pause: %+v", finals)
	}
}

func piecesOf(text string) []piece {
	var out []piece
	for i, r := range []rune(text) {
		out = append(out, piece{text: string(r), at: float64(i) * 0.2})
	}
	return out
}

func wordsOf(text string) []piece {
	var out []piece
	for i, w := range strings.SplitAfter(text, " ") {
		if i > 0 {
			w = " " + strings.TrimSuffix(w, " ")
		} else {
			w = strings.TrimSuffix(w, " ")
		}
		out = append(out, piece{text: w, at: float64(i) * 0.3})
	}
	return out
}

// A line too wide for the overlay is cut at its last comma that fits, or
// between words; one that fits, or has nowhere to cut, is left whole.
func TestClauseCut(t *testing.T) {
	ja := "食べ物だけじゃなくって、他のことも全部終わらせてからやるのが好きなんだけど、それでも今日はちょっと時間がなくて大変"
	if n := clauseCut(piecesOf(ja)); joinPieces(piecesOf(ja)[:n]) != "食べ物だけじゃなくって、他のことも全部終わらせてからやるのが好きなんだけど、" {
		t.Errorf("Japanese offline cut after %q", joinPieces(piecesOf(ja)[:n]))
	}
	if n := clauseCutAt(piecesOf(ja), liveMaxWidth); joinPieces(piecesOf(ja)[:n]) != "食べ物だけじゃなくって、" {
		t.Errorf("Japanese live cut after %q", joinPieces(piecesOf(ja)[:n]))
	}
	en := "so the export dialog is the last thing that is blocking the release and I think we should take it tomorrow morning together"
	ps := wordsOf(en)
	n := clauseCut(ps)
	if n == 0 || cells(joinPieces(ps[:n])) > offlineMaxWidth || strings.HasSuffix(joinPieces(ps[:n]), " ") {
		t.Errorf("English cut after %q", joinPieces(ps[:n]))
	}
	if n := clauseCut(piecesOf("短い文です。")); n != 0 {
		t.Errorf("a short line was cut after %d pieces", n)
	}
	// No comma: the cut goes where the speaker paused between two tokens.
	noComma := piecesOf(strings.Repeat("あ", 30) + strings.Repeat("い", 30))
	for i := 30; i < len(noComma); i++ {
		noComma[i].at += 0.5
	}
	if n := clauseCut(noComma); n != 30 {
		t.Errorf("a line with no comma was cut after %d pieces, not at the pause after 30", n)
	}
	untimed := piecesOf(strings.Repeat("あ", 60))
	for i := range untimed {
		untimed[i].at = 0
	}
	if n := clauseCut(untimed); n != 0 {
		t.Errorf("a line with no times was cut after %d pieces", n)
	}
}

// Speech that runs on without a pause or a full stop still comes in lines
// that fit, long before liveLongest.
func TestLiveCutsLongLinesAtCommas(t *testing.T) {
	calls := 0
	script := strings.Repeat("今日はいい天気ですね、", 12) // a comma every 11 characters, no full stop
	st := &streamer{decode: scripted(script, &calls), utterance: 1}
	st.voice = func([]float32) bool { return true }
	subs, at := feedAt(st, tone(14, 0.1))
	var first = -1.0
	for i, sub := range subs {
		if !sub.Final {
			continue
		}
		if first < 0 {
			first = at[i]
		}
		if w := cells(sub.Text); w > liveMaxWidth {
			t.Errorf("a final line is %d cells wide: %q", w, sub.Text)
		}
	}
	if first < 0 || first > 6.5 {
		t.Fatalf("the first line was final at %.1f s", first)
	}
}

// Even while the queue reports behind, provisional splits must still run
// periodically instead of stalling silently until liveLongest.
func TestLiveBehindDoesNotStallUntilLongest(t *testing.T) {
	calls := 0
	st := &streamer{
		decode:    scripted("今天天气很好。我们去公园吧，顺便买点咖啡回来", &calls),
		behind:    func() bool { return true },
		utterance: 1,
	}
	subs, at := feedAt(st, tone(5, 0.1))
	for i, sub := range subs {
		if sub.Final && sub.Text == "今天天气很好。" {
			if at[i] >= 5.0 {
				t.Errorf("sentence waited until end while behind: %.1f s", at[i])
			}
			return
		}
	}
	t.Fatalf("sentence did not split while behind: %+v", subs)
}

// An oscillating early token must not freeze settle() and stall long speech
// until liveLongest when the recognizer hypothesis already exceeds liveMaxWidth.
func TestLiveUnstableEarlyTokenStillSplits(t *testing.T) {
	toggle := false
	st := &streamer{
		decode: func(samples []float32) []piece {
			toggle = !toggle
			prefix := "大家好，"
			if toggle {
				prefix = "大家好"
			}
			body := "今天我们来看一下实时字幕的分句和翻译为什么会卡住然后直接跳过，我们马上修复它"
			rs := []rune(prefix + body)
			k := min(len(rs), len(samples)/2000)
			out := make([]piece, k)
			for i := 0; i < k; i++ {
				out[i] = piece{text: string(rs[i]), at: float64(i) * 0.125}
			}
			return out
		},
		voice:     func([]float32) bool { return true },
		utterance: 1,
	}
	subs, at := feedAt(st, tone(5.5, 0.1))
	for i, sub := range subs {
		if sub.Final && at[i] < 5.5 {
			return
		}
	}
	t.Fatalf("unstable early token stalled split until finish: %+v", subs)
}
