package ttf

import "testing"

const (
	DefaultShavianFont = "/usr/share/fonts/truetype/noto/NotoSansShavian-Regular.ttf"
	DefaultLatinFont   = "/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf"
)

func TestParseNotoFonts(t *testing.T) {
	shav, err := LoadFile(DefaultShavianFont)
	if err != nil {
		t.Fatalf("LoadFile(%s): %v", DefaultShavianFont, err)
	}
	if shav.UnitsPerEm != 1000 {
		t.Errorf("NotoSansShavian UPM = %d, want 1000", shav.UnitsPerEm)
	}
	for r := rune(0x10450); r <= 0x1047F; r++ {
		gid, ok := shav.LookupGID(r)
		if !ok {
			t.Fatalf("NotoSansShavian missing Shavian rune U+%04X", r)
		}
		if shav.AdvanceUnits(gid) <= 0 {
			t.Errorf("U+%04X advance = %d", r, shav.AdvanceUnits(gid))
		}
	}
	// Check tall 𐑿 (U+1047F) vs short 𐑩 (U+10469)
	gidYew, _ := shav.LookupGID('𐑿')
	gidAdo, _ := shav.LookupGID('𐑩')
	if shav.BBox(gidYew).YMax <= shav.BBox(gidAdo).YMax {
		t.Errorf("expected 𐑿 YMax (%d) > 𐑩 YMax (%d)", shav.BBox(gidYew).YMax, shav.BBox(gidAdo).YMax)
	}

	latn, err := LoadFile(DefaultLatinFont)
	if err != nil {
		t.Fatalf("LoadFile(%s): %v", DefaultLatinFont, err)
	}
	for _, r := range []rune{'·', '⸰', '.', ',', '!', '?', '“', '”', '’', 'A', '0'} {
		if _, ok := latn.LookupGID(r); !ok {
			t.Errorf("NotoSans missing fallback rune %q (U+%04X)", r, r)
		}
	}
}
