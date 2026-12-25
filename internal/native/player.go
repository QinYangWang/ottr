package native

import (
	"errors"
	"os"
	"time"

	"github.com/egoist/mygo/audio"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	vid "github.com/egoist/mygo/ui/video"

	// Audio formats the in-window player decodes itself, registered like
	// image formats. Video files play through ui/video's engine instead.
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	_ "github.com/egoist/mygo/audio/vorbis"

	"ottr/internal/library"
	"ottr/internal/native/kit"
	"ottr/internal/sysres"
)

type playback struct {
	id          int64
	video       *ui.VideoPlayer // engine video; its sound plays with the picture
	audio       *audio.Player   // audio-only media, decoded in Go
	loading     bool
	err         string
	at          time.Time
	offset      time.Duration
	paused      bool
	seeking     bool
	seekSeconds float64
}

func (a *App) closePlayback() {
	a.playbackGen++
	p := a.playback
	a.playback = playback{}
	if p.video != nil {
		p.video.Close()
		sysres.ScheduleReclaim(400 * time.Millisecond)
	}
	if p.audio != nil {
		p.audio.Close()
	}
}

func (a *App) togglePlayback(m library.Media) {
	if a.playback.loading {
		return
	}
	if a.playback.id != m.ID || a.playback.video == nil && a.playback.audio == nil {
		a.openPlayback(m)
		return
	}
	if a.playbackPlaying() {
		a.playback.offset = a.playbackPosition(m)
		a.playback.paused = true
		if a.playback.video != nil {
			a.playback.video.Pause()
		}
		if a.playback.audio != nil {
			a.playback.audio.Pause()
		}
		return
	}
	if !a.playback.paused {
		a.playback.offset = 0 // replay after the end
	}
	a.playback.at = time.Now()
	a.playback.paused = false
	if a.playback.video != nil {
		a.playback.video.Play()
	}
	if a.playback.audio != nil {
		a.playback.audio.Play()
	}
}

func (a *App) openPlayback(m library.Media) {
	a.openPlaybackAt(m, 0, true)
}

func (a *App) seekPlayback(m library.Media, position time.Duration) {
	if m.DurationMs <= 0 {
		return
	}
	position = max(0, min(position, time.Duration(m.DurationMs)*time.Millisecond))
	if a.playback.id == m.ID && a.playback.loading {
		a.playback.offset = position
		a.playback.seekSeconds = position.Seconds()
		a.playback.seeking = false
		return
	}
	if p := a.playback; p.id == m.ID && (p.video != nil || p.audio != nil) {
		// Both players seek natively and keep their play state.
		if p.video != nil {
			p.video.Seek(position)
		} else {
			p.audio.Seek(position)
		}
		a.playback.seeking = false
		a.playback.offset = position
		a.playback.seekSeconds = position.Seconds()
		a.playback.at = time.Now()
		return
	}
	a.openPlaybackAt(m, position, true)
}

func (a *App) openPlaybackAt(m library.Media, position time.Duration, resume bool) {
	a.closePlayback()
	duration := time.Duration(m.DurationMs) * time.Millisecond
	position = max(0, min(position, duration))
	a.playbackGen++
	gen := a.playbackGen
	a.playback = playback{id: m.ID, loading: true, offset: position, seekSeconds: position.Seconds(), paused: !resume}
	go func() {
		var video *ui.VideoPlayer
		var sound *audio.Player
		var err error
		if m.HasVideo {
			video, err = vid.Open(m.Path)
		} else if m.HasAudio {
			var f *os.File
			f, err = os.Open(m.Path)
			if err == nil {
				sound, err = audio.OpenStream(f)
				if err != nil {
					f.Close()
					// The Go decoders refuse HE-AAC: the system's engine,
					// which plays video, plays the sound alone too.
					video, err = vid.Open(m.Path)
				}
			}
		} else {
			err = errNoPlayableStream
		}
		if err != nil {
			a.update(func() { a.playbackFailed(gen, m.ID, err) })
			return
		}
		a.update(func() {
			if gen != a.playbackGen || a.sel != m.ID {
				if video != nil {
					video.Close()
				}
				if sound != nil {
					sound.Close()
				}
				return
			}
			position := a.playback.offset
			a.playback = playback{id: m.ID, video: video, audio: sound, offset: position, seekSeconds: position.Seconds(), paused: !resume}
			a.applyVolume() // the level and mute chosen hold for the next media too
			if video != nil {
				// The live video player replaces the pre-play poster; drop it
				// (keeping posterID so ensurePoster does not reload it).
				a.poster = nil
				if position > 0 {
					video.Seek(position)
				}
				if resume {
					video.Play()
				} else {
					video.Pause()
				}
			}
			if sound != nil {
				if position > 0 {
					sound.Seek(position)
				}
				if resume {
					sound.Play()
				}
			}
		})
	}()
}

