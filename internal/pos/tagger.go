package pos

import (
	"regexp"
	"strings"

	"github.com/strickyak/regarding-shavian/internal/data"
)

// Tagger performs Penn Treebank POS tagging and WordNet-based lemmatization
// ported from wink-pos-tagger and wink-lemmatizer.
type Tagger struct {
	b *data.Bundle
}

// NewTagger creates a Tagger backed by the embedded lexical bundle.
func NewTagger() (*Tagger, error) {
	b, err := data.Load()
	if err != nil {
		return nil, err
	}
	return &Tagger{b: b}, nil
}

var punctuationPOS = map[string]string{
	".": ".", "!": ".", "?": ".",
	"[": "-LRB-", "{": "-LRB-", "(": "-LRB-",
	"]": "-RRB-", "}": "-RRB-", ")": "-RRB-",
	",": ",",
	":": ":", ";": ":", "--": ":", "—": ":", "–": ":", "…": ":", "...": ":",
	"-": "HYPH",
	"\"": "\"", "'": "\"", "“": "\"", "”": "\"", "‘": "\"", "’": "\"",
}

var tagPOS = map[TokenTag]string{
	TagNumber:  "CD",
	TagOrdinal: "JJ",
}

var unknownWordSuffixPOS = map[string]string{
	"s":    "NNS",
	"us":   "NN",
	"ss":   "NN",
	"sis":  "NN",
	"ing":  "VBG",
	"ed":   "VBN",
	"ly":   "RB",
	"al":   "JJ",
	"ic":   "JJ",
	"ve":   "JJ",
	"ble":  "JJ",
	"ous":  "JJ",
	"ful":  "JJ",
	"ary":  "JJ",
	"ish":  "JJ",
	"lar":  "JJ",
	"ory":  "JJ",
	"less": "JJ",
	"ier":  "JJR",
	"est":  "JJS",
}

var yearWords = map[string]bool{
	"1990s": true, "1980s": true, "1970s": true, "1960s": true,
	"1950s": true, "1940s": true, "1930s": true, "1920s": true, "1910s": true,
	"2000s": true, "2010s": true, "2020s": true,
	"mid-1990s": true, "mid-1980s": true, "mid-1970s": true, "mid-1960s": true,
	"mid-1950s": true, "mid-1940s": true, "mid-1930s": true, "mid-1920s": true, "mid-1910s": true,
}

var lemmaExceptions = map[string]string{
	"ai":  "be",
	"ca":  "can",
	"sha": "shall",
	"'ll": "will",
	"wo":  "will",
	"'ve": "have",
	"'m":  "am",
	"'re": "be",
	"n't": "not",
	"'d":  "would",
}

type suffixRepl struct {
	suffix string
	repl   string
}

var rgxs4POS = []suffixRepl{
	{"s", ""},
	{"es", ""},
	{"ies", "y"},
	{"ing", ""},
	{"ing", "e"},
	{"ed", ""},
	{"d", ""},
	{"er", ""},
	{"r", ""},
	{"est", ""},
	{"st", ""},
	{"xes", "x"},
	{"zes", "s"},
	{"ves", "f"},
	{"ches", "ch"},
	{"shes", "sh"},
	{"men", "man"},
}

var nounLemmaRules = []suffixRepl{
	{"s", ""},
	{"ses", "s"},
	{"xes", "x"},
	{"zes", "s"},
	{"ves", "f"},
	{"ches", "ch"},
	{"shes", "sh"},
	{"men", "man"},
	{"ies", "y"},
}

var reCapWord = regexp.MustCompile(`^[A-Z][a-z]+`)

// TagText tokenizes text into paragraphs and runs POS tagging + lemmatization on each.
func (tg *Tagger) TagText(text string) []TaggedParagraph {
	paras := SplitParagraphs(text)
	for i := range paras {
		tg.TagTokens(paras[i].Tokens)
	}
	return paras
}

// TagSentence tokenizes and tags a single string, returning only non-whitespace tokens
// (convenient for direct comparison with wink-pos-tagger unit tests).
func (tg *Tagger) TagSentence(sentence string) []TaggedToken {
	toks := TokenizeParagraph(sentence)
	tg.TagTokens(toks)
	var out []TaggedToken
	for _, t := range toks {
		if t.Tag != TagSpace && t.Tag != TagNewline {
			out = append(out, t)
		}
	}
	return out
}

