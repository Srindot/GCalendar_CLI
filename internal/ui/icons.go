package ui

import "os"

type iconSet struct {
	cal, calOpen, event, allDay, due, notes, where, people  string
	add, edit, warn, sync, ok, off, trash, search           string
	link, video, repeat, free, busy, now, dot, check, cross string
	capL, capR                                              string // rounded powerline caps
}

// g spells a glyph by codepoint. The Nerd Font icons live in the private-use
// area, where the characters themselves do not survive every tool that might
// rewrite this file -- they were silently blanked once already. Numbers do.
func g(r rune) string { return string(r) }

// Nerd Font glyphs, the same family yazi draws from. GCAL_ICONS=0 switches to
// plainIcons, which needs no patched font.
var nerdIcons = iconSet{
	cal: g(0xf073), calOpen: g(0xf133), event: g(0xf111), allDay: g(0xf274), due: g(0xf017),
	notes: g(0xf036), where: g(0xf041), people: g(0xf0c0),
	add: g(0xf067), edit: g(0xf040), warn: g(0xf071), sync: g(0xf021),
	ok: g(0xf111), off: g(0xf057), trash: g(0xf1f8), search: g(0xf002),
	link: g(0xf08e), video: g(0xf03d), repeat: g(0xf01e), free: g(0xf10c), busy: g(0xf111),
	now: g(0xf04b), dot: g(0x2022), check: g(0xf00c), cross: g(0xf00d),
	capL: g(0xe0b6), capR: g(0xe0b4),
}

// plainIcons are ordinary unicode: duller, but correct in any monospace font.
var plainIcons = iconSet{
	cal: g(0x25b8), calOpen: g(0x25be), event: g(0x00b7), allDay: g(0x25ad), due: g(0x25f7),
	notes: g(0x2261), where: g(0x2316), people: g(0x2687),
	add: g(0x002b), edit: g(0x270e), warn: g(0x0021), sync: g(0x21bb),
	ok: g(0x25cf), off: g(0x2717), trash: g(0x2715), search: g(0x2315),
	link: g(0x2197), video: g(0x25b7), repeat: g(0x21ba), free: g(0x25cb), busy: g(0x25cf),
	now: g(0x25b6), dot: g(0x2022), check: g(0x2713), cross: g(0x2717),
	capL: "", capR: "",
}

var ic = func() iconSet {
	if v := os.Getenv("GCAL_ICONS"); v == "0" || v == "false" || v == "plain" {
		return plainIcons
	}
	return nerdIcons
}()