// errNoPlayableStream marks media whose container has neither a video nor a
// decodable audio stream.
var errNoPlayableStream = errors.New("no playable audio or video stream")

// playbackError is why the open media cannot play: the open-time failure, or
// the engine's once it reports one (an unsupported codec, a broken file).
func (a *App) playbackError() string {
	if a.playback.err != "" {
		return a.playback.err
	}
	if a.playback.video != nil {
		if err := a.playback.video.Err(); err != nil {
			return err.Error()
		}
	}
	return ""
}

func (a *App) playbackFailed(gen int64, id int64, err error) {
	if gen != a.playbackGen {
		return
	}
	// The position asked for stays, for when the media plays again.
	a.playback = playback{id: id, err: err.Error(), offset: a.playback.offset, seekSeconds: a.playback.seekSeconds}
}

func (a *App) playbackPosition(m library.Media) time.Duration {
	p := a.playback
	duration := time.Duration(m.DurationMs) * time.Millisecond
	// The players know their own position; the offset math is the fallback
	// for a video whose engine has not produced its first frame yet.
	if p.video != nil && (p.video.Ready() || !m.HasVideo) { // sound alone has no picture to be ready with
		return min(p.video.Position(), duration)
	}
	if p.audio != nil {
		return min(p.audio.Position(), duration)
	}
	if p.paused {
		return min(p.offset, duration)
	}
	if p.video != nil && !p.video.Playing() || p.audio != nil && !p.audio.Playing() && !p.paused {
		return duration
	}
	if p.at.IsZero() {
		return min(p.offset, duration)
	}
	return min(p.offset+time.Since(p.at), duration)
}

func (a *App) playbackPlaying() bool {
	if a.playback.video != nil {
		return a.playback.video.Playing()
	}
	return a.playback.audio != nil && a.playback.audio.Playing()
}

// nativePlayerStage is the media on its dark ground. The seek bar, split into
// the summary's chapters, and the transport lie over the bottom of the
// picture while the pointer is over it (or a seek is under way).
func (a *App) nativePlayerStage(t *ui.Theme, m library.Media) {
	p := pal(t)
	a.ensurePoster(m)
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(12)).Children(func() {
		a.playerSurface(t, m, false)
		if errText := a.playbackError(); a.playback.id == m.ID && errText != "" {
			ui.Text(errText).Style(s.FontSize(12), s.TextColor(p.Label3), s.SingleLine(true), s.MinWidth(0)).
				Tooltip(errText)
		}
	})
}

// fullScreenPlayer is the open media's player alone, filling the window the
// screen has become; Escape, or its own button, brings the page back.
func (a *App) fullScreenPlayer(t *ui.Theme, m library.Media) {
	a.ensurePoster(m)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGB(0, 0, 0))).Children(func() { a.playerSurface(t, m, true) })
	ui.Shortcut(0, ui.KeyEscape, func() {
		a.exitFullScreen()
	})
}

// enterFullScreen shows the player alone and makes the window the screen.
func (a *App) enterFullScreen() {
	a.videoFull = true
	if a.win != nil {
		a.win.SetFullScreen(true)
	}
}

