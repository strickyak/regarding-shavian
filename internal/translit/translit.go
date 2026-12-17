// Package translit translates POS-tagged English text into a shawdoc.Document
// in either ReadLex (orthodox Kingsley Read) or American (ISLEDict) Shavian,
// preserving whitespace, POS tags, syllable counts, and per-vowel lexical stress.
package translit

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/strickyak/regarding-shavian/internal/data"
	"github.com/strickyak/regarding-shavian/internal/pos"
	"github.com/strickyak/regarding-shavian/pkg/shawdoc"
)

const namingDot = "·"

// Translator translates English UTF-8 text into Shavian intermediate documents.
type Translator struct {
	b      *data.Bundle
	tagger *pos.Tagger
}

// New creates a Translator using the embedded lexicons and POS tagger.
func New() (*Translator, error) {
	b, err := data.Load()
	if err != nil {
		return nil, err
	}
	tg, err := pos.NewTagger()
	if err != nil {
		return nil, err
	}
	return &Translator{b: b, tagger: tg}, nil
}

// Options configures a translation run.
type Options struct {
	Dialect shawdoc.Dialect
	Title   string
}

// Translate tokenizes, POS-tags, and transliterates English text into a shawdoc.Document.
func (tr *Translator) Translate(english string, opts Options) *shawdoc.Document {
	dialect := opts.Dialect
	if dialect == "" {
		dialect = shawdoc.DialectReadLex
	}

	taggedParas := tr.tagger.TagText(english)
	doc := &shawdoc.Document{
		Version:    shawdoc.SchemaVersion,
		Title:      opts.Title,
		Dialect:    dialect,
		Paragraphs: make([]shawdoc.Paragraph, 0, len(taggedParas)),
	}

	for _, tp := range taggedParas {
		sp := tr.translateParagraph(tp.Tokens, dialect)
		doc.Paragraphs = append(doc.Paragraphs, sp)
	}
	return doc
}

func (tr *Translator) translateParagraph(toks []pos.TaggedToken, dialect shawdoc.Dialect) shawdoc.Paragraph {
	var out []shawdoc.Token
	n := len(toks)

	for i := 0; i < n; i++ {
		tk := toks[i]

		switch tk.Tag {
		case pos.TagSpace:
			out = append(out, shawdoc.Token{
				Kind:    shawdoc.KindSpace,
				Latin:   tk.Value,
				Shavian: tk.Value,
			})
			continue
		case pos.TagNewline:
			out = append(out, shawdoc.Token{
				Kind:    shawdoc.KindNewline,
				Latin:   "\n",
				Shavian: "\n",
			})
			continue
		case pos.TagPunctuation:
			out = append(out, shawdoc.Token{
				Kind:     shawdoc.KindPunct,
				Latin:    tk.Value,
				Shavian:  tk.Value,
				POS:      tk.POS,
				POSGroup: shawdoc.POSOther,
			})
			continue
		case pos.TagNumber:
			out = append(out, shawdoc.Token{
				Kind:     shawdoc.KindNumber,
				Latin:    tk.Value,
				Shavian:  tk.Value,
				POS:      tk.POS,
				POSGroup: shawdoc.POSOther,
			})
			continue
		case pos.TagOrdinal:
			sh := convertOrdinal(tk.Value)
			out = append(out, shawdoc.Token{
				Kind:     shawdoc.KindWord,
				Latin:    tk.Value,
				Shavian:  sh,
				POS:      tk.POS,
				POSGroup: shawdoc.GroupForPOS(tk.POS),
				Letters:  shawdoc.BuildLetters(sh, nil),
			})
			continue
		case pos.TagSymbol:
			if tk.Normal == "&" {
				// '&' stays '&' as a symbol unless user wrote "and"
				out = append(out, shawdoc.Token{
					Kind:     shawdoc.KindSymbol,
					Latin:    tk.Value,
					Shavian:  tk.Value,
					POS:      tk.POS,
					POSGroup: shawdoc.POSOther,
				})
				continue
			}
			out = append(out, shawdoc.Token{
				Kind:     shawdoc.KindSymbol,
				Latin:    tk.Value,
				Shavian:  tk.Value,
				POS:      tk.POS,
				POSGroup: shawdoc.POSOther,
			})
			continue
		}

		// Handle merged clitic pairs:
		// 1. Negated auxiliary/modal contractions: <host> + n't (e.g. don't, didn't, can't, won't, isn't)
		if i+1 < n && toks[i+1].CliticJoin && toks[i+1].Normal == "n't" {
			combinedLatin := tk.Value + toks[i+1].Value
			combinedNorm := pos.Normalize(combinedLatin)
			res := tr.lookupOrBuildNegContraction(tk, combinedLatin, combinedNorm, dialect)
			out = append(out, res)
			i++
			continue
		}

		// 2. Possessive <host> + 's (when tagged POS) or <host> + '
		if i+1 < n && toks[i+1].CliticJoin &&
			((toks[i+1].Normal == "'s" && toks[i+1].POS == "POS") || toks[i+1].Normal == "'") {
			hostTok := tr.translateWordToken(tk, toks, i, dialect)
			combinedLatin := tk.Value + toks[i+1].Value
			res := appendPossessive(hostTok, combinedLatin, toks[i+1].Normal, dialect)
			out = append(out, res)
			i++
			continue
		}

		// 3. Pronominal / auxiliary clitics ('m, 're, 've, 'll, 'd, or 's as VBZ):
		// When we reach the clitic itself (tk.CliticJoin == true), render its clitic Shavian form
		// assimilated to the preceding token's final Shavian sound!
		if tk.CliticJoin {
			prevShaw := ""
			if len(out) > 0 {
				prevShaw = out[len(out)-1].Shavian
			}
			out = append(out, translateVerbClitic(tk, prevShaw, dialect))
			continue
		}

		// 4. Normal word token
		out = append(out, tr.translateWordToken(tk, toks, i, dialect))
	}

	return shawdoc.Paragraph{Tokens: out}
}

