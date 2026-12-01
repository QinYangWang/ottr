package kit

import "github.com/egoist/mygo/ui"

// The window has one look on every platform: the Hairline palette
// (palette.go) and the scales below. Its text is the system's own font
// (SystemFont: Segoe UI on Windows, SF on macOS), so it still reads as the
// platform's, but its shapes and colours are its own.

// The radius scale, as the reference's: every corner of the window is one
// of these.
const (
	RadiusXS  = 2
	RadiusSM  = 4  // a chip
	RadiusMD  = 6  // a button, a row, a segment
	RadiusLG  = 8  // a field, a select, a segmented control's track
	RadiusXL  = 10 // a thumbnail
	Radius2XL = 12 // a card, a group, a menu, the page
	Radius3XL = 16 // a dialog
	Radius4XL = 20
	Radius5XL = 24
)

// The shapes of the system, by what they round.
const (
	RadiusControl float32 = RadiusLG  // a field, a select, a segmented track
	RadiusItem    float32 = RadiusMD  // a sidebar or list row
	RadiusCard    float32 = Radius2XL // cards, menus and popovers
	RadiusPanel   float32 = Radius2XL // a group of rows
	RadiusDialog  float32 = Radius3XL
	RadiusButton  float32 = RadiusMD  // every button (ButtonShell)
	RadiusPane    float32 = Radius2XL // the page on the shell
)

// RadiusPill rounds switches, avatars and round buttons fully.
const RadiusPill = 9999

// The type scale, as the reference's, in DIPs: every text of the window is
// one of these. Base is body text and controls, SM the secondary line under
// it, XS meta and badges' small print; MD to 3XL are headings.
const (
	Text2XS  = 10 // the SOON badge
	TextXS   = 11
	TextSM   = 12
	TextBase = 13
	TextMD   = 15
	TextLG   = 18
	TextXL   = 20
	Text2XL  = 24
	Text3XL  = 28
)

// Scroll bars overlay the content, so a scrolling list keeps clear the room
// a bar takes on its right: ScrollGutter, the 4px thumb (ScrollThumb) with
// 2px either side. A popup's bar (PopupScrollbar) is thinner, to stand in the
// 4px padding round its items.
const (
	ScrollGutter = 8
	ScrollThumb  = 4
)

// PopupScrollbar is the scroll bar of a menu or a select's options: a 3px
// thumb in a 4px track, inside the popup's 4px padding, clear of its items.
var PopupScrollbar = ui.ScrollbarStyle{TrackWidth: 4, ThumbWidth: 3}