// TagTokens annotates tokens in place with Penn Treebank POS tags and lemmas,
// filtering out whitespace tokens during context-window evaluation so whitespace
// never disturbs delta/range offsets.
func (tg *Tagger) TagTokens(tokens []TaggedToken) {
	// Collect pointers to non-whitespace tokens.
	var lexIdx []int
	for i := range tokens {
		if tokens[i].Tag != TagSpace && tokens[i].Tag != TagNewline {
			lexIdx = append(lexIdx, i)
		}
	}
	if len(lexIdx) == 0 {
		return
	}

	poses := make([][]string, len(lexIdx))
	for k, idx := range lexIdx {
		poses[k] = tg.unigramTag(&tokens[idx])
	}

	// Run 4-pass fnTBL context rules engine.
	for pass := 0; pass < 4; pass++ {
		tg.applyContextRulesPass(tokens, lexIdx, tg.b.ContextRules[pass], poses)
	}

	// Refine imperative "please <verb>" (e.g. "Please record the new record.")
	tg.refineImperativePlease(tokens, lexIdx, poses)

	// Run lemmatizer & proper-noun refinement.
	tg.lemmatizeAndRefine(tokens, lexIdx)
}

func (tg *Tagger) refineImperativePlease(tokens []TaggedToken, lexIdx []int, poses [][]string) {
	for k := 0; k+1 < len(lexIdx); k++ {
		cur := &tokens[lexIdx[k]]
		if cur.Normal != "please" {
			continue
		}
		next := &tokens[lexIdx[k+1]]
		for _, cand := range poses[k+1] {
			if cand == "VB" {
				cur.POS = "UH"
				next.POS = "VB"
				break
			}
		}
	}
}

func (tg *Tagger) isPotentialWord(word string) bool {
	for _, sr := range rgxs4POS {
		if strings.HasSuffix(word, sr.suffix) {
			stem := word[:len(word)-len(sr.suffix)] + sr.repl
			if tg.b.WordNet[stem]&data.WNExists != 0 {
				return true
			}
		}
	}
	return false
}

func (tg *Tagger) unigramL2Tag(t *TaggedToken) []string {
	word := t.Normal
	wnMask := tg.b.WordNet[word]
	_, hasAdjEx := tg.b.AdjExceptions[word]
	_, hasNounEx := tg.b.NounExceptions[word]
	_, hasVerbEx := tg.b.VerbExceptions[word]

	var pos string
	if wnMask&data.WNExists != 0 || hasAdjEx || hasNounEx || hasVerbEx || tg.isPotentialWord(word) {
		if wnMask&data.WNFirstSense15 != 0 && reCapWord.MatchString(t.Value) {
			pos = "NNP"
		} else {
			for _, k := range []int{4, 3, 2, 1} {
				if len(word) >= k {
					if p, ok := unknownWordSuffixPOS[word[len(word)-k:]]; ok {
						pos = p
						break
					}
				}
			}
			if pos == "" && strings.HasPrefix(word, "un") && len(tg.b.POSLexicon[word[2:]]) > 0 {
				pos = "JJ"
			}
		}
	} else {
		pos = "NNP"
	}

	switch pos {
	case "":
		return []string{"NN", "VBP", "VB"}
	case "NNS":
		return []string{"NNS", "VBZ"}
	case "VBN":
		return []string{"VBD", "VBN"}
	default:
		return []string{pos}
	}
}

func (tg *Tagger) unigramTag(t *TaggedToken) []string {
	if t.Tag == TagPunctuation {
		if p, ok := punctuationPOS[t.Value]; ok {
			t.POS = p
		} else if p, ok := punctuationPOS[t.Normal]; ok {
			t.POS = p
		} else {
			t.POS = t.Value
		}
		return []string{t.POS}
	}
	if t.Tag == TagSymbol && t.Value != "&" && t.Value != "%" {
		t.POS = "NN"
		return []string{t.POS}
	}
	if p, ok := tagPOS[t.Tag]; ok {
		t.POS = p
		return []string{t.POS}
	}
	cand, ok := tg.b.POSLexicon[t.Normal]
	if !ok || len(cand) == 0 {
		cand = tg.unigramL2Tag(t)
	}
	t.POS = cand[0]
	return cand
}

