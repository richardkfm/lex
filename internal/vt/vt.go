// Package vt binds the part of libghostty-vt, Ghostty's terminal emulator,
// that Lex's session server needs: a terminal without a view that output
// is fed to, which gives its screen back as escape sequences (a snapshot a
// window attaching replays), as text, and its title. It loads the library
// at run time through purego, without cgo, and needs nothing of MyGo's UI,
// so that the server alone, as Lex runs it on a remote machine, stays small.
//
// It is adapted from MyGo's plugins/terminal/internal/vt (MIT, by EGOIST
// and MyGo's contributors), which binds all of the library for MyGo's
// terminal view. As that one does, it checks the structs it mirrors and the
// enum values it hardcodes against the layouts the library describes
// (ghostty_type_json) as it loads, so that a library of another version
// fails to load rather than corrupting memory.
package vt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"unsafe"
)

// LibraryName is the file name of the library on this platform.
func LibraryName() string {
	switch runtime.GOOS {
	case "windows":
		return "ghostty-vt.dll"
	case "darwin":
		return "libghostty-vt.dylib"
	}
	return "libghostty-vt.so"
}

// Find returns the library to load: the file $MYGO_GHOSTTY_VT names, as
// MyGo's terminal takes it too, else the one next to the executable.
func Find() (string, error) {
	if p := os.Getenv("MYGO_GHOSTTY_VT"); p != "" {
		return p, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	p := filepath.Join(filepath.Dir(exe), LibraryName())
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("vt: no %s next to %s, and MYGO_GHOSTTY_VT is not set", LibraryName(), exe)
	}
	return p, nil
}

var lib struct {
	mu     sync.Mutex
	loaded bool
	err    error
}

// The library's functions, all called with integers and pointers through
// call, but ghostty_formatter_terminal_new, which takes a struct by value.
var (
	fnTerminalNew, fnTerminalFree, fnTerminalResize, fnTerminalSet, fnTerminalGet, fnTerminalVTWrite uintptr
	fnFormatterTerminalNew, fnFormatterFormatAlloc, fnFormatterFree, fnFree, fnTypeJSON              uintptr

	formatterTerminalNew func(alloc uintptr, out *uintptr, t uintptr, opts formatterOptions) int32

	cbBell uintptr
)

var symbols = []struct {
	name string
	addr *uintptr
}{
	{"ghostty_terminal_new", &fnTerminalNew},
	{"ghostty_terminal_free", &fnTerminalFree},
	{"ghostty_terminal_resize", &fnTerminalResize},
	{"ghostty_terminal_set", &fnTerminalSet},
	{"ghostty_terminal_get", &fnTerminalGet},
	{"ghostty_terminal_vt_write", &fnTerminalVTWrite},
	{"ghostty_formatter_terminal_new", &fnFormatterTerminalNew},
	{"ghostty_formatter_format_alloc", &fnFormatterFormatAlloc},
	{"ghostty_formatter_free", &fnFormatterFree},
	{"ghostty_free", &fnFree},
	{"ghostty_type_json", &fnTypeJSON},
}

// Load loads the library at path. Only the first call loads one: later
// calls report how it went, whatever their path.
func Load(path string) error {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	if lib.loaded || lib.err != nil {
		return lib.err
	}
	lib.err = load(path)
	lib.loaded = lib.err == nil
	return lib.err
}

