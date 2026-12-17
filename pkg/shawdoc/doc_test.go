package shawdoc

import (
	"bytes"
	"testing"
)

func TestShavianVowelClassification(t *testing.T) {
	// Verify all 48 Shavian codepoints U+10450..U+1047F:
	// 24 consonants + 24 vowels.
	vowels := 0
	consonants := 0
	for r := rune(0x10450); r <= 0x1047F; r++ {
		if !IsShavianRune(r) {
			t.Fatalf("expected U+%04X to be Shavian", r)
		}
		if IsShavianVowel(r) {
			vowels++
		}
		if IsShavianConsonant(r) {
			consonants++
		}
	}
	if vowels != 24 || consonants != 24 {
		t.Fatalf("got %d vowels and %d consonants, want 24 and 24", vowels, consonants)
	}
	// Specifically check tricky neighbors: 𐑮 (U+1046E ROAR) and 𐑯 (U+1046F NUN) are consonants!
	if IsShavianVowel('𐑮') || IsShavianVowel('𐑯') {
		t.Fatalf("𐑮 and 𐑯 must be consonants, not vowels")
	}
	if !IsShavianVowel('𐑦') || !IsShavianVowel('𐑿') {
		t.Fatalf("𐑦 and 𐑿 must be vowels")
	}
}

func TestGroupForPOS(t *testing.T) {
	cases := map[string]POSGroup{
		"VB": POSVerb, "VBD": POSVerb, "VBG": POSVerb, "VBN": POSVerb, "VBP": POSVerb, "VBZ": POSVerb,
		"NN": POSNoun, "NNS": POSNoun, "NNP": POSNoun, "NNPS": POSNoun,
		"JJ": POSAdj, "JJR": POSAdj, "JJS": POSAdj,
		"MD": POSOther, "PRP": POSOther, "PRP$": POSOther, "RB": POSOther, "DT": POSOther, ".": POSOther,
	}
	for tag, want := range cases {
		if got := GroupForPOS(tag); got != want {
			t.Errorf("GroupForPOS(%q) = %q, want %q", tag, got, want)
		}
	}
}

func TestJSONRoundTrip(t *testing.T) {
	doc := &Document{
		Version: SchemaVersion,
		Title:   "Test",
		Dialect: DialectReadLex,
		Paragraphs: []Paragraph{
			{
				Tokens: []Token{
					{
						Kind:      KindWord,
						Latin:     "recorded",
						Shavian:   "𐑮𐑦𐑒𐑹𐑛𐑦𐑛",
						POS:       "VBD",
						POSGroup:  POSVerb,
						Lemma:     "record",
						Syllables: 3,
						Letters:   BuildLetters("𐑮𐑦𐑒𐑹𐑛𐑦𐑛", []Stress{StressNone, StressPrimary, StressNone}),
					},
				},
			},
		},
	}
	var buf bytes.Buffer
	if err := doc.WriteJSON(&buf, false); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	got, err := ReadJSON(&buf)
	if err != nil {
		t.Fatalf("ReadJSON: %v", err)
	}
	if got.PlainText() != "𐑮𐑦𐑒𐑹𐑛𐑦𐑛" {
		t.Fatalf("PlainText = %q, want 𐑮𐑦𐑒𐑹𐑛𐑦𐑛", got.PlainText())
	}
	if len(got.Paragraphs[0].Tokens[0].Letters) != 7 || got.Paragraphs[0].Tokens[0].Letters[3].Stress != StressPrimary {
		t.Fatalf("unexpected Letters: %+v", got.Paragraphs[0].Tokens[0].Letters)
	}
}
