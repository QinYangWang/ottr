package native

import (
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/native/kit"
)

func (a *App) loadASRTuning() {
	a.asrTuningLoaded = true
	if a.ASR == nil {
		a.asrTuning = asr.DefaultTuning()
		a.asrTuningPresets = asr.BuiltinTuningPresets()
		return
	}
	a.asrTuning = a.ASR.GetTuning()
	a.asrTuningPresets = a.ASR.TuningPresets()
}

func (a *App) matchedTuningPreset() (asr.TuningPreset, bool) {
	if a.asrTuning.PresetID != "" {
		for _, p := range a.asrTuningPresets {
			if p.ID == a.asrTuning.PresetID && p.Tuning.SameValues(a.asrTuning) {
				return p, true
			}
		}
	}
	for _, p := range a.asrTuningPresets {
		if p.Tuning.SameValues(a.asrTuning) {
			return p, true
		}
	}
	return asr.TuningPreset{}, false
}

func (a *App) applyASRTuning(next asr.Tuning) {
	next = next.Normalized()
	// Snap PresetID if the parameters match a known preset, else mark custom.
	matchedID := ""
	if next.PresetID != "" {
		for _, p := range a.asrTuningPresets {
			if p.ID == next.PresetID && p.Tuning.SameValues(next) {
				matchedID = p.ID
				break
			}
		}
	}
	if matchedID == "" {
		for _, p := range a.asrTuningPresets {
			if p.Tuning.SameValues(next) {
				matchedID = p.ID
				break
			}
		}
	}
	next.PresetID = matchedID
	a.asrTuning = next
	if a.ASR == nil {
		return
	}
	svc := a.ASR
	go func() {
		saved, err := svc.SaveTuning(next)
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			a.asrTuning = saved
			if a.subtitling {
				a.restartSubtitles()
			}
		})
	}()
}

func (a *App) saveASRTuningPreset() {
	name := strings.TrimSpace(a.asrPresetNameInput)
	if name == "" || a.ASR == nil {
		return
	}
	t := a.asrTuning
	svc := a.ASR
	a.asrPresetNameInput = ""
	go func() {
		preset, err := svc.SaveCustomPreset(name, t)
		presets := svc.TuningPresets()
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			a.asrTuning = preset.Tuning
			a.asrTuningPresets = presets
		})
	}()
}

func (a *App) deleteASRTuningPreset(id string) {
	if a.ASR == nil || id == "" {
		return
	}
	svc := a.ASR
	go func() {
		err := svc.DeleteCustomPreset(id)
		presets := svc.TuningPresets()
		cur := svc.GetTuning()
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			a.asrTuningPresets = presets
			a.asrTuning = cur
		})
	}()
}

func tuningSlider(t *ui.Theme, label string, value *float64, lo, hi, step float64, readout string) bool {
	p := pal(t)
	changed := false
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		sig, edited := kit.Value(value, "tuning-"+label)
		changed = edited
		slider := ui.SliderBase(sig, lo, hi, ui.SliderOptions{Step: step}).Label(label).
			Style(s.Width(160), s.Height(22), s.Padding(0, 8), s.NoShrink(true), s.Cursor(s.CursorPointer))
		slider.Draw(func(pt *ui.Painter, r ui.Rect) {
			share := min(max(float32((sig.Peek()-lo)/(hi-lo)), 0), 1)
			x, w, y := r.X+8, r.W-16, r.Y+r.H/2-2
			pt.Fill(ui.Rect{X: x, Y: y, W: w, H: 4}, p.Separator2, 2)
			pt.Fill(ui.Rect{X: x, Y: y, W: w * share, H: 4}, p.Accent, 2)
			knob := ui.Rect{X: x + w*share - 8, Y: r.Y + r.H/2 - 8, W: 16, H: 16}
			pt.Shadow(knob, 8, 0, 1, 3, 0, s.RGBA(0, 0, 0, 0.25))
			pt.Fill(knob, s.RGB(255, 255, 255), 8)
		})
		kit.RepaintOn(slider, sig)
		mono(ui.Text(readout)).Style(s.FontSize(12), s.TextColor(p.Label2), s.MinWidth(56), s.NoShrink(true), s.SingleLine(true), s.TextAlign(s.End))
	})
	return changed
}