func convertOrdinal(val string) string {
	lower := strings.ToLower(val)
	for _, suf := range []struct{ en, sh string }{
		{"st", "𐑕𐑑"},
		{"nd", "𐑯𐑛"},
		{"rd", "𐑮𐑛"},
		{"th", "𐑔"},
	} {
		if strings.HasSuffix(lower, suf.en) {
			return val[:len(val)-len(suf.en)] + suf.sh
		}
	}
	return val
}

func lastShavianRune(s string) rune {
	var last rune
	for _, r := range s {
		if shawdoc.IsShavianRune(r) {
			last = r
		}
	}
	return last
}

func isSibilantOrAffricate(r rune) bool {
	switch r {
	case '𐑕', '𐑟', '𐑖', '𐑠', '𐑗', '𐑡':
		return true
	}
	return false
}

func isUnvoicedObstruent(r rune) bool {
	switch r {
	case '𐑐', '𐑑', '𐑒', '𐑓', '𐑔', '𐑕', '𐑖', '𐑗':
		return true
	}
	return false
}

func finalSSuffix(baseShaw string, dialect shawdoc.Dialect) (suffix string, extraSyl int, extraStress []shawdoc.Stress) {
	last := lastShavianRune(baseShaw)
	if isSibilantOrAffricate(last) {
		if dialect == shawdoc.DialectReadLex {
			return "𐑩𐑟", 1, []shawdoc.Stress{shawdoc.StressNone}
		}
		return "𐑦𐑟", 1, []shawdoc.Stress{shawdoc.StressNone}
	}
	if isUnvoicedObstruent(last) {
		return "𐑕", 0, nil
	}
	return "𐑟", 0, nil
}

func finalEdSuffix(baseShaw string, dialect shawdoc.Dialect) (suffix string, extraSyl int, extraStress []shawdoc.Stress) {
	last := lastShavianRune(baseShaw)
	if last == '𐑑' || last == '𐑛' {
		if dialect == shawdoc.DialectReadLex {
			return "𐑩𐑛", 1, []shawdoc.Stress{shawdoc.StressNone}
		}
		return "𐑦𐑛", 1, []shawdoc.Stress{shawdoc.StressNone}
	}
	if isUnvoicedObstruent(last) {
		return "𐑑", 0, nil
	}
	return "𐑛", 0, nil
}

