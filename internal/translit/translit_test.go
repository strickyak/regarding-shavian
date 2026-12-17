package translit

import (
	"strings"
	"testing"

	"github.com/strickyak/regarding-shavian/pkg/shawdoc"
)

func TestHomographsAndDialects(t *testing.T) {
	tr, err := New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	// 1. Read vs Read homograph disambiguation
	doc := tr.Translate("I like to read. I have read many books.", Options{Dialect: shawdoc.DialectReadLex})
	got := doc.PlainText()
	// "I like to read" -> 𐑮𐑰𐑛; "I have read" -> 𐑮𐑧𐑛; "to" -> 𐑑
	if !strings.Contains(got, "𐑑 𐑮𐑰𐑛.") || !strings.Contains(got, "𐑣𐑨𐑝 𐑮𐑧𐑛") {
		t.Errorf("ReadLex read/read failed: got %q", got)
	}

	docAm := tr.Translate("I like to read. I have read many books.", Options{Dialect: shawdoc.DialectAmerican})
	gotAm := docAm.PlainText()
	if !strings.Contains(gotAm, "𐑑 𐑮𐑰𐑛.") || !strings.Contains(gotAm, "𐑣𐑨𐑝 𐑮𐑧𐑛") {
		t.Errorf("American read/read failed: got %q", gotAm)
	}

	// 2. Record (verb) vs Record (noun)
	recDoc := tr.Translate("Please record the new record.", Options{Dialect: shawdoc.DialectReadLex})
	recPlain := recDoc.PlainText()
	if !strings.Contains(recPlain, "𐑮𐑦𐑒𐑹𐑛 𐑞 𐑯𐑿 𐑮𐑧𐑒𐑹𐑛.") {
		t.Errorf("ReadLex record/record failed: got %q", recPlain)
	}

	// 3. Dialect difference: "for" in ReadLex (𐑓) vs American (𐑓𐑹), and "ate" fix in American (𐑱𐑑)
	dRL := tr.Translate("Wait for a cat that ate fish.", Options{Dialect: shawdoc.DialectReadLex}).PlainText()
	dAm := tr.Translate("Wait for a cat that ate fish.", Options{Dialect: shawdoc.DialectAmerican}).PlainText()
	if !strings.Contains(dRL, " 𐑓 𐑩 ") || !strings.Contains(dRL, " 𐑱𐑑 ") {
		t.Errorf("ReadLex for/a/ate unexpected: %q", dRL)
	}
	if !strings.Contains(dAm, " 𐑓𐑹 𐑩 ") || !strings.Contains(dAm, " 𐑱𐑑 ") {
		t.Errorf("American for/a/ate unexpected: %q", dAm)
	}

	// 4. Proper noun naming dot vs sentence-initial common noun, plus CamelCase & hyphenated compounds
	pDoc := tr.Translate("Books about JavaScript and English-to-Shavian tools in London.", Options{Dialect: shawdoc.DialectReadLex})
	pPlain := pDoc.PlainText()
	if strings.HasPrefix(pPlain, "·") {
		t.Errorf("Sentence-initial 'Books' must not have naming dot: %q", pPlain)
	}
	if !strings.Contains(pPlain, "·𐑡𐑭𐑝𐑩𐑕𐑒𐑮𐑦𐑐𐑑") {
		t.Errorf("Expected CamelCase ·𐑡𐑭𐑝𐑩𐑕𐑒𐑮𐑦𐑐𐑑 in %q", pPlain)
	}
	if !strings.Contains(pPlain, "·𐑤𐑳𐑯𐑛𐑩𐑯") {
		t.Errorf("Expected ·𐑤𐑳𐑯𐑛𐑩𐑯 in %q", pPlain)
	}
}

func TestStressAndMultiSyllable(t *testing.T) {
	tr, err := New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	doc := tr.Translate("book music reputation didn't", Options{Dialect: shawdoc.DialectReadLex})
	var words []shawdoc.Token
	for _, tk := range doc.Paragraphs[0].Tokens {
		if tk.Kind == shawdoc.KindWord {
			words = append(words, tk)
		}
	}
	if len(words) != 4 {
		t.Fatalf("got %d words, want 4: %+v", len(words), words)
	}

	// "book" -> 1 syllable
	if words[0].Syllables != 1 {
		t.Errorf("book syllables = %d, want 1", words[0].Syllables)
	}
	// "music" -> 2 syllables, primary stress on 𐑿 (letter index 1)
	if words[1].Syllables != 2 || words[1].Letters[1].Rune != "𐑿" || words[1].Letters[1].Stress != shawdoc.StressPrimary {
		t.Errorf("music unexpected stress/letters: %+v", words[1])
	}
	// "reputation" -> 4 syllables, secondary stress on first vowel, primary stress on third vowel
	if words[2].Syllables != 4 {
		t.Errorf("reputation syllables = %d, want 4", words[2].Syllables)
	}
	vStresses := extractVowelStresses(words[2].Letters)
	if len(vStresses) != 4 || vStresses[0] != shawdoc.StressSecondary || vStresses[2] != shawdoc.StressPrimary {
		t.Errorf("reputation vowel stresses = %v, want [2 0 1 0]", vStresses)
	}
	// "didn't" -> 2 syllables
	if words[3].Syllables != 2 {
		t.Errorf("didn't syllables = %d, want 2 (%+v)", words[3].Syllables, words[3])
	}
}

func TestDefaultReadLexWithAmericanFallback(t *testing.T) {
	tr, err := New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	// Empty Options{} must default to DialectReadLex, using ReadLex ("for" -> "𐑓")
	// while falling back to American ISLEDict for words missing from ReadLex
	// (e.g. American spellings "color", "honor" and ISLEDict-only "aancor").
	doc := tr.Translate("A color medal for Shaw's honor at Aancor.", Options{})
	if doc.Dialect != shawdoc.DialectReadLex {
		t.Fatalf("default dialect = %q, want %q", doc.Dialect, shawdoc.DialectReadLex)
	}
	plain := doc.PlainText()
	if !strings.Contains(plain, " 𐑓 ") {
		t.Errorf("expected ReadLex 'for' -> 𐑓 in %q", plain)
	}
	for _, latinLeak := range []string{"color", "honor", "Aancor"} {
		if strings.Contains(plain, latinLeak) {
			t.Errorf("expected %q to fall back to American Shavian lexicon, got %q", latinLeak, plain)
		}
	}
}
