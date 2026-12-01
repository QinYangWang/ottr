package native

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

// editable is text edited where it stands: the pointer over it shows a
// pencil after it, a click turns it into a field set like the text, and
// Enter or leaving the field saves it while Escape puts the text back. key
// tells the texts of a page apart; save hears the new text only when it
// changed and is not blank.
func (a *App) editable(c *ui.Context, t *ui.Theme, key, label, value string, size float32, weight int, ink ui.Color, save func(string)) {
	p := pal(t)
	if a.editKey == key {
		field := ui.TextInputBase(c.Key("edit-"+key), &a.editText).Label(label).FontSize(size).FontWeight(weight).
			TextColor(p.Label).Grow(1).MinWidth(80).Padding(1, 6).Radius(kit.RadiusControl).
			Border(1, p.Accent).Background(p.Cell).AutoFocus()
		switch {
		case field.Shortcut(0, ui.KeyEscape):
			a.editKey, a.editText, a.editFocused = "", "", false
		case field.Submitted(), a.editFocused && !field.Focused():
			text := strings.TrimSpace(a.editText)
			a.editKey, a.editText, a.editFocused = "", "", false
			if text != "" && text != value {
				save(text)
			}
		case field.Focused():
			a.editFocused = true
		}
		return
	}
	b := ui.ButtonBase(c.Key("edit-"+key)).Label(label).Tooltip(label).MinWidth(0).Shrink(1).Gap(6).
		Padding(1, 0).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorText)
	b.Children(func() {
		ui.Text(c, value).FontSize(size).FontWeight(weight).TextColor(ink).SingleLine().MinWidth(0).Shrink(1)
		// The pencil keeps its room while hidden, so the text does not move
		// when the pointer comes.
		pen := ui.Icon(c, iconPencil).FontSize(max(size-1, 11)).TextColor(p.Label3).Shrink(0)
		if !b.Hovered() {
			pen.Opacity(0)
		}
	})
	if b.Clicked() {
		a.editKey, a.editText, a.editFocused = key, value, false
	}
}

// speakerName is a speaker's name, edited in place; the new name holds
// everywhere the speaker was heard.
func (a *App) speakerName(c *ui.Context, t *ui.Theme, key string, speaker int, name string, size float32, weight int, ink ui.Color) {
	a.editable(c, t, "speaker-"+key, a.tr("Rename speaker"), name, size, weight, ink,
		func(name string) { a.saveSpeakerName(speaker, name) })
}