func load(path string) error {
	if !Supported {
		return fmt.Errorf("vt: libghostty-vt is not supported on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	h, err := open(path)
	if err != nil {
		return fmt.Errorf("vt: loading %s: %w", path, err)
	}
	for _, s := range symbols {
		if *s.addr, err = sym(h, s.name); err != nil {
			return fmt.Errorf("vt: %s is not a libghostty-vt Lex binds: %w", path, err)
		}
	}
	if err := checkLayouts(); err != nil {
		return fmt.Errorf("vt: %s is not a libghostty-vt Lex binds: %w", path, err)
	}
	registerFunc(&formatterTerminalNew, fnFormatterTerminalNew)
	cbBell = newCallback(func(_, id uintptr) uintptr {
		if t := terminalOf(id); t != nil && t.onBell != nil {
			t.onBell()
		}
		return 0
	})
	return nil
}

// GhosttyTerminalOption, GhosttyTerminalData, GhosttyTerminalCursorStyle
// and GhosttyFormatterFormat values; checkLayouts checks them.
const (
	optUserdata           = 0
	optBell               = 2
	optKittyImageLimit    = 15
	optDefaultCursorStyle = 22
	optDefaultCursorBlink = 23
	optScrollbackMaxBytes = 27
	optModeDefault        = 33

	dataRows         = 2
	dataCursorX      = 3
	dataCursorY      = 4
	dataActiveScreen = 6
	dataScrollbar    = 9
	dataTitle        = 12

	cursorBlock = 1
	formatVT    = 1

	// modeGraphemes is mode 2027: grapheme clusters take the cells of
	// their width, as in Ghostty, as the windows' terminals have it.
	modeGraphemes = 2027
)

var enums = []struct {
	typ, name string
	value     int64
}{
	{"GhosttyTerminalOption", "USERDATA", optUserdata},
	{"GhosttyTerminalOption", "BELL", optBell},
	{"GhosttyTerminalOption", "KITTY_IMAGE_STORAGE_LIMIT", optKittyImageLimit},
	{"GhosttyTerminalOption", "DEFAULT_CURSOR_STYLE", optDefaultCursorStyle},
	{"GhosttyTerminalOption", "DEFAULT_CURSOR_BLINK", optDefaultCursorBlink},
	{"GhosttyTerminalOption", "SCROLLBACK_MAX_BYTES", optScrollbackMaxBytes},
	{"GhosttyTerminalOption", "MODE_DEFAULT", optModeDefault},
	{"GhosttyTerminalData", "ROWS", dataRows},
	{"GhosttyTerminalData", "CURSOR_X", dataCursorX},
	{"GhosttyTerminalData", "CURSOR_Y", dataCursorY},
	{"GhosttyTerminalData", "ACTIVE_SCREEN", dataActiveScreen},
	{"GhosttyTerminalData", "SCROLLBAR", dataScrollbar},
	{"GhosttyTerminalData", "TITLE", dataTitle},
	{"GhosttyTerminalCursorStyle", "BLOCK", cursorBlock},
	{"GhosttyFormatterFormat", "VT", formatVT},
}

// cString is a GhosttyString.
type cString struct{ ptr, len uintptr }

// scrollbar is a GhosttyTerminalScrollbar: the rows of the screen and its
// scrollback, the first row of the viewport and how many rows it shows.
type scrollbar struct{ total, offset, len uint64 }

// modeConfig is a GhosttyTerminalModeConfig.
type modeConfig struct {
	mode  uint16
	value bool
}

// formatterOptions is a GhosttyFormatterTerminalOptions, with its extras
// (GhosttyFormatterTerminalExtra and GhosttyFormatterScreenExtra).
type formatterOptions struct {
	size      uintptr
	emit      int32
	unwrap    bool
	trim      bool
	extra     formatterExtra
	selection uintptr
}

type formatterExtra struct {
	size                                                     uintptr
	palette, modes, scrollingRegion, tabstops, pwd, keyboard bool
	screen                                                   formatterScreen
}

type formatterScreen struct {
	size                                                          uintptr
	cursor, style, hyperlink, protection, kittyKeyboard, charsets bool
}

// layout is a struct this package mirrors: its size and the offsets of
// its fields as Go lays them out.
type layout struct {
	size   uintptr
	fields map[string]uintptr
}

func layouts() map[string]layout {
	var (
		s  cString
		sb scrollbar
		mc modeConfig
		fo formatterOptions
		fx = &fo.extra
		fs = &fo.extra.screen
	)
	return map[string]layout{
		"GhosttyString":             {unsafe.Sizeof(s), map[string]uintptr{"ptr": 0, "len": unsafe.Offsetof(s.len)}},
		"GhosttyTerminalScrollbar":  {unsafe.Sizeof(sb), map[string]uintptr{"total": 0, "offset": unsafe.Offsetof(sb.offset), "len": unsafe.Offsetof(sb.len)}},
		"GhosttyTerminalModeConfig": {unsafe.Sizeof(mc), map[string]uintptr{"mode": 0, "value": unsafe.Offsetof(mc.value)}},
		"GhosttyFormatterTerminalOptions": {unsafe.Sizeof(fo), map[string]uintptr{
			"size": 0, "emit": unsafe.Offsetof(fo.emit), "unwrap": unsafe.Offsetof(fo.unwrap), "trim": unsafe.Offsetof(fo.trim),
			"extra": unsafe.Offsetof(fo.extra), "selection": unsafe.Offsetof(fo.selection),
		}},
		"GhosttyFormatterTerminalExtra": {unsafe.Sizeof(*fx), map[string]uintptr{
			"size": 0, "palette": unsafe.Offsetof(fx.palette), "modes": unsafe.Offsetof(fx.modes),
			"scrolling_region": unsafe.Offsetof(fx.scrollingRegion), "tabstops": unsafe.Offsetof(fx.tabstops),
			"pwd": unsafe.Offsetof(fx.pwd), "keyboard": unsafe.Offsetof(fx.keyboard), "screen": unsafe.Offsetof(fx.screen),
		}},
		"GhosttyFormatterScreenExtra": {unsafe.Sizeof(*fs), map[string]uintptr{
			"size": 0, "cursor": unsafe.Offsetof(fs.cursor), "style": unsafe.Offsetof(fs.style),
			"hyperlink": unsafe.Offsetof(fs.hyperlink), "protection": unsafe.Offsetof(fs.protection),
			"kitty_keyboard": unsafe.Offsetof(fs.kittyKeyboard), "charsets": unsafe.Offsetof(fs.charsets),
		}},
	}
}

// manifest is what ghostty_type_json describes.
type manifest struct {
	ABI struct {
		PointerSize int `json:"pointer_size"`
	} `json:"abi"`
	Types map[string]struct {
		Size   uintptr `json:"size"`
		Fields map[string]struct {
			Offset uintptr `json:"offset"`
		} `json:"fields"`
		Values map[string]int64 `json:"values"`
	} `json:"types"`
}

// checkLayouts compares the structs and enum values of this package with
// those the library reports.
func checkLayouts() error {
	p := call(fnTypeJSON)
	if p == 0 {
		return errors.New("no type manifest")
	}
	var m manifest
	if err := json.Unmarshal([]byte(cStringAt(p)), &m); err != nil {
		return fmt.Errorf("type manifest: %w", err)
	}
	return m.check()
}

func (m *manifest) check() error {
	if m.ABI.PointerSize != int(unsafe.Sizeof(uintptr(0))) {
		return fmt.Errorf("built for %d-byte pointers", m.ABI.PointerSize)
	}
	for name, want := range layouts() {
		t, ok := m.Types[name]
		if !ok {
			return fmt.Errorf("no type %s", name)
		}
		if t.Size != want.size {
			return fmt.Errorf("%s is %d bytes, not %d", name, t.Size, want.size)
		}
		for field, off := range want.fields {
			f, ok := t.Fields[field]
			if !ok {
				return fmt.Errorf("%s has no field %s", name, field)
			}
			if f.Offset != off {
				return fmt.Errorf("%s.%s is at %d, not %d", name, field, f.Offset, off)
			}
		}
	}
	for _, e := range enums {
		if v, ok := m.Types[e.typ].Values[e.name]; !ok || v != e.value {
			return fmt.Errorf("%s %s is not %d", e.typ, e.name, e.value)
		}
	}
	return nil
}

// terminals finds the terminal of a callback by its userdata.
var terminals struct {
	sync.Mutex
	next uintptr
	m    map[uintptr]*Terminal
}

func terminalOf(id uintptr) *Terminal {
	terminals.Lock()
	defer terminals.Unlock()
	return terminals.m[id]
}

// Terminal is a GhosttyTerminal no view shows: the screen, its scrollback,
// the cursor and the modes, which the output of programs changes. What it
// would answer programs is dropped: the windows' terminals answer them. Its
// methods are safe for concurrent use, and do nothing once it is closed.
type Terminal struct {
	mu     sync.Mutex
	h      uintptr
	id     uintptr
	onBell func()
}

// New makes a terminal of cols columns and rows rows, whose scrollback
// keeps about scrollback bytes. onBell, when set, is called at each bell,
// during Feed.
func New(cols, rows, scrollback int, onBell func()) (*Terminal, error) {
	lib.mu.Lock()
	loaded := lib.loaded
	lib.mu.Unlock()
	if !loaded {
		return nil, errors.New("vt: libghostty-vt is not loaded")
	}
	t := &Terminal{onBell: onBell}
	if err := result(call(fnTerminalNew, 0, uintptr(unsafe.Pointer(&t.h)), uintptr(clamp16(cols)), uintptr(clamp16(rows)))); err != nil {
		return nil, err
	}
	terminals.Lock()
	if terminals.m == nil {
		terminals.m = map[uintptr]*Terminal{}
	}
	terminals.next++
	t.id = terminals.next
	terminals.m[t.id] = t
	terminals.Unlock()
	call(fnTerminalSet, t.h, optUserdata, t.id)
	call(fnTerminalSet, t.h, optBell, cbBell)
	// Kitty graphics are refused: a snapshot has no images, and the
	// library would keep up to its limit of them per session.
	var images uint64
	t.set(optKittyImageLimit, unsafe.Pointer(&images))
	mc := modeConfig{mode: modeGraphemes, value: true}
	t.set(optModeDefault, unsafe.Pointer(&mc))
	sb := uintptr(max(scrollback, 0))
	t.set(optScrollbackMaxBytes, unsafe.Pointer(&sb))
	style, blink := int32(cursorBlock), true
	t.set(optDefaultCursorStyle, unsafe.Pointer(&style))
	t.set(optDefaultCursorBlink, unsafe.Pointer(&blink))
	return t, nil
}

// set sets an option to a pointer to its value, which stays put while the
// library reads it (see call).
func (t *Terminal) set(opt int, value unsafe.Pointer) {
	call(fnTerminalSet, t.h, uintptr(opt), uintptr(value))
}

func (t *Terminal) get(data int, out unsafe.Pointer) bool {
	return ok(call(fnTerminalGet, t.h, uintptr(data), uintptr(out)))
}

// Close frees the terminal.
func (t *Terminal) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.h == 0 {
		return
	}
	call(fnTerminalFree, t.h)
	t.h = 0
	terminals.Lock()
	delete(terminals.m, t.id)
	terminals.Unlock()
}

// Feed processes output of the program.
func (t *Terminal) Feed(p []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.h != 0 && len(p) > 0 {
		call(fnTerminalVTWrite, t.h, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)))
	}
}