// asrAdvancedSettings renders the collapsible Advanced section on
// Settings › Speech for VAD gating, live segmentation, decoder thresholds, and
// preset templates (built-in and user-saved).
func (a *App) asrAdvancedSettings(t *ui.Theme) {
	p := pal(t)
	if !a.asrTuningLoaded {
		a.loadASRTuning()
	}
	activePreset, hasPreset := a.matchedTuningPreset()
	presetLabel := a.tr("Custom")
	if hasPreset {
		if activePreset.Builtin {
			presetLabel = a.tr(activePreset.Name)
		} else {
			presetLabel = activePreset.Name
		}
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		kit.Label(t, a.tr("Advanced"))
		kit.Group(t, func() {
			kit.GroupRow(t, true, a.tr("VAD & decoding"),
				a.tr("Customize VAD gating, live segmentation and decoder thresholds."), func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						kit.Chip(t, kit.ChipNeutral, presetLabel)
						btnLabel := a.tr("Configure")
						if a.asrAdvancedOpen {
							btnLabel = a.tr("Done")
						}
						kit.Button(t, kit.Secondary, nil, btnLabel, false).OnClick(func() {
							defer kit.Changed()

							a.asrAdvancedOpen = !a.asrAdvancedOpen
						})
					})
				})
			if !a.asrAdvancedOpen {
				return
			}

			// Preset selector (built-in templates + custom saved presets).
			selectedID := ""
			if hasPreset {
				selectedID = activePreset.ID
			}
			options := make([]kit.SelectOption[string], 0, len(a.asrTuningPresets)+1)
			for _, pr := range a.asrTuningPresets {
				lbl := pr.Name
				if pr.Builtin {
					lbl = a.tr(pr.Name)
				}
				options = append(options, kit.SelectOption[string]{Value: pr.ID, Label: lbl})
			}
			if !hasPreset {
				options = append(options, kit.SelectOption[string]{Value: "", Label: a.tr("Custom")})
			}
			presetDetail := ""
			if hasPreset && activePreset.Detail != "" {
				presetDetail = a.tr(activePreset.Detail)
			}
			kit.GroupRow(t, false, a.tr("Preset"), presetDetail, func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					kit.Select(t, &selectedID, options, kit.SelectStyle{Name: a.tr("ASR preset"), Width: 220}, func(id string) {
						for _, pr := range a.asrTuningPresets {
							if pr.ID == id {
								next := pr.Tuning
								next.PresetID = pr.ID
								a.applyASRTuning(next)
								return
							}
						}
					})
					if hasPreset && !activePreset.Builtin {
						kit.DeleteButton(t, iconTrash, a.trf("Delete preset %s", activePreset.Name), func() {
							a.deleteASRTuningPreset(activePreset.ID)
						})
					}
				})
			})

			cur := a.asrTuning

			// VAD threshold
			kit.GroupRow(t, false, a.tr("VAD threshold"),
				a.tr("Higher values ignore more background music; lower values pick up softer voices."), func() {
					v := cur.VADThreshold
					if tuningSlider(t, a.tr("VAD threshold"), &v, 0.20, 0.90, 0.02, fmt.Sprintf("%.2f", v)) {
						next := cur
						next.VADThreshold = math.Round(v*100) / 100
						a.applyASRTuning(next)
					}
				})

			// VAD min speech duration
			kit.GroupRow(t, false, a.tr("Min speech duration"),
				a.tr("Shortest audio burst treated as speech before triggering recognition."), func() {
					v := float64(cur.VADMinSpeechMs)
					if tuningSlider(t, a.tr("Min speech duration"), &v, 100, 1500, 50, fmt.Sprintf("%d ms", int(math.Round(v)))) {
						next := cur
						next.VADMinSpeechMs = int(math.Round(v))
						a.applyASRTuning(next)
					}
				})

			// Live silence finalization
			kit.GroupRow(t, false, a.tr("Silence to finalize"),
				a.tr("Trailing pause length that finalizes a live subtitle line."), func() {
					v := float64(cur.SilenceFinalMs)
					if tuningSlider(t, a.tr("Silence to finalize"), &v, 200, 2000, 50, fmt.Sprintf("%d ms", int(math.Round(v)))) {
						next := cur
						next.SilenceFinalMs = int(math.Round(v))
						a.applyASRTuning(next)
					}
				})

			// Max utterance duration
			kit.GroupRow(t, false, a.tr("Max utterance length"),
				a.tr("Force a break when speech runs continuously without pauses."), func() {
					v := float64(cur.MaxUtteranceSec)
					if tuningSlider(t, a.tr("Max utterance length"), &v, 3, 30, 1, fmt.Sprintf("%d s", int(math.Round(v)))) {
						next := cur
						next.MaxUtteranceSec = int(math.Round(v))
						a.applyASRTuning(next)
					}
				})

			// Decoder sensitivity
			sensKeys := []string{"conservative", "balanced", "aggressive"}
			sensLabels := []string{a.tr("Conservative"), a.tr("Balanced"), a.tr("Aggressive")}
			sensIdx := 0
			for i, k := range sensKeys {
				if cur.Sensitivity == k {
					sensIdx = i
				}
			}
			kit.GroupRow(t, false, a.tr("Decoder sensitivity"),
				a.tr("Conservative rejects more background music hallucinations; aggressive captures fainter speech."), func() {
					if picked := kit.Segmented(t, sensLabels, sensIdx, false); picked >= 0 && picked != sensIdx {
						next := cur
						next.Sensitivity = sensKeys[picked]
						a.applyASRTuning(next)
					}
				})

			kit.GroupRow(t, false, a.tr("Verbatim live captions (Cohere)"),
				a.tr("Keep spoken repetitions and filler words during live recognition."), func() {
					kit.ToggleSwitch(t, cur.Verbatim, a.tr("Verbatim live captions (Cohere)"), func(on bool) {
						next := cur
						next.Verbatim = on
						a.applyASRTuning(next)
					})
				})

			// Suppress non-speech tokens
			kit.GroupRow(t, false, a.tr("Suppress non-speech tokens"),
				a.tr("Ask CrispASR to suppress music, applause and non-speech tokens (-sns)."), func() {
					kit.ToggleSwitch(t, cur.SuppressNST, a.tr("Suppress non-speech tokens"), func(on bool) {
						next := cur
						next.SuppressNST = on
						a.applyASRTuning(next)
					})
				})

			// Filter music hallucinations
			kit.GroupRow(t, false, a.tr("Filter music hallucinations"),
				a.tr("Drop bracketed music tags, repetitive loops and common BGM artifacts."), func() {
					kit.ToggleSwitch(t, cur.FilterHallucinated, a.tr("Filter music hallucinations"), func(on bool) {
						next := cur
						next.FilterHallucinated = on
						a.applyASRTuning(next)
					})
				})

			// Save current values as a reusable custom preset or reset to defaults.
			kit.GroupDivider(t, 14)
			ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Gap(8), s.Align(s.Center), s.Background(p.Grouped)).Children(func() {
				kit.Field(t, &a.asrPresetNameInput, a.tr("Preset name"), nil).Placeholder(a.tr("Save current settings as preset…"))
				canSave := strings.TrimSpace(a.asrPresetNameInput) != ""
				saveBtn := kit.Button(t, kit.Secondary, iconPlus, a.tr("Save preset"), false).Disabled(!canSave)
				saveBtn.OnClick(func() {
					defer kit.Changed()
					if canSave {
						a.saveASRTuningPreset()
					}
				})
				kit.Button(t, kit.Ghost, nil, a.tr("Reset"), false).
					Tooltip(a.tr("Reset VAD and decoding thresholds to defaults")).OnClick(func() {
					defer kit.Changed()

					a.applyASRTuning(asr.DefaultTuning())
				})
			})
		})
	})
}