func extractVowelStresses(letters []shawdoc.Letter) []shawdoc.Stress {
	var out []shawdoc.Stress
	for _, l := range letters {
		if l.Vowel {
			out = append(out, l.Stress)
		}
	}
	return out
}

func appendPossessive(host shawdoc.Token, combinedLatin, cliticNorm string, dialect shawdoc.Dialect) shawdoc.Token {
	host.Latin = combinedLatin
	if cliticNorm == "'" {
		// Plural possessive (e.g. "dogs'")
		if dialect == shawdoc.DialectAmerican {
			host.Shavian += "’"
			host.Letters = append(host.Letters, shawdoc.Letter{Rune: "’"})
		}
		return host
	}
	suf, extraSyl, extraSt := finalSSuffix(host.Shavian, dialect)
	sep := ""
	if dialect == shawdoc.DialectAmerican {
		sep = "’"
	}
	vst := append(extractVowelStresses(host.Letters), extraSt...)
	host.Shavian = host.Shavian + sep + suf
	if host.Syllables > 0 {
		host.Syllables += extraSyl
	}
	host.Letters = shawdoc.BuildLetters(host.Shavian, vst)
	return host
}

func translateVerbClitic(tk pos.TaggedToken, prevShaw string, dialect shawdoc.Dialect) shawdoc.Token {
	last := lastShavianRune(prevShaw)
	needSchwa := shawdoc.IsShavianConsonant(last)
	var shaw string
	var vst []shawdoc.Stress
	syls := 0

	switch tk.Normal {
	case "'m":
		if needSchwa {
			shaw = "𐑩𐑥"
			vst = []shawdoc.Stress{shawdoc.StressNone}
			syls = 1
		} else {
			shaw = "𐑥"
		}
	case "'re":
		shaw = "𐑼"
		vst = []shawdoc.Stress{shawdoc.StressNone}
		syls = 1
	case "'ve":
		if needSchwa {
			shaw = "𐑩𐑝"
			vst = []shawdoc.Stress{shawdoc.StressNone}
			syls = 1
		} else {
			shaw = "𐑝"
		}
	case "'ll":
		if needSchwa {
			shaw = "𐑩𐑤"
			vst = []shawdoc.Stress{shawdoc.StressNone}
			syls = 1
		} else {
			shaw = "𐑤"
		}
	case "'d":
		if last == '𐑑' || last == '𐑛' {
			shaw = "𐑩𐑛"
			vst = []shawdoc.Stress{shawdoc.StressNone}
			syls = 1
		} else {
			shaw = "𐑛"
		}
	case "'s":
		suf, es, est := finalSSuffix(prevShaw, dialect)
		shaw = suf
		syls = es
		vst = est
	default:
		shaw = tk.Value
	}

	if dialect == shawdoc.DialectAmerican && strings.HasPrefix(tk.Normal, "'") {
		shaw = "’" + shaw
	}

	return shawdoc.Token{
		Kind:      shawdoc.KindWord,
		Latin:     tk.Value,
		Shavian:   shaw,
		POS:       tk.POS,
		POSGroup:  shawdoc.GroupForPOS(tk.POS),
		Lemma:     tk.Lemma,
		Syllables: syls,
		Letters:   shawdoc.BuildLetters(shaw, vst),
	}
}