// Resize sets the size of the screen in cells; the screen reflows. A cell
// is 8×16 pixels, as for MyGo's terminals no view shows.
func (t *Terminal) Resize(cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.h != 0 {
		call(fnTerminalResize, t.h, uintptr(clamp16(cols)), uintptr(clamp16(rows)), 8, 16)
	}
}

// Title returns the title programs set (OSC 0, OSC 2).
func (t *Terminal) Title() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.h == 0 {
		return ""
	}
	var s cString
	if !t.get(dataTitle, unsafe.Pointer(&s)) {
		return ""
	}
	return goString(s.ptr, s.len)
}

// Text returns the text of the screen and its scrollback, with
// soft-wrapped lines joined and trailing spaces trimmed.
func (t *Terminal) Text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.h == 0 {
		return ""
	}
	opts := formatterOptions{size: unsafe.Sizeof(formatterOptions{}), unwrap: true, trim: true}
	opts.extra.size = unsafe.Sizeof(opts.extra)
	opts.extra.screen.size = unsafe.Sizeof(opts.extra.screen)
	return string(t.format(opts))
}

// Snapshot returns the terminal's state as escape sequences, which restore
// it in a terminal of the same size: the scrollback and the screen with
// their styles and hyperlinks, then the modes, the scrolling region, the
// tab stops, the working directory, the keyboard's flags and the cursor.
// The palette is left out, as the terminal it restores in has colors of
// its own.
func (t *Terminal) Snapshot() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.h == 0 {
		return nil
	}
	opts := formatterOptions{size: unsafe.Sizeof(formatterOptions{}), emit: formatVT}
	x := &opts.extra
	x.size = unsafe.Sizeof(opts.extra)
	x.modes, x.scrollingRegion, x.tabstops, x.pwd, x.keyboard = true, true, true, true, true
	x.screen.size = unsafe.Sizeof(opts.extra.screen)
	x.screen.cursor, x.screen.style, x.screen.hyperlink, x.screen.protection, x.screen.kittyKeyboard, x.screen.charsets = true, true, true, true, true, true
	b := t.format(opts)
	if b == nil {
		return nil
	}
	return t.padRows(b)
}

