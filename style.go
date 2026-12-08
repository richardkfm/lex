package main

import (
	_ "embed"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// colors are the window's, derived from a theme (themes.go): the comments
// say what each colors.
type colors struct {
	// bg is the window's, flat: the title bar and the gaps between panes.
	bg s.Color

	// The panes: a flat card with a hairline rim, a brighter one round the
	// focused pane.
	card, cardBorder, cardBorderFocused s.Color

	text, textMuted, textFaint, iconMuted s.Color
	// hover and pressed are faces of the second color under the pointer.
	hover, pressed s.Color

	// accent marks what is chosen: the active tab, the selected row, the
	// focused pane, the front tile. selFill and selEdge are a faint fill
	// of it and its thin edge; onAccent is text on it.
	accent, onAccent, selFill, selEdge s.Color
	sep                                s.Color
	// tile and tileFg face the host's glyph in its popover; tileRim rims
	// the program tiles of tabs.
	tile, tileFg, tileRim s.Color
	// switchOff is the track of a switch that is off.
	switchOff s.Color

	busy, attention, danger s.Color
	// blue and magenta are its terminals': with danger and attention,
	// the colors of pane tints.
	blue, magenta s.Color

	panel, panelBorder, shadow, backdrop s.Color
}

// colorsOf returns the colors of the theme the window shows: the one the
// settings chose, or, following the system, its dark or its light one.
func colorsOf() *colors {
	return colorsFor(ui.Current().Theme().Dark)
}

// colorsFor returns the colors of the theme of the side dark tells.
func colorsFor(dark bool) *colors {
	return themeColors[prefs.themeFor(dark).id]
}

//go:embed assets/fonts/JetBrainsMono-Regular.ttf
var fontRegular []byte

//go:embed assets/fonts/JetBrainsMono-Bold.ttf
var fontBold []byte

//go:embed assets/fonts/JetBrainsMono-Italic.ttf
var fontItalic []byte

//go:embed assets/fonts/JetBrainsMono-BoldItalic.ttf
var fontBoldItalic []byte

// fontSymbols is Nerd Fonts' symbols alone, a cell wide (v3.4.0, MIT):
// the icons of prompts such as Oh My Posh's and Starship's, of file
// listings and of editors' status lines, in the Private Use Area, where
// a font of the user's that has them goes first.
//
//go:embed assets/fonts/SymbolsNerdFontMono-Regular.ttf
var fontSymbols []byte

func registerFonts() {
	for _, f := range [][]byte{fontRegular, fontBold, fontItalic, fontBoldItalic} {
		ui.RegisterFont(f, "JetBrains Mono")
	}
	ui.RegisterFont(fontSymbols, symbolsFont)
}

// builtinFont is the font Lex embeds, the terminals' unless the settings
// choose another of the system's, and symbolsFont the one of the icons
// it falls back on.
const (
	builtinFont = "JetBrains Mono"
	symbolsFont = "Symbols Nerd Font Mono"
)

var termFont = terminal.Font{Family: builtinFont + ", " + symbolsFont + ", monospace", Size: 11.6, LineHeight: 1.0}