func (tr *Translator) lookupOrBuildNegContraction(host pos.TaggedToken, combinedLatin, combinedNorm string, dialect shawdoc.Dialect) shawdoc.Token {
	// First try direct lexicon lookup for the full contraction ("don't", "didn't", "can't", "won't", "isn't", etc.)
	if v, ok := tr.lookupLexicon(combinedNorm, strings.ToLower(host.POS), dialect); ok {
		return buildWordToken(combinedLatin, host.POS, host.Lemma, false, v)
	}
	// Fallback construction (e.g. ReadLex contraction stems + n't)
	stemMap := map[string]string{
		"ai": "𐑱", "ca": "𐑒𐑭", "do": "𐑛𐑴", "wo": "𐑢𐑴", "sha": "𐑖𐑭",
	}
	if dialect == shawdoc.DialectAmerican {
		stemMap["ca"] = "𐑒𐑨"
		stemMap["sha"] = "𐑖𐑨"
	}
	var baseShaw string
	var baseSt []shawdoc.Stress
	baseSyls := 1
	if st, ok := stemMap[host.Normal]; ok {
		baseShaw = st
		baseSt = []shawdoc.Stress{shawdoc.StressPrimary}
	} else {
		ht := tr.translateWordToken(host, nil, 0, dialect)
		baseShaw = ht.Shavian
		baseSt = extractVowelStresses(ht.Letters)
		if ht.Syllables > 0 {
			baseSyls = ht.Syllables
		}
	}
	last := lastShavianRune(baseShaw)
	var shaw string
	syls := baseSyls
	vst := append([]shawdoc.Stress(nil), baseSt...)
	if shawdoc.IsShavianConsonant(last) {
		shaw = baseShaw + "𐑩𐑯𐑑"
		syls++
		vst = append(vst, shawdoc.StressNone)
	} else {
		shaw = baseShaw + "𐑯𐑑"
	}
	return shawdoc.Token{
		Kind:      shawdoc.KindWord,
		Latin:     combinedLatin,
		Shavian:   shaw,
		POS:       host.POS,
		POSGroup:  shawdoc.GroupForPOS(host.POS),
		Lemma:     host.Lemma,
		Syllables: syls,
		Letters:   shawdoc.BuildLetters(shaw, vst),
	}
}

func (tr *Translator) lookupLexicon(word, lowerPOS string, dialect shawdoc.Dialect) (data.ShawVariant, bool) {
	if dialect == shawdoc.DialectReadLex {
		if vars, ok := tr.b.ReadLex[word]; ok && len(vars) > 0 {
			return pickBestVariant(vars, lowerPOS), true
		}
		// OOV fallback to American ISLEDict for rare words / proper names absent from ReadLex
		if vars, ok := tr.b.AmericanLex[word]; ok && len(vars) > 0 {
			return pickBestVariant(vars, lowerPOS), true
		}
		return data.ShawVariant{}, false
	}

	if vars, ok := tr.b.AmericanLex[word]; ok && len(vars) > 0 {
		return pickBestVariant(vars, lowerPOS), true
	}
	return data.ShawVariant{}, false
}

func pickBestVariant(vars []data.ShawVariant, lowerPOS string) data.ShawVariant {
	if len(vars) == 1 {
		return vars[0]
	}
	// 1. Exact POS match
	for _, v := range vars {
		for _, p := range v.POS {
			if p == lowerPOS {
				return v
			}
		}
	}
	// 2. Prefix/equivalent POS fallback (e.g. NNP -> nn, NNPS -> nns, VBP/VBZ -> vb, VBN <-> VBD)
	var fallbacks []string
	switch lowerPOS {
	case "nnp":
		fallbacks = []string{"nn"}
	case "nnps":
		fallbacks = []string{"nns", "nn"}
	case "vbp", "vbz":
		fallbacks = []string{"vb"}
	case "vbn":
		fallbacks = []string{"vbd", "vb"}
	case "vbd":
		fallbacks = []string{"vbn", "vb"}
	case "jjr", "jjs":
		fallbacks = []string{"jj"}
	case "rbr", "rbs":
		fallbacks = []string{"rb"}
	}
	for _, fb := range fallbacks {
		for _, v := range vars {
			for _, p := range v.POS {
				if p == fb {
					return v
				}
			}
		}
	}
	// 3. Wildcard "0" (ReadLex)
	for _, v := range vars {
		for _, p := range v.POS {
			if p == "0" {
				return v
			}
		}
	}
	return vars[0]
}

func nextLexicalNormal(toks []pos.TaggedToken, i int) (string, string) {
	for k := i + 1; k < len(toks); k++ {
		if toks[k].Tag == pos.TagSpace || toks[k].Tag == pos.TagNewline {
			continue
		}
		return toks[k].Normal, toks[k].POS
	}
	return "", ""
}

