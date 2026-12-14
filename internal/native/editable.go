package native

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

// editable is text edited where it stands: the pointer over it shows a
// pencil after it, a click turns it into a field set like the text, and
// Enter or leaving the field saves it while Escape puts the text back. key
// tells the texts of a page apart; save hears the new text only when it
// changed and is not blank.
func (a *App) editable(t *ui.Theme, key, label, value string, size float32, weight int, ink s.Color, save func(string)) {
	p := pal(t)
	if a.editKey == key {
		text, _ := kit.Value(&a.editText, "edit-"+key)
		field := ui.TextInputBase(text)
		field.Key("edit-"+key).Label(label).Style(s.FontSize(size), s.FontWeight(s.Weight(weight)), s.TextColor(p.Label), s.Grow(1), s.MinWidth(80), s.Padding(1, 6), s.Radius(kit.RadiusControl), s.BorderWidth(1), s.BorderColor(p.Accent), s.Background(p.Cell)).AutoFocus()
		done := func(keep bool) {
			if a.editKey != key {
				return
			}
			text := strings.TrimSpace(a.editText)
			a.editKey, a.editText, a.editFocused = "", "", false
			if keep && text != "" && text != value {
				save(text)
			}
			kit.Changed()
		}
		kit.KeepFocus(field.Element, "edit-"+key)
		field.OnShortcut(0, ui.KeyEscape, func() { done(false) })
		field.OnSubmit(func() { done(true) })
		// The field made anew keeps the focus without a blur: only leaving
		// it blurs it.
		field.OnFocus(func(on bool) {
			if on {
				a.editFocused = true
			} else if a.editFocused {
				done(true)
			}
		})
		return
	}
	b := ui.ButtonBase().Key("edit-"+key).Label(label).Tooltip(label).Style(s.MinWidth(0), s.Shrink(1), s.Gap(6), s.Padding(1, 0), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorText))
	b.Group().Children(func() {
		ui.Text(value).Style(s.FontSize(size), s.FontWeight(s.Weight(weight)), s.TextColor(ink), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		// The pencil keeps its room while hidden, so the text does not move
		// when the pointer comes.
		pen := ui.Icon(iconPencil).Style(s.FontSize(max(size-1, 11)), s.TextColor(p.Label3), s.NoShrink(true))
		pen.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)))
	})
	b.OnClick(func() {
		defer kit.Changed()

		a.editKey, a.editText, a.editFocused = key, value, false
	})
}

// speakerName is a speaker's name, edited in place; the new name holds
// everywhere the speaker was heard.
func (a *App) speakerName(t *ui.Theme, key string, speaker int, name string, size float32, weight int, ink s.Color) {
	a.editable(t, "speaker-"+key, a.tr("Rename speaker"), name, size, weight, ink,
		func(name string) { a.saveSpeakerName(speaker, name) })
}
