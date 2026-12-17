// Package shawdoc defines the intermediate JSON document format connecting
// the English-to-Shavian translator (en2shaw) and Shavian renderers (shaw2pdf).
package shawdoc

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// SchemaVersion is the current intermediate JSON format version.
const SchemaVersion = 1

// Dialect identifies the target Shavian orthographic convention.
type Dialect string

const (
	// DialectReadLex follows the orthodox Kingsley Read / ReadLex standard.
	DialectReadLex Dialect = "readlex"
	// DialectAmerican follows General American phonetic Shavian from ISLEDict.
	DialectAmerican Dialect = "american"
)

// ParseDialect validates and normalizes a dialect name.
func ParseDialect(s string) (Dialect, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "readlex", "read", "standard", "br", "rp":
		return DialectReadLex, nil
	case "american", "isle", "us", "am":
		return DialectAmerican, nil
	default:
		return "", fmt.Errorf("unknown dialect %q (expected readlex or american)", s)
	}
}

// Stress represents the lexical stress level on a Shavian vowel letter.
type Stress uint8

const (
	StressNone      Stress = 0
	StressPrimary   Stress = 1 // Major stress (mark above vowel on multi-syllable words)
	StressSecondary Stress = 2 // Minor stress (mark below vowel on multi-syllable words)
)

// POSGroup is the coarse Part-of-Speech color class derived from Penn Treebank tags.
type POSGroup string

const (
	POSOther POSGroup = "other"
	POSVerb  POSGroup = "verb" // VB, VBD, VBG, VBN, VBP, VBZ
	POSNoun  POSGroup = "noun" // NN, NNS, NNP, NNPS
	POSAdj   POSGroup = "adj"  // JJ, JJR, JJS
)

// GroupForPOS maps a Penn Treebank POS tag to its coarse POSGroup.
// Strictly maps VB* -> verb, NN* -> noun, JJ* -> adj, and everything else
// (including MD modals and PRP* pronouns) -> other.
func GroupForPOS(pos string) POSGroup {
	u := strings.ToUpper(strings.TrimSpace(pos))
	switch u {
	case "VB", "VBD", "VBG", "VBN", "VBP", "VBZ":
		return POSVerb
	case "NN", "NNS", "NNP", "NNPS":
		return POSNoun
	case "JJ", "JJR", "JJS":
		return POSAdj
	default:
		return POSOther
	}
}

// IsShavianRune reports whether r is in the Unicode Shavian block (U+10450..U+1047F).
func IsShavianRune(r rune) bool {
	return r >= 0x10450 && r <= 0x1047F
}

// IsShavianVowel reports whether r is one of the 24 Shavian vowel or compound-vowel
// letters (U+10466..U+1046D and U+10470..U+1047F, excluding consonants 𐑮 U+1046E and 𐑯 U+1046F).
func IsShavianVowel(r rune) bool {
	return (r >= 0x10466 && r <= 0x1046D) || (r >= 0x10470 && r <= 0x1047F)
}

// IsShavianConsonant reports whether r is one of the 24 Shavian consonant letters.
func IsShavianConsonant(r rune) bool {
	return IsShavianRune(r) && !IsShavianVowel(r)
}

// Letter represents a single character within a Token's Shavian representation,
// annotated with vowel and stress metadata for stress-mark rendering.
type Letter struct {
	Rune   string `json:"r"`
	Vowel  bool   `json:"vowel,omitempty"`
	Stress Stress `json:"stress,omitempty"`
}

// BuildLetters decomposes a Shavian string into Letter entries, applying
// vowelStresses sequentially across the Shavian vowel runes found in s.
func BuildLetters(shavian string, vowelStresses []Stress) []Letter {
	runes := []rune(shavian)
	if len(runes) == 0 {
		return nil
	}
	out := make([]Letter, 0, len(runes))
	vi := 0
	for _, r := range runes {
		isV := IsShavianVowel(r)
		var st Stress
		if isV {
			if vi < len(vowelStresses) {
				st = vowelStresses[vi]
			}
			vi++
		}
		out = append(out, Letter{
			Rune:   string(r),
			Vowel:  isV,
			Stress: st,
		})
	}
	return out
}

// CountShavianVowels returns the number of Shavian vowel letters in s.
func CountShavianVowels(s string) int {
	n := 0
	for _, r := range s {
		if IsShavianVowel(r) {
			n++
		}
	}
	return n
}

// Token kinds in a Document.
const (
	KindWord    = "word"
	KindPunct   = "punct"
	KindNumber  = "number"
	KindSymbol  = "symbol"
	KindSpace   = "space"
	KindNewline = "newline"
)

// Token represents a lexical, punctuation, or whitespace token in a Paragraph.
type Token struct {
	Kind      string   `json:"kind"`
	Latin     string   `json:"latin"`
	Shavian   string   `json:"shavian"`
	POS       string   `json:"pos,omitempty"`
	POSGroup  POSGroup `json:"pos_group,omitempty"`
	Lemma     string   `json:"lemma,omitempty"`
	Proper    bool     `json:"proper,omitempty"`
	Syllables int      `json:"syllables,omitempty"`
	Letters   []Letter `json:"letters,omitempty"`
}

// Paragraph is a block of text separated from other paragraphs by blank lines.
type Paragraph struct {
	Tokens []Token `json:"tokens"`
}

// Document is the top-level intermediate JSON payload.
type Document struct {
	Version    int         `json:"version"`
	Title      string      `json:"title,omitempty"`
	Dialect    Dialect     `json:"dialect,omitempty"`
	Paragraphs []Paragraph `json:"paragraphs"`
}

// PlainText reconstructs the plain Shavian text of the document.
func (d *Document) PlainText() string {
	var b strings.Builder
	for i, p := range d.Paragraphs {
		if i > 0 {
			b.WriteString("\n\n")
		}
		for _, t := range p.Tokens {
			b.WriteString(t.Shavian)
		}
	}
	return b.String()
}

// WriteJSON serializes the Document to w in either pretty or compact JSON.
func (d *Document) WriteJSON(w io.Writer, compact bool) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if !compact {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(d)
}

// ReadJSON deserializes a Document from r.
func ReadJSON(r io.Reader) (*Document, error) {
	var doc Document
	dec := json.NewDecoder(r)
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode shawdoc JSON: %w", err)
	}
	return &doc, nil
}