// exitFullScreen puts the page back, and the window as it was.
func (a *App) exitFullScreen() {
	a.videoFull = false
	if a.win != nil && a.win.IsFullScreen() {
		a.win.SetFullScreen(false)
	}
}

// playerSurface is the picture with its controls over it: on the page at the
// media's shape with rounded corners, or filling the screen.
func (a *App) playerSurface(t *ui.Theme, m library.Media, full bool) {
	p := pal(t)
	stage := ui.Column().Label(a.tr("Player")).Style(s.Overflow(s.Clip), s.Background(p.Media), s.Align(s.Center), s.Justify(s.Center))
	if full {
		stage.Style(s.Width(s.Fill), s.Height(s.Fill))
	} else {
		ratio := float32(16.0 / 9.0)
		if m.Width > 0 && m.Height > 0 {
			ratio = float32(m.Width) / float32(m.Height)
		}
		winW, winH := winSize()
		reserve := float32(40)
		if m.DurationMs > 0 && m.Source != "screenshot" {
			reserve = 232 // leave room for the waveform timeline below
		}
		maxH := max(winH-TitleBarHeight-kit.ToolbarHeight-reserve, 220)
		if winW < stackPlayerBelow {
			maxH = winH * 0.35
			if winW >= narrowMaxWidth {
				maxH = min(maxH, winH-420)
			}
		}
		stage.Style(s.Width(s.Fill), s.AspectRatio(ratio), s.MaxHeight(maxH), s.Radius(kit.RadiusCard))
	}
	// The controls fit the width the stage is laid out at.
	stage.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W != a.playerStageW {
			a.playerStageW = r.W
			kit.ChangedIn(a)
		}
	})
	controls := m.Source != "screenshot" && (kit.Hovered(stage, "stage") || a.playback.seeking)
	stage.Children(func() {
		switch {
		case a.playback.id == m.ID && a.playback.video != nil && !m.HasVideo:
			// Sound through the engine: it plays while a Video shows it, so
			// one the size of a pixel sits under the waveform.
			ui.Video(a.playback.video).Style(s.Width(1), s.Height(1), s.Position(s.Absolute))
			ui.Icon(iconWaveform).Style(s.FontSize(28), s.TextColor(onMedia()), s.Opacity(0.6))
		case a.playback.id == m.ID && a.playback.video != nil:
			ui.Video(a.playback.video).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
		case m.Source == "screenshot":
			if picture := a.stagePicture(m); picture != nil {
				ui.Image(picture).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
			} else {
				ui.Icon(iconImage).Style(s.FontSize(28), s.TextColor(onMedia()), s.Opacity(0.6))
			}
		case !m.HasVideo:
			ui.Icon(iconWaveform).Style(s.FontSize(28), s.TextColor(onMedia()), s.Opacity(0.6))
		case a.playback.loading && a.playback.id == m.ID:
			ui.Column().Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				spinner(t, a.tr("Loading"), 20).Style(s.TextColor(onMedia()))
				ui.Text(a.tr("Loading…")).Style(s.FontSize(12), s.TextColor(onMedia()))
			})
		default:
			picture := a.stagePicture(m)
			if picture != nil {
				ui.Image(picture).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
			}
			play := ui.ButtonBase().Key("stage-play").Label(a.tr("Play")).Tooltip(a.tr("Play in Ottr")).Style(s.Width(56), s.Height(56), s.Radius(28), s.Align(s.Center), s.Justify(s.Center), s.Background(s.RGBA(0, 0, 0, 0.56)), s.Cursor(s.CursorPointer))
			if picture != nil {
				play.Style(s.Attach(s.AnchorCenter, s.AnchorCenter))
			}
			play.Children(func() { ui.Icon(iconStartSolid).Style(s.FontSize(24), s.TextColor(onMedia())) })
			play.Style(s.Hover(s.Background(s.RGBA(0, 0, 0, 0.74))))
			play.OnClick(func() {
				defer kit.Changed()

				a.togglePlayback(m)
			})
		}
		if full && len(a.segs) > 0 {
			a.fullScreenSubtitleOverlay(m, controls)
		}
		if controls {
			ui.Column().Key("transport").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Padding(36, 12, 8, 12), s.Gap(2), ui.GradientFill(ui.LinearGradient{From: s.RGBA(0, 0, 0, 0), To: s.RGBA(0, 0, 0, 0.7), Angle: 180})).Children(func() {
				a.playbackSeekSlider(t, m)
				a.playbackControls(t, m, a.playerStageW)
			})
		}
	})
}

