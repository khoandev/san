// Nerd Font icon support. Plain glyphs stay the default so the UI works in
// every terminal; enabling the setting swaps the same marks for patched-font
// glyphs without changing the surrounding layout.
package widgets

import (
	"strings"
	"sync/atomic"
)

var nerdFontEnabled atomic.Bool

// SetNerdFont switches icon rendering. Call it at startup and whenever the
// appearance setting changes.
func SetNerdFont(on bool) { nerdFontEnabled.Store(on) }

// NerdFontEnabled reports whether icons currently use Nerd Font glyphs.
func NerdFontEnabled() bool { return nerdFontEnabled.Load() }

// nerdIcons maps a plain UI glyph to its Nerd Font replacement. Material
// Design icons live above U+FFFF, so every value needs the 8-digit \U form;
// a 4-digit \u escape would leave the trailing hex digit as literal text.
var nerdIcons = map[string]string{
	"●":  "\U000F0EC2", // nf-md-record_circle
	"○":  "\U000F0766", // nf-md-circle_outline
	"◉":  "\U000F0EC2", // nf-md-record_circle
	"◐":  "\U000F03D8", // nf-md-palette
	"◌":  "\U000F0772", // nf-md-loading
	"◇":  "\U000F0B8B", // nf-md-diamond_outline
	"✗":  "\U000F0156", // nf-md-close
	"✓":  "\U000F012C", // nf-md-check
	"⚠":  "\U000F0026", // nf-md-alert
	"✦":  "\U000F0AE2", // nf-md-star_four_points
	"✢":  "\U000F0AE2", // nf-md-star_four_points
	"✶":  "\U000F0AE2", // nf-md-star_four_points
	"⏵":  "\U000F040A", // nf-md-play
	"⏵⏵": "\U000F040A\U000F040A",
	"↩":  "\U000F17B1", // nf-md-arrow_u_left_bottom
	"↪":  "\U000F17B7", // nf-md-arrow_u_right_top
	"↳":  "\U000F060D", // nf-md-subdirectory_arrow_right
	"❭":  "\U000F0142", // nf-md-chevron_right
	"❯":  "\U000F018D", // nf-md-console
	"⎿":  "\U000F0042", // nf-md-arrow_bottom_left
	"★":  "\U000F04CE", // nf-md-star
	"⚑":  "\U000F023B", // nf-md-flag
	"⌘":  "\U000F0633", // nf-md-apple_keyboard_command
	"☉":  "\U000F048D", // nf-md-server_network
	"▸":  "\U000F0142", // nf-md-chevron_right
	"▶":  "\U000F040A", // nf-md-play
	"◆":  "\U000F0B8A", // nf-md-diamond
	"▼":  "\U000F035D", // nf-md-menu_down
	"⊘":  "\U000F033E", // nf-md-lock
	"👤":  "\U000F0004", // nf-md-account
	"📁":  "\U000F024B", // nf-md-folder
	"💻":  "\U000F0322", // nf-md-laptop
	"🔒":  "\U000F033E", // nf-md-lock
	"📄":  "\U000F0219", // nf-md-file_document
	"🔍":  "\U000F0349", // nf-md-magnify
	"🔎":  "\U000F0349", // nf-md-magnify
	"🌐":  "\U000F059F", // nf-md-web
	"❌":  "\U000F0156", // nf-md-close
	"📋":  "\U000F014D", // nf-md-clipboard_text
	"✏️": "\U000F0DC8", // nf-md-file_document_edit
	"✏":  "\U000F03EB", // nf-md-pencil
	"📝":  "\U000F0DC8", // nf-md-file_document_edit
	"⚡":  "\U000F0241", // nf-md-flash
	"⧉":  "\U000F018F", // nf-md-content_copy
	"✂":  "\U000F0190", // nf-md-content_cut
	"❓":  "\U000F0B59", // nf-md-account_question
}

// Icon returns s unchanged while Nerd Font icons are off, and its Nerd Font
// replacement while they are on. Unknown strings pass through, so callers can
// safely pass labels or multi-glyph cells.
func Icon(s string) string {
	if !nerdFontEnabled.Load() {
		return s
	}
	if icon, ok := nerdIcons[s]; ok {
		return icon
	}
	return s
}

// ReplaceIcons swaps every known single-rune icon in a trusted UI string. Use
// it for renderer output that already contains plain glyphs; never on user
// content or source text.
func ReplaceIcons(s string) string {
	if !nerdFontEnabled.Load() {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if icon, ok := nerdIcons[string(r)]; ok {
			b.WriteString(icon)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
