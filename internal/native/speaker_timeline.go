package native

import (
	"sort"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/library"
	"ottr/internal/native/kit"
)

// talker is one speaker of a transcript: who, how long they speak in all,
// and their turns, start and end in milliseconds.
type talker struct {
	id    int
	total int64
	turns [][2]int64
}

// talkersOf gathers the speakers of the transcript's lines, the one who
// speaks longest first. Lines no speaker owns are left out.
func talkersOf(segs []asr.Segment) []*talker {
	byID := map[int]*talker{}
	var order []*talker
	for _, s := range segs {
		if s.Speaker < 0 || s.EndMs <= s.StartMs {
			continue
		}
		tk := byID[s.Speaker]
		if tk == nil {
			tk = &talker{id: s.Speaker}
			byID[s.Speaker] = tk
			order = append(order, tk)
		}
		tk.total += s.EndMs - s.StartMs
		tk.turns = append(tk.turns, [2]int64{s.StartMs, s.EndMs})
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].total > order[j].total })
	return order
}

// speakerTimelines lists who speaks under the player, as Teams does, in a
// bordered card that scrolls: each speaker's avatar and name, edited in
// place, over a track of the whole recording with their turns in their
// colour.
func (a *App) speakerTimelines(t *ui.Theme, m library.Media) {
	talkers := talkersOf(a.segs)
	if m.DurationMs <= 0 || len(talkers) == 0 {
		return
	}
	p := pal(t)
	ui.Column().Label(a.tr("Speaking time")).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Radius(kit.RadiusPanel), style.BorderWidth(1), style.BorderColor(p.Separator), style.Background(p.Cell), style.Overflow(style.Clip)).Children(func() {
		kit.ScrollView("speaker_timeline/1").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(14, 16), style.Gap(14)).Children(func() { a.talkerRows(t, m, talkers) })
		})
	})
}

// talkerRows are the speakers' card's rows.
func (a *App) talkerRows(t *ui.Theme, m library.Media, talkers []*talker) {
	p := pal(t)
	track := p.Label.Mix(p.Window, 0.9)
	for _, tk := range talkers {
		name := a.transcript.SpeakerNames[tk.id]
		if name == "" {
			name = a.trf("Speaker %d", tk.id+1)
		}
		number := speakerNumber(name, tk.id)
		tint := kit.SpeakerColors[max(number-1, 0)%len(kit.SpeakerColors)]
		ui.Column().Key(tk.id).Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				kit.Avatar(number, speakerInitials(name, tk.id), 22)
				a.speakerName(t, "timeline-"+strconv.Itoa(tk.id), tk.id, name, 13, 500, p.Label)
			})
			ui.Box().Style(style.Width(style.Fill), style.Height(6)).Label(a.trf("%s speaking", name)).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(r, track, r.H/2)
				for _, turn := range tk.turns {
					x0 := r.X + r.W*float32(turn[0])/float32(m.DurationMs)
					x1 := r.X + r.W*float32(min(turn[1], m.DurationMs))/float32(m.DurationMs)
					pt.Fill(ui.Rect{X: x0, Y: r.Y, W: max(x1-x0, r.H), H: r.H}, tint, r.H/2)
				}
			})
		})
	}
}
