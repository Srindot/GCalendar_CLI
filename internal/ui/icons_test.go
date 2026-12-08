package ui

import (
	"reflect"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestIconsAreOneCell guards the thing that already went wrong once: an icon
// that is empty leaves a hole where the layout expects a glyph, and one that
// is double-width pushes every column after it out of line.
func TestIconsAreOneCell(t *testing.T) {
	for _, set := range []struct {
		name string
		s    iconSet
	}{{"nerd", nerdIcons}, {"plain", plainIcons}} {
		v := reflect.ValueOf(set.s)
		for i := 0; i < v.NumField(); i++ {
			name := v.Type().Field(i).Name
			glyph := v.Field(i).String()
			// The powerline caps are the one pair allowed to be empty: the
			// plain set deliberately drops them.
			if glyph == "" {
				if set.name == "plain" && (name == "capL" || name == "capR") {
					continue
				}
				t.Errorf("%s.%s is empty", set.name, name)
				continue
			}
			if w := ansi.StringWidth(glyph); w != 1 {
				t.Errorf("%s.%s = %q is %d cells wide, want 1", set.name, name, glyph, w)
			}
		}
	}
}
