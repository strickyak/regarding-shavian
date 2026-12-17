// Package pos implements whitespace-preserving English tokenization, Penn Treebank
// Part-of-Speech tagging, and WordNet-based lemmatization, ported to pure Go from
// wink-pos-tagger, wink-lexicon, and wink-lemmatizer (MIT License).
package pos

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TokenTag mirrors wink-tokenizer's coarse lexical categories.
type TokenTag string

const (
	TagWord        TokenTag = "word"
	TagNumber      TokenTag = "number"
	TagOrdinal     TokenTag = "ordinal"
	TagPunctuation TokenTag = "punctuation"
	TagSymbol      TokenTag = "symbol"
	TagSpace       TokenTag = "space"
	TagNewline     TokenTag = "newline"
)

// TaggedToken represents a single token produced by tokenization and POS tagging.
type TaggedToken struct {
	Value       string   // Exact surface substring from input
	Normal      string   // Normalized lowercase ASCII-apostrophe form
	Tag         TokenTag // word, number, ordinal, punctuation, symbol, space, newline
	POS         string   // Penn Treebank tag (e.g. NN, VBD, JJ, DT, .)
	Lemma       string   // Base lemma for nouns, verbs, adjectives, modals
	SentenceBeg bool     // True if this is the first lexical word of a sentence
	CliticJoin  bool     // True if split from the immediately preceding word token (no whitespace between)
}

// TaggedParagraph holds the tokens belonging to one paragraph.
type TaggedParagraph struct {
	Tokens []TaggedToken
}

var (
	reBlankLines = regexp.MustCompile(`\n[ \t]*\n(?:[ \t\n]*)`)
	reNumber     = regexp.MustCompile(`^(?:\d+/\d+|\d(?:[.,/-]?\d)*(?:\.\d+)?)$`)
	reOrdinal    = regexp.MustCompile(`(?i)^\d+(?:,\d{3})*(?:st|nd|rd|th)$`)
	reDottedAbbr = regexp.MustCompile(`(?i)^(?:[a-z]\.){2,}$`)
)

var honorificAbbrs = map[string]bool{
	"mr.": true, "mrs.": true, "ms.": true, "mx.": true,
	"dr.": true, "prof.": true, "rev.": true, "sr.": true, "jr.": true,
	"st.": true, "gov.": true, "pres.": true, "sen.": true, "rep.": true,
	"gen.": true, "col.": true, "maj.": true, "capt.": true, "cpt.": true,
	"lt.": true, "sgt.": true, "vs.": true, "etc.": true, "inc.": true,
	"ltd.": true, "co.": true, "corp.": true, "no.": true, "fig.": true,
}

// Normalize lowercases s and normalizes typographic apostrophes to ASCII "'".
func Normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '’', '‘', '‛', 'ʼ':
			b.WriteByte('\'')
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func isApostrophe(r rune) bool {
	return r == '\'' || r == '’'
}