func (tr *Translator) shouldUseNamingDot(tk pos.TaggedToken, v data.ShawVariant) bool {
	// Never prepend · if the Shavian spelling already starts with · or initialism ring point ⸰
	if strings.HasPrefix(v.Shavian, namingDot) || strings.HasPrefix(v.Shavian, "⸰") {
		return false
	}
	if tk.POS == "NNP" || tk.POS == "NNPS" {
		if tk.Normal == "i" {
			return false
		}
		// At sentence start, only apply naming dot if the word is known proper-only or not a common lowercase entry
		if tk.SentenceBeg && v.Flags&data.FlagProperOnly == 0 {
			// Check if wink-lexicon knows this word primarily as NNP/NNPS
			if cand := tr.b.POSLexicon[tk.Normal]; len(cand) > 0 && cand[0] != "NNP" && cand[0] != "NNPS" {
				return false
			}
			// If unknown prefix/coinage at sentence start without FlagProperOnly, check if ISLEDict/ReadLex has common POS
			for _, p := range v.POS {
				if p != "nnp" && p != "nnps" && p != "0" {
					return false
				}
			}
			// Also guard common productive prefixes like "multi", "anti", "pre", "non" at sentence start
			switch tk.Normal {
			case "multi", "anti", "non", "pre", "post", "sub", "inter", "intra", "co", "re", "un":
				return false
			}
		}
		firstR, _ := utf8.DecodeRuneInString(tk.Value)
		if unicode.IsUpper(firstR) || v.Flags&data.FlagProperOnly != 0 {
			return true
		}
	}
	if strings.HasPrefix(tk.POS, "NN") && v.Flags&data.FlagProperOnly != 0 {
		return true
	}
	return false
}

func buildWordToken(latin, posTag, lemma string, proper bool, v data.ShawVariant) shawdoc.Token {
	shaw := v.Shavian
	if proper && !strings.HasPrefix(shaw, namingDot) && !strings.HasPrefix(shaw, "⸰") {
		shaw = namingDot + shaw
	}
	vst := make([]shawdoc.Stress, len(v.VowelStress))
	for i, s := range v.VowelStress {
		vst[i] = shawdoc.Stress(s)
	}
	return shawdoc.Token{
		Kind:      shawdoc.KindWord,
		Latin:     latin,
		Shavian:   shaw,
		POS:       posTag,
		POSGroup:  shawdoc.GroupForPOS(posTag),
		Lemma:     lemma,
		Proper:    proper,
		Syllables: int(v.Syllables),
		Letters:   shawdoc.BuildLetters(shaw, vst),
	}
}

var reCamelCase = regexp.MustCompile(`^(?:[A-Z][a-z]+){2,}$`)
var reCamelPart = regexp.MustCompile(`[A-Z][a-z]+`)