// fullScreenSubtitleOverlay renders the active subtitle line cleanly above the
// bottom transport bar in fullscreen playback so it never collides with controls.
func (a *App) fullScreenSubtitleOverlay(m library.Media, controlsVisible bool) {
	activeID := a.activeSegment(m)
	if activeID == 0 {
		return
	}
	var text, translated string
	for _, seg := range a.segs {
		if seg.ID == activeID {
			text = seg.Text
			break
		}
	}
	if text == "" {
		return
	}
	for _, seg := range a.trans.Segments {
		if seg.SegmentID == activeID {
			if seg.OriginalText != "" {
				text = seg.OriginalText
			}
			if a.showTranslation {
				translated = seg.TranslatedText
			}
			break
		}
	}
	bottom := float32(28)
	if controlsVisible {
		bottom = 92
	}
	ui.Row().Style(s.Position(s.Absolute), s.Left(24), s.Right(24), s.Bottom(bottom), s.Justify(s.Center)).Children(func() {
		ui.Column().Style(s.MaxWidth(820), s.Padding(10, 18), s.Gap(4), s.Radius(kit.RadiusCard), s.Background(s.RGBA(0, 0, 0, 0.68)), s.Align(s.Center)).Children(func() {
			ui.Text(text).Style(s.FontSize(18), s.FontWeight(500), s.TextColor(onMedia()))
			if translated != "" {
				ui.Text(translated).Style(s.FontSize(15), s.TextColor(s.Hex("#FFD60A")))
			}
		})
	})
}

// overlayButton is a 32px icon over the picture, in white; on marks a switch
// that is set.
func overlayButton(icon *ui.SVG, label string, on bool, onClick func()) ui.Element {
	b := kit.ButtonShell(label).Style(s.Width(32), s.Height(32))
	switch {
	case on:
		b.Style(s.Background(s.RGBA(255, 255, 255, 0.24)))
	default:
		b.Style(s.Hover(s.Background(s.RGBA(255, 255, 255, 0.16))))
	}
	b.Children(func() { ui.Icon(icon).Style(s.FontSize(16), s.TextColor(onMedia())) })
	b.OnClick(func() {
		defer kit.Changed()
		if onClick != nil {
			onClick()
		}
	})
	return b
}