func isWordStart(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isPunctRune(r rune) bool {
	switch r {
	case '.', ',', '!', '?', ';', ':', '…', '—', '–', '-',
		'(', ')', '[', ']', '{', '}', '"', '\'', '“', '”', '‘', '’', '`', '/', '«', '»':
		return true
	}
	return unicode.IsPunct(r)
}

// SplitParagraphs divides text on blank lines and tokenizes each paragraph
// while preserving intra-paragraph spaces and single newlines.
func SplitParagraphs(text string) []TaggedParagraph {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	trimmed := strings.Trim(text, "\n")
	if strings.TrimSpace(trimmed) == "" {
		return nil
	}
	locs := reBlankLines.FindAllStringIndex(trimmed, -1)
	var rawParas []string
	prev := 0
	for _, loc := range locs {
		rawParas = append(rawParas, trimmed[prev:loc[0]])
		prev = loc[1]
	}
	rawParas = append(rawParas, trimmed[prev:])

	out := make([]TaggedParagraph, 0, len(rawParas))
	for _, p := range rawParas {
		if strings.TrimSpace(p) == "" {
			continue
		}
		out = append(out, TaggedParagraph{Tokens: TokenizeParagraph(p)})
	}
	return out
}

// TokenizeParagraph tokenizes a single paragraph string into whitespace-preserving tokens,
// splitting English clitic contractions (e.g. "don't" -> "do" + "n't", "John's" -> "John" + "'s")
// with CliticJoin=true on the second piece so POS context rules match wink-pos-tagger.
func TokenizeParagraph(s string) []TaggedToken {
	var tokens []TaggedToken
	i := 0
	n := len(s)

	for i < n {
		r, w := utf8.DecodeRuneInString(s[i:])

		// 1. Newline
		if r == '\n' {
			tokens = append(tokens, TaggedToken{Value: "\n", Normal: "\n", Tag: TagNewline})
			i += w
			continue
		}

		// 2. Horizontal whitespace
		if unicode.IsSpace(r) {
			j := i + w
			for j < n {
				nr, nw := utf8.DecodeRuneInString(s[j:])
				if nr == '\n' || !unicode.IsSpace(nr) {
					break
				}
				j += nw
			}
			val := s[i:j]
			tokens = append(tokens, TaggedToken{Value: val, Normal: " ", Tag: TagSpace})
			i = j
			continue
		}

		// 3. Leading-apostrophe colloquialisms ('em, 'tis, 'twas, 'twere, 'twill, 'twould, 'neath, 'pon)
		if isApostrophe(r) && i+w < n {
			if prevIsBoundary(s, i) {
				if end := matchLeadingApostropheWord(s, i); end > i {
					val := s[i:end]
					tokens = append(tokens, TaggedToken{Value: val, Normal: Normalize(val), Tag: TagWord})
					i = end
					continue
				}
			}
		}

		// 4. Word / Number / Ordinal / Contraction
		if isWordStart(r) {
			j := scanWordSpan(s, i)
			raw := s[i:j]
			norm := Normalize(raw)

			// Check ordinal (1st, 2nd, 3rd, 4th)
			if reOrdinal.MatchString(norm) {
				tokens = append(tokens, TaggedToken{Value: raw, Normal: norm, Tag: TagOrdinal})
				i = j
				continue
			}
			// Check pure number (excluding 1990s which wink handles via word -> year map)
			if reNumber.MatchString(norm) {
				tokens = append(tokens, TaggedToken{Value: raw, Normal: norm, Tag: TagNumber})
				i = j
				continue
			}

			// Split English contractions / possessives if present
			parts := splitContraction(raw)
			for idx, part := range parts {
				tokens = append(tokens, TaggedToken{
					Value:      part,
					Normal:     Normalize(part),
					Tag:        TagWord,
					CliticJoin: idx > 0,
				})
			}

			// Check trailing plural possessive apostrophe (e.g. "dogs' ")
			if j < n && (strings.HasSuffix(norm, "s") || strings.HasSuffix(norm, "S")) {
				ar, aw := utf8.DecodeRuneInString(s[j:])
				if isApostrophe(ar) && nextIsBoundary(s, j+aw) && !hasUnclosedSingleQuote(tokens) {
					ap := s[j : j+aw]
					tokens = append(tokens, TaggedToken{
						Value:      ap,
						Normal:     "'",
						Tag:        TagWord,
						CliticJoin: true,
					})
					j += aw
				}
			}
			i = j
			continue
		}

		// 5. Multi-char punctuation: "...", "--"
		if strings.HasPrefix(s[i:], "...") {
			tokens = append(tokens, TaggedToken{Value: "...", Normal: "...", Tag: TagPunctuation})
			i += 3
			continue
		}
		if strings.HasPrefix(s[i:], "--") {
			tokens = append(tokens, TaggedToken{Value: "--", Normal: "--", Tag: TagPunctuation})
			i += 2
			continue
		}

		// 6. Single punctuation or symbol
		val := s[i : i+w]
		if r == '&' || r == '%' || r == '$' || unicode.IsSymbol(r) {
			tokens = append(tokens, TaggedToken{Value: val, Normal: val, Tag: TagSymbol})
		} else if isPunctRune(r) {
			tokens = append(tokens, TaggedToken{Value: val, Normal: Normalize(val), Tag: TagPunctuation})
		} else {
			tokens = append(tokens, TaggedToken{Value: val, Normal: Normalize(val), Tag: TagSymbol})
		}
		i += w
	}

	markSentenceBeginnings(tokens)
	return tokens
}

func prevIsBoundary(s string, i int) bool {
	if i == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return unicode.IsSpace(r) || r == '(' || r == '[' || r == '"' || r == '“'
}

func nextIsBoundary(s string, i int) bool {
	if i >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

var leadingApostropheWords = map[string]bool{
	"'em": true, "'tis": true, "'twas": true, "'twere": true,
	"'twill": true, "'twould": true, "'twixt": true, "'neath": true,
	"'pon": true, "'shun": true, "'un": true,
}

func matchLeadingApostropheWord(s string, i int) int {
	_, aw := utf8.DecodeRuneInString(s[i:])
	j := i + aw
	for j < len(s) {
		r, rw := utf8.DecodeRuneInString(s[j:])
		if !unicode.IsLetter(r) {
			break
		}
		j += rw
	}
	if j > i+aw && leadingApostropheWords[Normalize(s[i:j])] {
		return j
	}
	return -1
}

// scanWordSpan scans a contiguous word/number token starting at i, including internal
// apostrophes (don't, o'hara), internal hyphens (well-known, 7-eleven), internal decimal/slash
// in numbers (3.14, 3/4, 1,000), and honorific/initialism trailing periods (Mr., U.S.).
func scanWordSpan(s string, i int) int {
	n := len(s)
	j := i
	allDigitsSoFar := true

	for j < n {
		r, w := utf8.DecodeRuneInString(s[j:])
		if unicode.IsLetter(r) {
			allDigitsSoFar = false
			j += w
			continue
		}
		if unicode.IsDigit(r) {
			j += w
			continue
		}
		// Internal apostrophe followed by letters (e.g. don't, John's, o'hara)
		if isApostrophe(r) && j+w < n {
			nr, _ := utf8.DecodeRuneInString(s[j+w:])
			if unicode.IsLetter(nr) {
				allDigitsSoFar = false
				j += w
				continue
			}
		}
		// Internal single hyphen or ampersand inside words (well-known, 7-eleven, AT&T, a&e)
		if (r == '-' || r == '&') && j+w < n {
			nr, _ := utf8.DecodeRuneInString(s[j+w:])
			if unicode.IsLetter(nr) || unicode.IsDigit(nr) {
				allDigitsSoFar = false
				j += w
				continue
			}
		}
		// Numeric internal '.', ',', '/' followed by digit (e.g. 3.14, 1,000, 3/4)
		if allDigitsSoFar && (r == '.' || r == ',' || r == '/') && j+w < n {
			nr, _ := utf8.DecodeRuneInString(s[j+w:])
			if unicode.IsDigit(nr) {
				j += w
				continue
			}
		}
		// Dotted initialisms like U.S. or e.g.
		if r == '.' {
			// Check if adding '.' (and any continuation like .S.) forms an honorific or dotted initialism
			k := j + w
			for k+1 < n {
				nr, nw := utf8.DecodeRuneInString(s[k:])
				if unicode.IsLetter(nr) && k+nw < n && s[k+nw] == '.' {
					k += nw + 1
				} else {
					break
				}
			}
			cand := Normalize(s[i:k])
			if honorificAbbrs[cand] || reDottedAbbr.MatchString(cand) {
				return k
			}
		}
		break
	}
	return j
}

// splitContraction splits standard English contractions while keeping names like "O'Hara" intact.
func splitContraction(raw string) []string {
	norm := Normalize(raw)
	// Find last apostrophe byte position in raw
	lastApIdx := -1
	lastApLen := 0
	for idx, r := range raw {
		if isApostrophe(r) {
			lastApIdx = idx
			lastApLen = utf8.RuneLen(r)
		}
	}
	if lastApIdx <= 0 {
		return []string{raw}
	}

	// 1. Check <stem>n't (e.g. don't -> do + n't, can't -> ca + n't, won't -> wo + n't)
	if strings.HasSuffix(norm, "n't") && lastApIdx >= 2 {
		nPos := lastApIdx - 1
		if (raw[nPos] == 'n' || raw[nPos] == 'N') && nPos > 0 {
			return []string{raw[:nPos], raw[nPos:]}
		}
	}

	// 2. Check <stem>'(s|m|d|ll|ve|re)
	suffix := strings.ToLower(raw[lastApIdx+lastApLen:])
	switch suffix {
	case "s", "m", "d", "ll", "ve", "re":
		return []string{raw[:lastApIdx], raw[lastApIdx:]}
	}
	return []string{raw}
}

func hasUnclosedSingleQuote(tokens []TaggedToken) bool {
	open := false
	for _, t := range tokens {
		if t.Tag == TagPunctuation && (t.Value == "'" || t.Value == "‘") {
			open = !open
		} else if t.Tag == TagPunctuation && t.Value == "’" && open {
			open = false
		}
	}
	return open
}

func markSentenceBeginnings(tokens []TaggedToken) {
	atSentenceStart := true
	for i := range tokens {
		t := &tokens[i]
		switch t.Tag {
		case TagSpace, TagNewline:
			continue
		case TagPunctuation:
			switch t.Value {
			case ".", "!", "?", "…", "...":
				atSentenceStart = true
			case "\"", "“", "‘", "'", "(", "[", "{", "—", "--":
				// Keep current atSentenceStart state across opening quotes/brackets
			default:
				atSentenceStart = false
			}
		case TagWord, TagNumber, TagOrdinal:
			if atSentenceStart && !t.CliticJoin {
				t.SentenceBeg = true
			}
			atSentenceStart = false
		default:
			atSentenceStart = false
		}
	}
}