func (tr *Translator) translateWordToken(tk pos.TaggedToken, toks []pos.TaggedToken, idx int, dialect shawdoc.Dialect) shawdoc.Token {
	lowerPOS := strings.ToLower(tk.POS)

	// ReadLex context assimilation before "to" ("have to", "has to", "used to", "supposed to")
	if dialect == shawdoc.DialectReadLex && len(toks) > 0 {
		nextNorm, _ := nextLexicalNormal(toks, idx)
		if nextNorm == "to" {
			switch tk.Normal {
			case "have":
				return buildWordToken(tk.Value, tk.POS, tk.Lemma, false, data.ShawVariant{
					Shavian: "𐑣𐑨𐑓", Syllables: 1, VowelStress: []uint8{1},
				})
			case "has":
				return buildWordToken(tk.Value, tk.POS, tk.Lemma, false, data.ShawVariant{
					Shavian: "𐑣𐑨𐑕", Syllables: 1, VowelStress: []uint8{1},
				})
			case "used":
				if tk.POS == "VBD" {
					return buildWordToken(tk.Value, tk.POS, tk.Lemma, false, data.ShawVariant{
						Shavian: "𐑿𐑕𐑑", Syllables: 1, VowelStress: []uint8{1},
					})
				}
			case "supposed":
				if tk.POS == "VBD" || tk.POS == "VBN" {
					return buildWordToken(tk.Value, tk.POS, tk.Lemma, false, data.ShawVariant{
						Shavian: "𐑕𐑩𐑐𐑴𐑕𐑑", Syllables: 2, VowelStress: []uint8{0, 1},
					})
				}
			}
		}
	}

	// 1. Direct lexicon lookup
	if v, ok := tr.lookupLexicon(tk.Normal, lowerPOS, dialect); ok {
		proper := tr.shouldUseNamingDot(tk, v)
		return buildWordToken(tk.Value, tk.POS, tk.Lemma, proper, v)
	}

	// 2. Hyphenated compound word fallback (e.g. "english-to-shavian", "multi-syllable")
	if strings.Contains(tk.Value, "-") && !strings.HasPrefix(tk.Value, "-") && !strings.HasSuffix(tk.Value, "-") {
		rawParts := strings.Split(tk.Value, "-")
		allTranslated := true
		var shawParts []string
		var allStress []shawdoc.Stress
		totalSyls := 0
		anyProper := false
		for pi, rp := range rawParts {
			if rp == "" {
				allTranslated = false
				break
			}
			probe := rp
			if tk.SentenceBeg && pi == 0 {
				probe = strings.ToLower(rp)
			}
			subToks := tr.tagger.TagSentence(probe)
			if len(subToks) != 1 {
				allTranslated = false
				break
			}
			subToks[0].Value = rp
			if tk.SentenceBeg && pi == 0 {
				subToks[0].SentenceBeg = true
			}
			st := tr.translateWordToken(subToks[0], nil, 0, dialect)
			shawParts = append(shawParts, st.Shavian)
			segSt := extractVowelStresses(st.Letters)
			if pi > 0 && st.Syllables <= 1 {
				for si := range segSt {
					if segSt[si] == shawdoc.StressPrimary {
						segSt[si] = shawdoc.StressSecondary
					}
				}
			}
			allStress = append(allStress, segSt...)
			if st.Syllables > 0 {
				totalSyls += st.Syllables
			} else {
				totalSyls++
			}
			if st.Proper {
				anyProper = true
			}
		}
		if allTranslated {
			shaw := strings.Join(shawParts, "-")
			return shawdoc.Token{
				Kind:      shawdoc.KindWord,
				Latin:     tk.Value,
				Shavian:   shaw,
				POS:       tk.POS,
				POSGroup:  shawdoc.GroupForPOS(tk.POS),
				Lemma:     tk.Lemma,
				Proper:    anyProper,
				Syllables: totalSyls,
				Letters:   shawdoc.BuildLetters(shaw, allStress),
			}
		}
	}

	// 3. Morphological fallback from Lemma (-ing, -ed, -(e)s)
	if tk.Lemma != "" && tk.Lemma != tk.Normal {
		if baseVar, ok := tr.lookupLexicon(tk.Lemma, "", dialect); ok {
			baseShaw := baseVar.Shavian
			baseSyls := int(baseVar.Syllables)
			if baseSyls == 0 {
				baseSyls = 1
			}
			baseSt := make([]shawdoc.Stress, len(baseVar.VowelStress))
			for i, s := range baseVar.VowelStress {
				baseSt[i] = shawdoc.Stress(s)
			}
			// Ensure monosyllabic lemma's vowel carries primary stress when gaining a second syllable
			hasPrimary := false
			for _, s := range baseSt {
				if s == shawdoc.StressPrimary {
					hasPrimary = true
					break
				}
			}
			if !hasPrimary && len(baseSt) > 0 {
				baseSt[0] = shawdoc.StressPrimary
			}

			switch {
			case tk.POS == "VBG" && strings.HasSuffix(tk.Normal, "ing"):
				shaw := baseShaw + "𐑦𐑙"
				vst := append(baseSt, shawdoc.StressNone)
				return shawdoc.Token{
					Kind: shawdoc.KindWord, Latin: tk.Value, Shavian: shaw,
					POS: tk.POS, POSGroup: shawdoc.GroupForPOS(tk.POS), Lemma: tk.Lemma,
					Syllables: baseSyls + 1, Letters: shawdoc.BuildLetters(shaw, vst),
				}
			case (tk.POS == "VBD" || tk.POS == "VBN") && strings.HasSuffix(tk.Normal, "ed"):
				suf, es, est := finalEdSuffix(baseShaw, dialect)
				shaw := baseShaw + suf
				vst := append(baseSt, est...)
				return shawdoc.Token{
					Kind: shawdoc.KindWord, Latin: tk.Value, Shavian: shaw,
					POS: tk.POS, POSGroup: shawdoc.GroupForPOS(tk.POS), Lemma: tk.Lemma,
					Syllables: baseSyls + es, Letters: shawdoc.BuildLetters(shaw, vst),
				}
			case (tk.POS == "NNS" || tk.POS == "NNPS" || tk.POS == "VBZ") && strings.HasSuffix(tk.Normal, "s"):
				suf, es, est := finalSSuffix(baseShaw, dialect)
				proper := tk.POS == "NNPS" || (tk.POS == "NNP")
				shaw := baseShaw + suf
				if proper && !strings.HasPrefix(shaw, namingDot) {
					shaw = namingDot + shaw
				}
				vst := append(baseSt, est...)
				return shawdoc.Token{
					Kind: shawdoc.KindWord, Latin: tk.Value, Shavian: shaw,
					POS: tk.POS, POSGroup: shawdoc.GroupForPOS(tk.POS), Lemma: tk.Lemma,
					Proper: proper, Syllables: baseSyls + es, Letters: shawdoc.BuildLetters(shaw, vst),
				}
			}
		}
	}

	// 4. Plural proper name fallback ending in "s" (e.g. "Shavians" -> stem "shavian")
	if strings.HasSuffix(tk.Normal, "s") && len(tk.Normal) > 2 {
		stem := tk.Normal[:len(tk.Normal)-1]
		if baseVar, ok := tr.lookupLexicon(stem, "nn", dialect); ok {
			suf, es, est := finalSSuffix(baseVar.Shavian, dialect)
			proper := tr.shouldUseNamingDot(tk, baseVar)
			shaw := baseVar.Shavian + suf
			if proper && !strings.HasPrefix(shaw, namingDot) {
				shaw = namingDot + shaw
			}
			vst := make([]shawdoc.Stress, 0, len(baseVar.VowelStress)+len(est))
			for _, s := range baseVar.VowelStress {
				vst = append(vst, shawdoc.Stress(s))
			}
			vst = append(vst, est...)
			return shawdoc.Token{
				Kind: shawdoc.KindWord, Latin: tk.Value, Shavian: shaw,
				POS: tk.POS, POSGroup: shawdoc.GroupForPOS(tk.POS), Lemma: tk.Lemma,
				Proper: proper, Syllables: int(baseVar.Syllables) + es,
				Letters: shawdoc.BuildLetters(shaw, vst),
			}
		}
	}

	// 5. CamelCase word splitting (e.g. "JavaScript" -> "·𐑡𐑭𐑝𐑩𐑕𐑒𐑮𐑦𐑐𐑑")
	if reCamelCase.MatchString(tk.Value) {
		pieces := reCamelPart.FindAllString(tk.Value, -1)
		var sb strings.Builder
		var vst []shawdoc.Stress
		totalSyls := 0
		for pi, piece := range pieces {
			lower := strings.ToLower(piece)
			if v, ok := tr.lookupLexicon(lower, "nn", dialect); ok {
				sb.WriteString(v.Shavian)
				totalSyls += int(v.Syllables)
				for _, s := range v.VowelStress {
					st := shawdoc.Stress(s)
					// Demote secondary component's primary stress to minor stress
					if pi > 0 && st == shawdoc.StressPrimary {
						st = shawdoc.StressSecondary
					}
					vst = append(vst, st)
				}
			} else {
				sb.WriteString(piece)
			}
		}
		proper := tk.POS == "NNP" || tk.POS == "NNPS"
		shaw := sb.String()
		if proper && !strings.HasPrefix(shaw, namingDot) {
			shaw = namingDot + shaw
		}
		return shawdoc.Token{
			Kind: shawdoc.KindWord, Latin: tk.Value, Shavian: shaw,
			POS: tk.POS, POSGroup: shawdoc.GroupForPOS(tk.POS), Lemma: tk.Lemma,
			Proper: proper, Syllables: totalSyls, Letters: shawdoc.BuildLetters(shaw, vst),
		}
	}

	// 6. Untranslatable OOV fallback: preserve original Latin text
	return shawdoc.Token{
		Kind:     shawdoc.KindWord,
		Latin:    tk.Value,
		Shavian:  tk.Value,
		POS:      tk.POS,
		POSGroup: shawdoc.GroupForPOS(tk.POS),
		Lemma:    tk.Lemma,
	}
}