// playbackControls is the transport over the picture: play, ten seconds back
// and on, the clock, and on the right the translation under lines, mute and
// the volume, and full screen. width is the picture's, as last laid out: a
// narrow one keeps play, the position, the sound and full screen, which fit.
func (a *App) playbackControls(t *ui.Theme, m library.Media, width float32) {
	p := pal(t)
	compact := width > 0 && width < 440
	ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
		label, icon := a.tr("Play"), iconPlay
		if a.playback.id == m.ID && a.playbackPlaying() {
			label, icon = a.tr("Pause"), iconPause
		}
		play := kit.ButtonShell(label).Style(s.Width(36), s.Height(36)).Style(s.Background(p.Btn)).Style(s.TextColor(p.BtnInk))
		play.Children(func() { ui.Icon(icon).Style(s.FontSize(16)) })
		play.OnClick(func() {
			defer kit.Changed()

			a.togglePlayback(m)
		})
		ui.Box().Style(s.Width(4))
		if !compact {
			overlayButton(iconSkipBack, a.tr("Back 10 seconds"), false, func() {
				a.seekPlayback(m, a.playbackPosition(m)-10*time.Second)
			})
			overlayButton(iconSkipForward, a.tr("Forward 10 seconds"), false, func() {
				a.seekPlayback(m, a.playbackPosition(m)+10*time.Second)
			})
		}
		ui.Row().Style(s.Gap(6), s.Padding(0, 6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(fmtDuration(a.playbackPosition(m).Milliseconds())).Style(s.FontFeatures("tnum"), s.FontSize(13), s.FontWeight(500), s.TextColor(onMedia()))
			if !compact {
				ui.Text("/").Style(s.FontSize(13), s.TextColor(onMedia()), s.Opacity(0.5))
				ui.Text(fmtDuration(m.DurationMs)).Style(s.FontFeatures("tnum"), s.FontSize(13), s.TextColor(onMedia()), s.Opacity(0.75))
			}
		})
		ui.Spacer()
		if len(a.segs) > 0 && !compact {
			overlayButton(iconCaptions, a.tr("Show translation"), a.showTranslation, func() {
				a.setTranslationVisible(m, !a.showTranslation)
			})
		}
		volumeIcon, volumeLabel := iconSpeaker, a.tr("Mute")
		if a.muted {
			volumeIcon, volumeLabel = iconVolumeX, a.tr("Unmute")
		} else if a.level() == 0 {
			volumeIcon = iconVolumeX
		}
		overlayButton(volumeIcon, volumeLabel, false, a.toggleMute)
		sliderWidth := float32(72)
		if compact {
			sliderWidth = 56
		}
		a.volumeSlider(sliderWidth)
		if a.videoFull {
			overlayButton(iconExitFull, a.tr("Exit full screen"), false, a.exitFullScreen)
		} else {
			overlayButton(iconFullscreen, a.tr("Enter full screen"), false, a.enterFullScreen)
		}
	})
}

// toggleMute silences the player, or gives it its level back.
func (a *App) toggleMute() {
	a.muted = !a.muted
	a.applyVolume()
}

// level is the player's volume, 0 to 1: full until the slider sets it.
func (a *App) level() float64 {
	if !a.volumeSet {
		return 1
	}
	return a.volume
}

// setVolume sets the player's level; turning it up also unmutes.
func (a *App) setVolume(v float64) {
	a.volume, a.volumeSet = min(max(v, 0), 1), true
	if a.volume > 0 {
		a.muted = false
	}
	a.applyVolume()
}

// applyVolume hands the level and the mute to the player open. Engine video
// plays its own sound, outside the audio mixer, so each player is told
// itself; the mixer's global volume is left alone.
func (a *App) applyVolume() {
	if a.playback.video != nil {
		a.playback.video.SetVolume(a.level()).SetMuted(a.muted)
	}
	if a.playback.audio != nil {
		level := a.level()
		if a.muted {
			level = 0
		}
		a.playback.audio.SetVolume(level)
	}
}

// volumeSlider is the player's level beside the speaker: white over the
// picture, and empty while muted.
func (a *App) volumeSlider(width float32) {
	level := a.level()
	sig, changed := kit.Value(&level, "volume")
	slider := ui.SliderBase(sig, 0, 1).Label(a.tr("Volume")).Style(s.Width(width), s.Height(16), s.NoShrink(true), s.Margin(0, 6, 0, 0), s.Cursor(s.CursorPointer))
	muted := a.muted
	slider.Draw(func(pt *ui.Painter, r ui.Rect) {
		shown := float32(sig.Peek())
		if muted {
			shown = 0
		}
		y := r.Y + r.H/2 - 2
		pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: 4}, s.RGBA(255, 255, 255, 0.3), 2)
		pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W * shown, H: 4}, s.RGB(255, 255, 255), 2)
		pt.Fill(ui.Rect{X: r.X + r.W*shown - 5, Y: r.Y + r.H/2 - 5, W: 10, H: 10}, s.RGB(255, 255, 255), 5)
	})
	kit.RepaintOn(slider, sig)
	if changed {
		a.setVolume(level)
	}
}

