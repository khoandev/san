package widgets

import "testing"

func TestNerdIconsArePrivateUseOnly(t *testing.T) {
	for plain, icon := range nerdIcons {
		for _, r := range icon {
			if r < 0xE000 {
				t.Fatalf("%q maps to %q, which contains printable %q", plain, icon, r)
			}
		}
	}
}

func TestIconToggle(t *testing.T) {
	t.Cleanup(func() { SetNerdFont(false) })

	SetNerdFont(false)
	if got := Icon("●"); got != "●" {
		t.Fatalf("off: Icon = %q", got)
	}
	if got := ReplaceIcons("a → b"); got != "a → b" {
		t.Fatalf("off: ReplaceIcons = %q", got)
	}

	SetNerdFont(true)
	if got, want := Icon("●"), nerdIcons["●"]; got != want {
		t.Fatalf("on: Icon = %q, want %q", got, want)
	}
	if got := Icon("plain"); got != "plain" {
		t.Fatalf("on: unknown glyph changed to %q", got)
	}
	if got, want := Icon("⏵⏵"), nerdIcons["⏵⏵"]; got != want {
		t.Fatalf("on: multi-glyph Icon = %q, want %q", got, want)
	}
	if got, want := ReplaceIcons("a ● b"), "a "+nerdIcons["●"]+" b"; got != want {
		t.Fatalf("on: ReplaceIcons = %q, want %q", got, want)
	}
	if !NerdFontEnabled() {
		t.Fatal("NerdFontEnabled did not follow SetNerdFont")
	}
}