func tokenField(t *TaggedToken, prop data.RuleProp) string {
	switch prop {
	case data.PropNormal:
		return t.Normal
	case data.PropPOS:
		return t.POS
	case data.PropValue:
		return t.Value
	default:
		return ""
	}
}

func (tg *Tagger) applyContextRulesPass(tokens []TaggedToken, lexIdx []int, ruleMap map[string][]data.ContextRule, poses [][]string) {
	n := len(lexIdx)
	for cti := 0; cti < n; cti++ {
		curTok := &tokens[lexIdx[cti]]
		rules := ruleMap[curTok.POS]
		if len(rules) == 0 {
			continue
		}
		for r := range rules {
			if evalContextRule(tokens, lexIdx, cti, &rules[r], poses[cti]) {
				break
			}
		}
	}
}

func evalContextRule(tokens []TaggedToken, lexIdx []int, cti int, cr *data.ContextRule, validPOS []string) bool {
	n := len(lexIdx)
	for i := range cr.Preds {
		p := &cr.Preds[i]
		switch p.Op {
		case data.OpAtDelta:
			ti := cti + int(p.Delta)
			if ti < 0 || ti >= n || !p.Matches(tokenField(&tokens[lexIdx[ti]], p.Prop)) {
				return false
			}
		case data.OpInRange:
			matched := false
			for off := int(p.RangeMin); off <= int(p.RangeMax); off++ {
				ti := cti + off
				if ti >= 0 && ti < n && p.Matches(tokenField(&tokens[lexIdx[ti]], p.Prop)) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
	}
	// Apply only if WillBe is among valid candidate POS tags for this token.
	valid := false
	for _, vp := range validPOS {
		if vp == cr.WillBe {
			valid = true
			break
		}
	}
	if !valid {
		return false
	}
	target := cti + int(cr.ThenPosAt)
	if target >= 0 && target < n {
		tokens[lexIdx[target]].POS = cr.WillBe
		return true
	}
	return false
}

func (tg *Tagger) isWordNetAdj(w string) bool {
	return tg.b.WordNet[w]&data.WNAdj != 0
}

func (tg *Tagger) isWordNetNoun(w string) bool {
	return tg.b.WordNet[w]&data.WNNoun != 0
}

func (tg *Tagger) isWordNetVerb(w string) bool {
	return tg.b.WordNet[w]&data.WNVerb != 0
}

// LemmatizeAdjective reduces a comparative/superlative adjective to its base form.
func (tg *Tagger) LemmatizeAdjective(adj string) string {
	if ex, ok := tg.b.AdjExceptions[adj]; ok {
		return ex
	}
	var stem string
	if strings.HasSuffix(adj, "est") {
		stem = adj[:len(adj)-3]
	} else if strings.HasSuffix(adj, "er") {
		stem = adj[:len(adj)-2]
	} else {
		return adj
	}
	if tg.isWordNetAdj(stem) {
		return stem
	}
	if tg.isWordNetAdj(stem + "e") {
		return stem + "e"
	}
	return adj
}

// LemmatizeVerb reduces an inflected English verb to its infinitive/base form.
func (tg *Tagger) LemmatizeVerb(verb string) string {
	if ex, ok := tg.b.VerbExceptions[verb]; ok {
		return ex
	}
	if strings.HasSuffix(verb, "s") && len(verb) > 1 {
		stem := verb[:len(verb)-1]
		if tg.isWordNetVerb(stem) {
			return stem
		}
	}
	if strings.HasSuffix(verb, "ies") && len(verb) > 3 {
		stem := verb[:len(verb)-3] + "y"
		if tg.isWordNetVerb(stem) {
			return stem
		}
	}
	var stem string
	switch {
	case strings.HasSuffix(verb, "ing") && len(verb) > 3:
		stem = verb[:len(verb)-3]
	case strings.HasSuffix(verb, "ed") && len(verb) > 2:
		stem = verb[:len(verb)-2]
	case strings.HasSuffix(verb, "es") && len(verb) > 2:
		stem = verb[:len(verb)-2]
	default:
		return verb
	}
	if tg.isWordNetVerb(stem) {
		return stem
	}
	if tg.isWordNetVerb(stem + "e") {
		return stem + "e"
	}
	// Handle doubled consonant before -ing / -ed (e.g. "blogging" -> "blog", "stopped" -> "stop")
	if len(stem) >= 3 && stem[len(stem)-1] == stem[len(stem)-2] {
		undoubled := stem[:len(stem)-1]
		if tg.isWordNetVerb(undoubled) {
			return undoubled
		}
	}
	return verb
}

// LemmatizeNoun reduces a plural English noun to its singular form.
func (tg *Tagger) LemmatizeNoun(noun string) string {
	if ex, ok := tg.b.NounExceptions[noun]; ok {
		return ex
	}
	for _, r := range nounLemmaRules {
		if strings.HasSuffix(noun, r.suffix) && len(noun) > len(r.suffix) {
			cand := noun[:len(noun)-len(r.suffix)] + r.repl
			if tg.isWordNetNoun(cand) {
				return cand
			}
		}
	}
	return noun
}

func (tg *Tagger) isProperOnlyInLexicons(w string) bool {
	if vars := tg.b.ReadLex[w]; len(vars) > 0 {
		return vars[0].Flags&data.FlagProperOnly != 0
	}
	if vars := tg.b.AmericanLex[w]; len(vars) > 0 {
		return vars[0].Flags&data.FlagProperOnly != 0
	}
	return false
}

func (tg *Tagger) lemmatizeAndRefine(tokens []TaggedToken, lexIdx []int) {
	for k, idx := range lexIdx {
		t := &tokens[idx]
		w := t.Normal
		if yearWords[w] {
			t.POS = "CD"
		}
		if lem, ok := lemmaExceptions[w]; ok {
			t.Lemma = lem
			continue
		}
		if len(t.POS) == 0 || len(t.Value) == 0 {
			continue
		}
		isCap := t.Value[0] >= 'A' && t.Value[0] <= 'Z'
		// Mid-sentence capitalized surname following an NNP (e.g. "Kingsley Read won")
		// where a finite verb immediately follows should be treated as NNP rather than VBD/VBP.
		if isCap && !t.SentenceBeg && w != "i" && t.POS[0] == 'V' && k > 0 && tokens[lexIdx[k-1]].POS == "NNP" {
			if k+1 >= len(lexIdx) || tokens[lexIdx[k+1]].POS[0] == 'V' || tokens[lexIdx[k+1]].POS == "MD" || tokens[lexIdx[k+1]].Tag == TagPunctuation {
				t.POS = "NNP"
				t.Lemma = w
				continue
			}
		}
		// Only promote capitalized common nouns/adjectives to NNP when they appear
		// mid-sentence OR when the dictionary knows they are exclusively proper names.
		// This prevents sentence-initial "Books are fun." or "Green apples..." from
		// turning into spurious NNP proper names!
		promoteToNNP := isCap && (!t.SentenceBeg || tg.isProperOnlyInLexicons(w))

		switch t.POS[0] {
		case 'J':
			if promoteToNNP {
				t.Lemma = w
				t.POS = "NNP"
			} else if len(t.POS) > 2 {
				t.Lemma = tg.LemmatizeAdjective(w)
			} else {
				t.Lemma = w
			}
		case 'V':
			if len(t.POS) > 2 {
				if w == "'s" {
					t.Lemma = "be"
				} else {
					t.Lemma = tg.LemmatizeVerb(w)
				}
			} else {
				t.Lemma = w
			}
		case 'N':
			if promoteToNNP {
				t.Lemma = w
				if t.POS == "NNS" || t.POS == "NNPS" {
					t.POS = "NNPS"
				} else {
					t.POS = "NNP"
				}
			} else if t.POS != "NNP" && t.POS != "NNPS" && len(t.POS) > 2 {
				t.Lemma = tg.LemmatizeNoun(w)
			} else {
				t.Lemma = w
			}
		case 'M':
			t.Lemma = tg.LemmatizeVerb(w)
		}
	}
}