// playbackSeekSlider is the seek bar: the summary's chapters as segments with
// gaps between them, what has played in ink, amber ticks where the search
// found something, and the amber playhead. Changed moves the thumb at once;
// release seeks.
func (a *App) playbackSeekSlider(t *ui.Theme, m library.Media) {
	if m.DurationMs <= 0 {
		return
	}
	p := pal(t)
	if !a.playback.seeking {
		a.playback.seekSeconds = a.playbackPosition(m).Seconds()
	}
	duration := float64(m.DurationMs) / 1000
	seek, changed := kit.Value(&a.playback.seekSeconds, "seek")
	slider := ui.SliderBase(seek, 0, duration).
		Label(a.tr("Playback position")).Style(s.Width(s.Fill), s.MinWidth(60), s.Height(16), s.Cursor(s.CursorPointer))
	slider.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress {
			a.playback.seeking = true
		}
	})
	var cuts []float32
	for _, ch := range a.sum.Chapters {
		if ch.StartMs > 0 && ch.StartMs < m.DurationMs {
			cuts = append(cuts, float32(ch.StartMs)/float32(m.DurationMs))
		}
	}
	var ticks []float32
	for _, id := range a.searchHits() {
		for _, seg := range a.segs {
			if seg.ID == id {
				ticks = append(ticks, float32(seg.StartMs)/float32(m.DurationMs))
			}
		}
	}
	slider.Draw(func(pt *ui.Painter, r ui.Rect) {
		fraction := float32(seek.Peek() / duration)
		y := r.Y + r.H/2 - 2
		bounds := append([]float32{0}, cuts...)
		bounds = append(bounds, 1)
		for i := 0; i+1 < len(bounds); i++ {
			x0, x1 := r.X+r.W*bounds[i], r.X+r.W*bounds[i+1]
			if i > 0 {
				x0 += 1.5
			}
			if i+2 < len(bounds) {
				x1 -= 1.5
			}
			if x1 <= x0 {
				continue
			}
			pt.Fill(ui.Rect{X: x0, Y: y, W: x1 - x0, H: 4}, s.RGBA(255, 255, 255, 0.3), 2)
			played := min(r.X+r.W*fraction, x1)
			if played > x0 {
				pt.Fill(ui.Rect{X: x0, Y: y, W: played - x0, H: 4}, p.Accent, 2)
			}
		}
		for _, tick := range ticks {
			pt.Fill(ui.Rect{X: r.X + r.W*tick - 1, Y: r.Y + r.H/2 - 5, W: 3, H: 14}, p.Find, 1.5)
		}
		head := ui.Rect{X: r.X + r.W*fraction - 6, Y: r.Y + r.H/2 - 6, W: 12, H: 12}
		pt.Shadow(head, 6, 0, 1, 3, 0, s.RGBA(0, 0, 0, 0.3))
		pt.Fill(head, s.RGB(255, 255, 255), 6)
	})
	kit.RepaintOn(slider, seek)
	// The view is made anew once the press is let go, and seeks then.
	if changed || a.playback.seeking {
		a.playback.seeking = false
		a.seekPlayback(m, time.Duration(a.playback.seekSeconds*float64(time.Second)))
	}
}

// stagePicture is the still the player shows before it plays: the poster at
// its own size once it has loaded, the card's thumbnail until then.
func (a *App) stagePicture(m library.Media) *ui.Bitmap {
	if a.posterID == m.ID && a.poster != nil {
		return a.poster
	}
	return a.thumbs[m.ID]
}

// posterWidth bounds the player's still: enough for full-screen 1080p, and no
// 4K frame held in memory for it.
const posterWidth = 1920

// ensurePoster decodes the open media's still once, in the background, at its
// own size up to posterWidth: the card's thumbnail is 320px wide, and
// stretched over the player it blurs.
func (a *App) ensurePoster(m library.Media) {
	if a.posterID == m.ID || m.Source != "screenshot" && !m.HasVideo {
		return
	}
	a.posterID, a.poster = m.ID, nil
	go func() {
		img := stillOf(m)
		if img == nil {
			return
		}
		picture := scaleToWidth(img, posterWidth)
		a.update(func() {
			if a.posterID == m.ID {
				a.poster = ui.NewBitmap(picture)
			}
		})
	}()
}