// format formats the terminal with opts; t.mu is held.
func (t *Terminal) format(opts formatterOptions) []byte {
	var f uintptr
	if formatterTerminalNew(0, &f, t.h, opts) != 0 {
		return nil
	}
	defer call(fnFormatterFree, f)
	var p, n uintptr
	if !ok(call(fnFormatterFormatAlloc, f, 0, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&n)))) {
		return nil
	}
	b := []byte{}
	if p != 0 {
		b = append(b, unsafe.Slice((*byte)(mem(p)), n)...)
		call(fnFree, 0, p, n)
	}
	return b
}

// padRows adds the blank rows at the end of the screen, which the
// formatter leaves out, to the rows of a snapshot. Without them, the rows
// written scroll fewer into the scrollback of the terminal they are
// replayed in: what was scrollback shows on the screen, and the cursor, on
// a blank row under the last one written, lands on that row. The rows end
// where the snapshot places the cursor, one "\r\n" after the other; t.mu
// is held.
func (t *Terminal) padRows(b []byte) []byte {
	var rows uint16
	var sb scrollbar
	var screen int32
	t.get(dataRows, unsafe.Pointer(&rows))
	t.get(dataScrollbar, unsafe.Pointer(&sb))
	t.get(dataActiveScreen, unsafe.Pointer(&screen))
	total := int(sb.total)
	if total <= int(rows) || screen == 1 {
		// No scrollback, or a full-screen program's screen, which has
		// none: the cursor's position alone places it.
		return b
	}
	var cx, cy uint16
	t.get(dataCursorX, unsafe.Pointer(&cx))
	t.get(dataCursorY, unsafe.Pointer(&cy))
	end := bytes.LastIndex(b, fmt.Appendf(nil, "\x1b[%d;%dH", int(cy)+1, int(cx)+1))
	if end < 0 {
		return b
	}
	pad := total - (bytes.Count(b[:end], []byte("\r\n")) + 1)
	if pad <= 0 {
		return b
	}
	return slices.Concat(b[:end], bytes.Repeat([]byte("\r\n"), pad), b[end:])
}

func clamp16(v int) int { return max(1, min(v, 0xFFFF)) }

// result converts what a function returning GhosttyResult returned.
func result(r uintptr) error {
	if v := int32(r); v != 0 {
		return fmt.Errorf("vt: libghostty-vt error %d", v)
	}
	return nil
}

// ok reports whether a function returning GhosttyResult succeeded.
func ok(r uintptr) bool { return int32(r) == 0 }

// mem converts an address the library gave into a pointer.
func mem(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// goString copies a string the library owns.
func goString(p, n uintptr) string {
	if p == 0 || n == 0 {
		return ""
	}
	return string(unsafe.Slice((*byte)(mem(p)), n))
}

// cStringAt copies a NUL-terminated string the library owns.
func cStringAt(p uintptr) string {
	n := uintptr(0)
	for *(*byte)(unsafe.Add(mem(p), n)) != 0 {
		n++
	}
	return goString(p, n)
}
