// Command build-data compiles upstream MIT lexical and POS-tagging datasets
// (ReadLex, ISLEDict/to-shavian, and winkJS) into internal/data/compiled.bin.gz
// using 100% pure Go (no Node.js or external tools required).
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/strickyak/regarding-shavian/internal/data"
	"github.com/strickyak/regarding-shavian/pkg/shawdoc"
)

func main() {
	var (
		toShavianDir = flag.String("to-shavian", "/home/strick/github.com/nwah/to-shavian", "path to nwah/to-shavian repo")
		winkPOSDir   = flag.String("wink-pos", "/home/strick/github.com/winkjs/wink-pos-tagger", "path to wink-pos-tagger repo")
		winkLexDir   = flag.String("wink-lexicon", "/tmp/regarding-shavian-refs/wink-lexicon", "path to wink-lexicon repo")
		readlexDir   = flag.String("readlex", "/tmp/regarding-shavian-refs/readlex", "path to Shavian-info/readlex repo")
		outPath      = flag.String("out", "internal/data/compiled.bin.gz", "output gzipped bundle path")
	)
	flag.Parse()

	bundle := &data.Bundle{}
	var err error

	log.Printf("Compiling wink-lexicon POS dictionary...")
	bundle.POSLexicon, err = parseWinkPOSLexicon(filepath.Join(*winkLexDir, "src", "lexicon.js"))
	if err != nil {
		log.Fatalf("parseWinkPOSLexicon: %v", err)
	}
	log.Printf("  POSLexicon entries: %d", len(bundle.POSLexicon))

	log.Printf("Compiling wink-lexicon WordNet sense bitmasks & lemmatizer exceptions...")
	bundle.WordNet, err = parseWordNetSenses(
		filepath.Join(*winkLexDir, "src", "wn-words.js"),
		filepath.Join(*winkLexDir, "src", "wn-word-senses.js"),
	)
	if err != nil {
		log.Fatalf("parseWordNetSenses: %v", err)
	}
	log.Printf("  WordNet entries: %d", len(bundle.WordNet))

	bundle.AdjExceptions, err = parseExceptionMap(filepath.Join(*winkLexDir, "src", "wn-adjective-exceptions.js"))
	if err != nil {
		log.Fatalf("parse adj exceptions: %v", err)
	}
	bundle.NounExceptions, err = parseExceptionMap(filepath.Join(*winkLexDir, "src", "wn-noun-exceptions.js"))
	if err != nil {
		log.Fatalf("parse noun exceptions: %v", err)
	}
	bundle.VerbExceptions, err = parseExceptionMap(filepath.Join(*winkLexDir, "src", "wn-verb-exceptions.js"))
	if err != nil {
		log.Fatalf("parse verb exceptions: %v", err)
	}
	log.Printf("  Exceptions: adj=%d noun=%d verb=%d",
		len(bundle.AdjExceptions), len(bundle.NounExceptions), len(bundle.VerbExceptions))

	ruleFiles := [4]string{
		"value-rules-le0.js",
		"pos-rules-le0.js",
		"value-rules-ge0.js",
		"pos-rules-ge0.js",
	}
	totalRules := 0
	for i, rf := range ruleFiles {
		rm, err := parseContextRuleFile(filepath.Join(*winkPOSDir, "src", "rules", rf))
		if err != nil {
			log.Fatalf("parseContextRuleFile(%s): %v", rf, err)
		}
		bundle.ContextRules[i] = rm
		for _, list := range rm {
			totalRules += len(list)
		}
	}
	log.Printf("  Context rules across 4 passes: %d", totalRules)

	log.Printf("Compiling ISLEDict American Shavian + Stress lexicon...")
	bundle.AmericanLex, err = compileISLEDict(filepath.Join(*toShavianDir, "src", "data", "ISLEDict.txt"))
	if err != nil {
		log.Fatalf("compileISLEDict: %v", err)
	}
	log.Printf("  AmericanLex headwords: %d", len(bundle.AmericanLex))

	log.Printf("Compiling ReadLex orthodox Shavian + Stress lexicon...")
	bundle.ReadLex, err = compileReadLex(
		filepath.Join(*readlexDir, "kingsleyreadlexicon.tsv"),
		filepath.Join(*readlexDir, "readlex_converter.json"),
		bundle.AmericanLex,
	)
	if err != nil {
		log.Fatalf("compileReadLex: %v", err)
	}
	log.Printf("  ReadLex headwords: %d", len(bundle.ReadLex))

	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		log.Fatalf("mkdir: %v", err)
	}
	f, err := os.Create(*outPath)
	if err != nil {
		log.Fatalf("create %s: %v", *outPath, err)
	}
	if err := data.Encode(f, bundle); err != nil {
		f.Close()
		log.Fatalf("encode bundle: %v", err)
	}
	if err := f.Close(); err != nil {
		log.Fatalf("close bundle: %v", err)
	}
	st, _ := os.Stat(*outPath)
	log.Printf("Wrote %s (%d bytes / %.2f MiB)", *outPath, st.Size(), float64(st.Size())/(1024*1024))
}

func unescapeJSSingleQuoted(s string) string {
	s = strings.ReplaceAll(s, `\'`, `'`)
	s = strings.ReplaceAll(s, `\\`, `\`)
	return s
}

func parseWinkPOSLexicon(path string) (map[string][]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	reTagVar := regexp.MustCompile(`^var\s+([A-Z0-9_$]+)\s*=\s*'([^']+)'\s*;`)
	reArrVar := regexp.MustCompile(`^var\s+(A_[A-Z0-9_$]+)\s*=\s*\[\s*([^\]]+)\s*\]\s*;`)
	reDot := regexp.MustCompile(`^lexicon\.([A-Za-z0-9_$]+)\s*=\s*(A_[A-Z0-9_$]+)\s*;`)
	reBracket := regexp.MustCompile(`^lexicon\[\s*'((?:\\'|[^'])+)'\s*\]\s*=\s*(A_[A-Z0-9_$]+)\s*;`)

	tagVars := map[string]string{}
	arrVars := map[string][]string{}
	out := map[string][]string{}

	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") {
			continue
		}
		if m := reTagVar.FindStringSubmatch(line); m != nil {
			tagVars[m[1]] = m[2]
			continue
		}
		if m := reArrVar.FindStringSubmatch(line); m != nil {
			parts := strings.Split(m[2], ",")
			tags := make([]string, 0, len(parts))
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if tv, ok := tagVars[p]; ok {
					tags = append(tags, tv)
				} else {
					tags = append(tags, p)
				}
			}
			arrVars[m[1]] = tags
			continue
		}
		if m := reDot.FindStringSubmatch(line); m != nil {
			tags, ok := arrVars[m[2]]
			if !ok {
				return nil, fmt.Errorf("unknown POS array var %q", m[2])
			}
			out[m[1]] = tags
			continue
		}
		if m := reBracket.FindStringSubmatch(line); m != nil {
			tags, ok := arrVars[m[2]]
			if !ok {
				return nil, fmt.Errorf("unknown POS array var %q", m[2])
			}
			out[unescapeJSSingleQuoted(m[1])] = tags
			continue
		}
	}
	return out, sc.Err()
}

func parseWordNetSenses(wordsPath, sensesPath string) (map[string]uint8, error) {
	wRaw, err := os.ReadFile(wordsPath)
	if err != nil {
		return nil, err
	}
	reDot := regexp.MustCompile(`^words\.([A-Za-z0-9_$]+)\s*=\s*(\d+)\s*;`)
	reBracket := regexp.MustCompile(`^words\[\s*'((?:\\'|[^'])+)'\s*\]\s*=\s*(\d+)\s*;`)

	wordIdx := make(map[string]int, 80000)
	sc := bufio.NewScanner(strings.NewReader(string(wRaw)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if m := reDot.FindStringSubmatch(line); m != nil {
			idx, _ := strconv.Atoi(m[2])
			wordIdx[m[1]] = idx
		} else if m := reBracket.FindStringSubmatch(line); m != nil {
			idx, _ := strconv.Atoi(m[2])
			wordIdx[unescapeJSSingleQuoted(m[1])] = idx
		}
	}

	sRaw, err := os.ReadFile(sensesPath)
	if err != nil {
		return nil, err
	}
	reSenseConst := regexp.MustCompile(`^const\s+(s_[0-9_]+)\s*=\s*\[\s*([^\]]+)\s*\]\s*;`)
	senseMasks := map[string]uint8{}
	var idxMasks []uint8
	inArray := false

	sc = bufio.NewScanner(strings.NewReader(string(sRaw)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !inArray {
			if m := reSenseConst.FindStringSubmatch(line); m != nil {
				parts := strings.Split(m[2], ",")
				mask := data.WNExists
				for i, p := range parts {
					n, err := strconv.Atoi(strings.TrimSpace(p))
					if err != nil {
						continue
					}
					if i == 0 && n == 15 {
						mask |= data.WNFirstSense15
					}
					if n < 2 {
						mask |= data.WNAdj
					} else if n > 2 && n < 29 {
						mask |= data.WNNoun
					} else if n > 28 && n < 44 {
						mask |= data.WNVerb
					}
				}
				senseMasks[m[1]] = mask
				continue
			}
			if strings.HasPrefix(line, "const wordIndex2Sense") && strings.Contains(line, "[") {
				inArray = true
			}
			continue
		}
		if strings.HasPrefix(line, "];") {
			inArray = false
			continue
		}
		entry := strings.TrimSuffix(line, ",")
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		m, ok := senseMasks[entry]
		if !ok {
			m = data.WNExists
		}
		idxMasks = append(idxMasks, m)
	}

	out := make(map[string]uint8, len(wordIdx))
	for w, idx := range wordIdx {
		if idx >= 0 && idx < len(idxMasks) {
			out[w] = idxMasks[idx]
		} else {
			out[w] = data.WNExists
		}
	}
	return out, nil
}

func parseExceptionMap(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	reConst := regexp.MustCompile(`^const\s+([A-Za-z0-9_$]+)\s*=\s*'((?:\\'|[^'])+)'\s*;`)
	reDot := regexp.MustCompile(`^exceptions\.([A-Za-z0-9_$]+)\s*=\s*([A-Za-z0-9_$]+|'[^']+')\s*;`)
	reBracket := regexp.MustCompile(`^exceptions\[\s*'((?:\\'|[^'])+)'\s*\]\s*=\s*([A-Za-z0-9_$]+|'[^']+')\s*;`)

	consts := map[string]string{}
	out := map[string]string{}
	resolveRHS := func(rhs string) string {
		if strings.HasPrefix(rhs, "'") && strings.HasSuffix(rhs, "'") {
			return unescapeJSSingleQuoted(rhs[1 : len(rhs)-1])
		}
		if v, ok := consts[rhs]; ok {
			return v
		}
		return rhs
	}

	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if m := reConst.FindStringSubmatch(line); m != nil {
			consts[m[1]] = unescapeJSSingleQuoted(m[2])
		} else if m := reDot.FindStringSubmatch(line); m != nil {
			out[m[1]] = resolveRHS(m[2])
		} else if m := reBracket.FindStringSubmatch(line); m != nil {
			out[unescapeJSSingleQuoted(m[1])] = resolveRHS(m[2])
		}
	}
	return out, sc.Err()
}

func parseContextRuleFile(path string) (map[string][]data.ContextRule, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	reTopKey := regexp.MustCompile(`^  ([A-Za-z0-9$]+):\s*\[`)
	rePredDelta := regexp.MustCompile(`op:\s*K\.TEST_VALUE_AT_DELTA,\s*operand:\s*\{\s*property:\s*'([^']+)',\s*delta:\s*(-?\d+)\s*\},\s*matches:\s*/([^/]+)/`)
	rePredRange := regexp.MustCompile(`op:\s*K\.TEST_VALUE_IN_RANGE,\s*operand:\s*\{\s*property:\s*'([^']+)',\s*range:\s*\[\s*(-?\d+),\s*(-?\d+)\s*\]\s*\},\s*matches:\s*/([^/]+)/`)
	reThenPos := regexp.MustCompile(`thenPosAt:\s*(-?\d+)`)
	reWillBe := regexp.MustCompile(`willBe:\s*'([^']+)'`)

	out := map[string][]data.ContextRule{}
	var curKey string
	var curPreds []data.RulePred
	var curThenAt int8

	parseProp := func(s string) (data.RuleProp, error) {
		switch s {
		case "normal":
			return data.PropNormal, nil
		case "pos":
			return data.PropPOS, nil
		case "value":
			return data.PropValue, nil
		default:
			return 0, fmt.Errorf("unknown rule property %q", s)
		}
	}

	parseRegexPattern := func(pat string) (data.MatchKind, []string, error) {
		switch pat {
		case "..ing$":
			return data.MatchSuffixIngMin5, nil, nil
		case "^.$":
			return data.MatchOneRune, nil, nil
		case "^PRP$$":
			// wink-pos-tagger wrote /^PRP$$/ intending PRP$ (while JS regex matched "PRP").
			// Supporting both "PRP$" and "PRP" handles the intended possessive pronoun rule cleanly!
			return data.MatchAnyOf, []string{"PRP$", "PRP"}, nil
		}
		alts := strings.Split(pat, "|")
		vals := make([]string, 0, len(alts))
		for _, a := range alts {
			if !strings.HasPrefix(a, "^") || !strings.HasSuffix(a, "$") {
				return 0, nil, fmt.Errorf("unsupported regex alternative %q in %q", a, pat)
			}
			lit := a[1 : len(a)-1]
			vals = append(vals, lit)
		}
		return data.MatchAnyOf, vals, nil
	}

	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for sc.Scan() {
		rawLine := sc.Text()
		if m := reTopKey.FindStringSubmatch(rawLine); m != nil {
			curKey = m[1]
			continue
		}
		line := strings.TrimSpace(rawLine)
		if m := rePredDelta.FindStringSubmatch(line); m != nil {
			prop, err := parseProp(m[1])
			if err != nil {
				return nil, err
			}
			delta, _ := strconv.Atoi(m[2])
			kind, vals, err := parseRegexPattern(m[3])
			if err != nil {
				return nil, err
			}
			curPreds = append(curPreds, data.RulePred{
				Op: data.OpAtDelta, Prop: prop, Delta: int8(delta),
				Kind: kind, Values: vals,
			})
			continue
		}
		if m := rePredRange.FindStringSubmatch(line); m != nil {
			prop, err := parseProp(m[1])
			if err != nil {
				return nil, err
			}
			rMin, _ := strconv.Atoi(m[2])
			rMax, _ := strconv.Atoi(m[3])
			kind, vals, err := parseRegexPattern(m[4])
			if err != nil {
				return nil, err
			}
			curPreds = append(curPreds, data.RulePred{
				Op: data.OpInRange, Prop: prop, RangeMin: int8(rMin), RangeMax: int8(rMax),
				Kind: kind, Values: vals,
			})
			continue
		}
		if m := reThenPos.FindStringSubmatch(line); m != nil {
			v, _ := strconv.Atoi(m[1])
			curThenAt = int8(v)
			continue
		}
		if m := reWillBe.FindStringSubmatch(line); m != nil {
			if curKey == "" || len(curPreds) == 0 {
				return nil, fmt.Errorf("unexpected willBe %q without active rule", m[1])
			}
			out[curKey] = append(out[curKey], data.ContextRule{
				Preds:     curPreds,
				ThenPosAt: curThenAt,
				WillBe:    m[1],
			})
			curPreds = nil
			curThenAt = 0
		}
	}
	return out, sc.Err()
}

// --- ISLEDict -> General American Shavian + Stress compiler ---

type ipaMapping struct {
	patRunes []rune
	shaw     string
}

func getOrderedIPAMapping() []ipaMapping {
	raw := map[string]string{
		// consonants
		"p": "𐑐", "b": "𐑚", "d": "𐑛", "t": "𐑑", "k": "𐑒", "g": "𐑜",
		"f": "𐑓", "v": "𐑝", "ɵ": "𐑔", "ð": "𐑞", "s": "𐑕", "z": "𐑟",
		"ʃ": "𐑖", "ʒ": "𐑠", "tʃ": "𐑗", "dʒ": "𐑡", "j": "𐑘", "w": "𐑢",
		"ŋ": "𐑙", "h": "𐑣", "l̩": "𐑩𐑤", "l": "𐑤", "ɹ": "𐑮", "r": "𐑮",
		"m": "𐑥", "n": "𐑯", "n̩": "𐑩𐑯",
		// vowels
		"ɪ": "𐑦", "i": "𐑰", "iː": "𐑰", "ɛ": "𐑧", "eɪ": "𐑱", "ei": "𐑱",
		"æ": "𐑨", "ɑɪ": "𐑲", "aɪ": "𐑲", "ə": "𐑩", "ʌ": "𐑳", "ɒ": "𐑪",
		"oʊ": "𐑴", "ʊ": "𐑫", "u": "𐑵", "aʊ": "𐑬", "ɔi": "𐑶", "ɔɪ": "𐑶",
		"ɑ": "𐑭", "ɑː": "𐑭", "ɔ": "𐑷", "ɔː": "𐑷", "iə": "𐑾", "ju": "𐑿",
		// r-colored
		"ɑɹ": "𐑸", "ɑːɹ": "𐑸", "ɔɹ": "𐑹", "ɔəɹ": "𐑹",
		"ɛəɹ": "𐑺", "ɛɹ": "𐑺", "ɝ": "𐑻", "ɜɹ": "𐑻",
		"ɚ": "𐑼", "əɹ": "𐑼", "ɪɹ": "𐑽", "ɪəɹ": "𐑽",
	}
	list := make([]ipaMapping, 0, len(raw))
	for k, v := range raw {
		list = append(list, ipaMapping{patRunes: []rune(k), shaw: v})
	}
	sort.Slice(list, func(i, j int) bool {
		if len(list[i].patRunes) != len(list[j].patRunes) {
			return len(list[i].patRunes) > len(list[j].patRunes)
		}
		return string(list[i].patRunes) < string(list[j].patRunes)
	})
	return list
}

func runesHasPrefix(s, prefix []rune) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := range prefix {
		if s[i] != prefix[i] {
			return false
		}
	}
	return true
}

func convertISLESyllable(phones []string, mapping []ipaMapping) (string, []uint8) {
	var clean []rune
	var stressAt []uint8
	for _, ph := range phones {
		var pending uint8
		for _, r := range ph {
			switch r {
			case 'ˈ':
				pending = 1
			case 'ˌ':
				if pending == 0 {
					pending = 2
				}
			case '˺':
				// unreleased stop diacritic: ignore
			default:
				clean = append(clean, r)
				stressAt = append(stressAt, pending)
				pending = 0
			}
		}
	}

	var out strings.Builder
	var vowelStress []uint8
	pos := 0
	for pos < len(clean) {
		matched := false
		for _, m := range mapping {
			if runesHasPrefix(clean[pos:], m.patRunes) {
				var st uint8
				for k := 0; k < len(m.patRunes); k++ {
					s := stressAt[pos+k]
					if s == 1 || (s == 2 && st == 0) {
						st = s
					}
				}
				for _, sr := range m.shaw {
					out.WriteRune(sr)
					if shawdoc.IsShavianVowel(sr) {
						vowelStress = append(vowelStress, st)
						st = 0
					}
				}
				pos += len(m.patRunes)
				matched = true
				break
			}
		}
		if !matched {
			r := clean[pos]
			out.WriteRune(r)
			if shawdoc.IsShavianVowel(r) {
				vowelStress = append(vowelStress, stressAt[pos])
			}
			pos++
		}
	}
	return out.String(), vowelStress
}

var reTrailingWeight = regexp.MustCompile(`_\d+\.\d+$`)

func compileISLEDict(path string) (map[string][]data.ShawVariant, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	mapping := getOrderedIPAMapping()
	type rawEntry struct {
		rawTags     []string
		normPOS     []string
		posKey      string
		shavian     string
		syllables   uint8
		vowelStress []uint8
		hasStress   bool
	}
	byHeadword := make(map[string][]rawEntry, 180000)

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		entry := fields[0]
		headword := entry
		var rawTags []string
		if idx := strings.IndexByte(entry, '('); idx >= 0 && strings.HasSuffix(entry, ")") {
			headword = entry[:idx]
			tstr := entry[idx+1 : len(entry)-1]
			if tstr != "" {
				rawTags = strings.Split(tstr, ",")
			}
		}

		// Extract POS tags (matching nwah/to-shavian build-lexicon.js normalizePPOS)
		var normPOS []string
		seenPOS := map[string]bool{}
		for _, t := range rawTags {
			if t == "" || strings.HasPrefix(t, "+") || strings.HasPrefix(t, "root:") {
				continue
			}
			clean := reTrailingWeight.ReplaceAllString(t, "")
			// Keep base tag as well if nnp_person -> also record nnp_person so isName logic knows,
			// while base matching uses base POS tags.
			base := clean
			if u := strings.IndexByte(clean, '_'); u >= 0 {
				base = clean[:u]
			}
			if !seenPOS[base] {
				seenPOS[base] = true
				normPOS = append(normPOS, base)
			}
		}
		sortedPOS := append([]string(nil), normPOS...)
		sort.Strings(sortedPOS)
		posKey := strings.Join(sortedPOS, ",")

		// Pronunciation is between first "#" and final "#"
		pronStr := strings.Join(fields[2:len(fields)-1], " ")
		wordParts := strings.Split(pronStr, " # ")
		var shawWords []string
		var allStress []uint8
		totalSyls := 0
		for _, wp := range wordParts {
			sylParts := strings.Split(wp, " . ")
			var sb strings.Builder
			for _, sp := range sylParts {
				sp = strings.TrimSpace(sp)
				if sp == "" {
					continue
				}
				totalSyls++
				sh, vst := convertISLESyllable(strings.Fields(sp), mapping)
				sb.WriteString(sh)
				allStress = append(allStress, vst...)
			}
			shawWords = append(shawWords, sb.String())
		}
		if totalSyls == 0 {
			totalSyls = 1
		}
		if totalSyls > 255 {
			totalSyls = 255
		}
		hasSt := false
		for _, st := range allStress {
			if st > 0 {
				hasSt = true
				break
			}
		}
		shawFull := strings.Join(shawWords, " ")
		byHeadword[headword] = append(byHeadword[headword], rawEntry{
			rawTags:     rawTags,
			normPOS:     normPOS,
			posKey:      posKey,
			shavian:     shawFull,
			syllables:   uint8(totalSyls),
			vowelStress: allStress,
			hasStress:   hasSt,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	out := make(map[string][]data.ShawVariant, len(byHeadword))
	for hw, list := range byHeadword {
		// Determine whether headword is proper-only across its entries (matching to-shavian isName).
		hasNnpSub := false
		hasCommon := false
		for _, e := range list {
			for _, rt := range e.rawTags {
				if strings.HasPrefix(rt, "nnp_") || rt == "nnp" || rt == "nnps" {
					if strings.HasPrefix(rt, "nnp_") {
						hasNnpSub = true
					}
				}
				if rt == "nn" || rt == "nns" || rt == "jj" || rt == "rb" ||
					strings.HasPrefix(rt, "vb") || rt == "dt" || rt == "in" || rt == "cc" || rt == "prp" {
					hasCommon = true
				}
			}
		}
		var flags uint8
		if hasNnpSub && !hasCommon {
			flags |= data.FlagProperOnly
		}

		// Group by posKey while preserving first-seen posKey order.
		var posKeys []string
		grouped := map[string][]rawEntry{}
		for _, e := range list {
			if _, ok := grouped[e.posKey]; !ok {
				posKeys = append(posKeys, e.posKey)
			}
			grouped[e.posKey] = append(grouped[e.posKey], e)
		}

		vars := make([]data.ShawVariant, 0, len(posKeys))
		for _, pk := range posKeys {
			alts := grouped[pk]
			sort.SliceStable(alts, func(i, j int) bool {
				a, b := alts[i], alts[j]
				// 1. Prefer entries that carry explicit stress markers (fixes unstressed wind(nn) bug).
				if a.hasStress != b.hasStress {
					return a.hasStress
				}
				// 2. Prefer /w/ over /hw/ (𐑣𐑢).
				aHW := strings.Contains(a.shavian, "𐑣𐑢")
				bHW := strings.Contains(b.shavian, "𐑣𐑢")
				if aHW != bHW {
					return !aHW
				}
				// 3. Prefer longer rune count to avoid fast-speech elisions.
				aLen := utf8.RuneCountInString(a.shavian)
				bLen := utf8.RuneCountInString(b.shavian)
				return aLen > bLen
			})
			best := alts[0]
			vars = append(vars, data.ShawVariant{
				Shavian:     best.shavian,
				POS:         best.normPOS,
				Syllables:   best.syllables,
				VowelStress: best.vowelStress,
				Flags:       flags,
			})
		}
		out[hw] = vars
	}

	// Apply curated high-frequency General American overrides (Kingsley Read word-signs + ISLEDict bugfixes).
	out["to"] = []data.ShawVariant{{Shavian: "𐑑", POS: []string{"0"}, Syllables: 1}}
	out["the"] = []data.ShawVariant{{Shavian: "𐑞", POS: []string{"0"}, Syllables: 1}}
	out["and"] = []data.ShawVariant{{Shavian: "𐑯", POS: []string{"0"}, Syllables: 1}}
	out["of"] = []data.ShawVariant{{Shavian: "𐑝", POS: []string{"0"}, Syllables: 1}}
	out["a"] = []data.ShawVariant{
		{Shavian: "𐑩", POS: []string{"dt"}, Syllables: 1, VowelStress: []uint8{0}},
		{Shavian: "𐑱", POS: []string{"sym", "nn", "ls"}, Syllables: 1, VowelStress: []uint8{1}},
	}
	out["ate"] = []data.ShawVariant{
		{Shavian: "𐑱𐑑", POS: []string{"vbd", "vb"}, Syllables: 1, VowelStress: []uint8{1}},
	}

	return out, nil
}

// --- ReadLex -> Orthodox Kingsley Read Shavian + Stress compiler ---

type tsvRow struct {
	latn   string
	shaw   string
	bncPOS string
	ipa    string
	freq   int
}

func cleanReadLexShaw(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		// Strip invisible zero-width joiners & variation selectors present in ReadLex initialisms.
		if r == '\u2060' || r == '\u200B' || (r >= 0xFE00 && r <= 0xFE0F) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// extractReadLexStress extracts syllable count and per-Shavian-vowel stress (0, 1, 2)
// from a ReadLex (shaw, ipa) pair.
func extractReadLexStress(shaw, ipa string) (uint8, []uint8) {
	numVowels := shawdoc.CountShavianVowels(shaw)
	if numVowels == 0 {
		return 1, nil
	}
	// In ReadLex, single-word entries without ˈ or ˌ in IPA are strictly monosyllabic
	// (e.g. "book" -> bʊk, "cure" -> kjʊəR, "pure" -> pjʊəR, "walked" -> wɔːkt).
	if !strings.ContainsAny(ipa, "ˈˌ") && !strings.Contains(shaw, " ") {
		st := make([]uint8, numVowels)
		st[0] = 1
		return 1, st
	}

	// Tokenize IPA vowel nuclei left-to-right, tracking pending ˈ / ˌ stress markers.
	// ReadLex IPA vowel patterns corresponding to 1 Shavian vowel letter (or 2 for ʊəR / uːə):
	type ipaTok struct {
		pat         string
		vowelCount  int // how many Shavian vowel letters this IPA vowel sequence produces
		isR         bool
	}
	// Check multi-rune IPA vowel nuclei longest-first.
	ipaRunes := []rune(ipa)
	var stresses []uint8
	var pending uint8
	syllables := 0

	matchPrefix := func(pos int, s string) (int, bool) {
		sr := []rune(s)
		if runesHasPrefix(ipaRunes[pos:], sr) {
			return len(sr), true
		}
		return 0, false
	}

	// Patterns in ReadLex IPA that correspond to a SINGLE Shavian vowel letter:
	singleShawVowelPats := []string{
		"ɑːR", "ɔːR", "ɜːR", "eəR", "ɪəR", "əR",
		"ⱭːR",
		"eɪ", "aɪ", "ɔɪ", "aʊ", "əʊ", "oʊ",
		"iː", "uː", "ɑː", "ɔː", "ɜː", "Ɑː",
		"eə", "ɪə", "iə",
	}
	// Patterns in ReadLex IPA that correspond to TWO Shavian vowel letters in one diphthong/triphthong
	// (e.g. "abjure" əbˈdʒʊəR -> 𐑩𐑚𐑡𐑫𐑼 where ʊ=𐑫 takes stress and əR=𐑼 is unstressed):
	doubleShawVowelPats := []string{
		"ʊəR", "ʊər",
	}

	isSingleVowelRune := func(r rune) bool {
		switch r {
		case 'ɪ', 'i', 'e', 'ɛ', 'æ', 'Æ', 'ə', 'Ə', 'I', 'ʌ', 'ɒ', 'ʊ', 'u', 'ɑ', 'ɔ', 'ɜ', 'ɚ', 'ɝ':
			return true
		}
		return false
	}

	pos := 0
	for pos < len(ipaRunes) {
		r := ipaRunes[pos]
		if r == 'ˈ' {
			pending = 1
			pos++
			continue
		}
		if r == 'ˌ' {
			if pending == 0 {
				pending = 2
			}
			pos++
			continue
		}

		// Special case: intervocalic schwa + stressed-onset r (e.g. ˌæbəˈreɪʃən -> 𐑨𐑚𐑼𐑱𐑖𐑩𐑯):
		// In IPA: 'ə' (already emitted 1 vowel for 𐑼!), then 'ˈ', then 'r', then 'eɪ' (emits 1 vowel for 𐑱!).
		// Because 'ə' alone ALREADY counted 1 vowel nucleus, 'r' is simply a consonant onset and does NOT add another vowel!

		matchedDouble := false
		for _, pat := range doubleShawVowelPats {
			if adv, ok := matchPrefix(pos, pat); ok {
				// Confirm Shaw actually uses 𐑫𐑼 rather than a single vowel:
				stresses = append(stresses, pending, 0)
				pending = 0
				syllables++
				pos += adv
				matchedDouble = true
				break
			}
		}
		if matchedDouble {
			continue
		}

		matchedSingle := false
		for _, pat := range singleShawVowelPats {
			if adv, ok := matchPrefix(pos, pat); ok {
				// Wait: if pat is "eə" or "ɪə" followed by 'r' + vowel (like ˈeərən -> 𐑺𐑩𐑯 vs ˈkjʊəreɪ -> 𐑒𐑘𐑫𐑼𐑱),
				// "eə" is still 1 Shavian vowel 𐑺, and 'r' is consonant before 'ə'!
				// Wait: what if "ɪə" in ReadLex is written as TWO Shavian letters 𐑦𐑩 or 𐑦𐑹 (like fɔːRtɪˈɔːraɪ where tɪ is followed by ˈ)?
				// Here ˈ is between ɪ and ɔː, so "ɪə" does not match across ˈ!
				stresses = append(stresses, pending)
				pending = 0
				syllables++
				pos += adv
				matchedSingle = true
				break
			}
		}
		if matchedSingle {
			continue
		}

		if isSingleVowelRune(r) {
			stresses = append(stresses, pending)
			pending = 0
			syllables++
		}
		pos++
	}

	if syllables < 2 && strings.ContainsAny(ipa, "ˈˌ") {
		syllables = 2
	}
	if syllables == 0 {
		syllables = numVowels
	}
	if syllables > 255 {
		syllables = 255
	}

	// Reconcile length in the rare case where IPA vowel grouping differed from Shaw vowel letter count
	// (e.g. "ɪə" written as two letters 𐑦𐑩 instead of 𐑾, or syllabic l/n).
	if len(stresses) != numVowels {
		fixed := make([]uint8, numVowels)
		for i := 0; i < len(stresses) && i < numVowels; i++ {
			fixed[i] = stresses[i]
		}
		stresses = fixed
	}
	return uint8(syllables), stresses
}

// Disambiguation overrides for the ~15 common same-POS heteronyms marked with ⬌ in readlex_converter.json.
var heteronymDefaults = map[string]map[string]string{
	"wind":    {"NN": "𐑢𐑦𐑯𐑛", "VB": "𐑢𐑲𐑯𐑛", "VBP": "𐑢𐑲𐑯𐑛", "0": "𐑢𐑦𐑯𐑛"},
	"present": {"NN": "𐑐𐑮𐑧𐑟𐑩𐑯𐑑", "JJ": "𐑐𐑮𐑧𐑟𐑩𐑯𐑑", "VB": "𐑐𐑮𐑦𐑟𐑧𐑯𐑑", "VBP": "𐑐𐑮𐑦𐑟𐑧𐑯𐑑", "0": "𐑐𐑮𐑧𐑟𐑩𐑯𐑑"},
	"close":   {"JJ": "𐑒𐑤𐑴𐑕", "RB": "𐑒𐑤𐑴𐑕", "VB": "𐑒𐑤𐑴𐑟", "VBP": "𐑒𐑤𐑴𐑟", "NN": "𐑒𐑤𐑴𐑟", "0": "𐑒𐑤𐑴𐑕"},
	"lead":    {"VB": "𐑤𐑰𐑛", "VBP": "𐑤𐑰𐑛", "NN": "𐑤𐑰𐑛", "0": "𐑤𐑰𐑛"},
	"tear":    {"VB": "𐑑𐑺", "VBP": "𐑑𐑺", "NN": "𐑑𐑽", "0": "𐑑𐑽"},
	"row":     {"0": "𐑮𐑴", "NN": "𐑮𐑴", "VB": "𐑮𐑴", "VBP": "𐑮𐑴"},
	"bow":     {"NN": "𐑚𐑴", "VB": "𐑚𐑬", "VBP": "𐑚𐑬", "0": "𐑚𐑴"},
	"sow":     {"VB": "𐑕𐑴", "VBP": "𐑕𐑴", "NN": "𐑕𐑬", "0": "𐑕𐑴"},
	"live":    {"VB": "𐑤𐑦𐑝", "VBP": "𐑤𐑦𐑝", "JJ": "𐑤𐑲𐑝", "RB": "𐑤𐑲𐑝", "0": "𐑤𐑦𐑝"},
	"read":    {"VB": "𐑮𐑰𐑛", "VBP": "𐑮𐑰𐑛", "NN": "𐑮𐑰𐑛", "VBD": "𐑮𐑧𐑛", "VBN": "𐑮𐑧𐑛", "0": "𐑮𐑰𐑛"},
	"object":  {"NN": "𐑪𐑚𐑡𐑧𐑒𐑑", "VB": "𐑩𐑚𐑡𐑧𐑒𐑑", "VBP": "𐑩𐑚𐑡𐑧𐑒𐑑", "0": "𐑪𐑚𐑡𐑧𐑒𐑑"},
	"record":  {"NN": "𐑮𐑧𐑒𐑹𐑛", "VB": "𐑮𐑦𐑒𐑹𐑛", "VBP": "𐑮𐑦𐑒𐑹𐑛", "0": "𐑮𐑧𐑒𐑹𐑛"},
	"use":     {"NN": "𐑿𐑕", "VB": "𐑿𐑟", "VBP": "𐑿𐑟", "0": "𐑿𐑟"},
	"a":       {"DT": "𐑩", "SYM": "𐑱", "0": "𐑩"},
}

func compileReadLex(tsvPath, convPath string, american map[string][]data.ShawVariant) (map[string][]data.ShawVariant, error) {
	tf, err := os.Open(tsvPath)
	if err != nil {
		return nil, err
	}
	defer tf.Close()

	type shawMeta struct {
		ipa       string
		freq      int
		hasNP0    bool
		hasNonNP0 bool
	}
	byWordShaw := make(map[string]map[string]*shawMeta, 90000)
	wordHasNP0 := make(map[string]bool, 20000)
	wordHasNonNP0 := make(map[string]bool, 90000)

	sc := bufio.NewScanner(tf)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), "\t")
		if len(parts) < 5 {
			continue
		}
		latn := strings.ToLower(strings.TrimSpace(parts[0]))
		shaw := cleanReadLexShaw(strings.TrimSpace(parts[1]))
		bncPOS := strings.TrimSpace(parts[2])
		ipa := strings.TrimSpace(parts[3])
		freq, _ := strconv.Atoi(strings.TrimSpace(parts[4]))

		isNP0 := bncPOS == "NP0"
		if isNP0 {
			wordHasNP0[latn] = true
		} else {
			wordHasNonNP0[latn] = true
		}

		sub := byWordShaw[latn]
		if sub == nil {
			sub = map[string]*shawMeta{}
			byWordShaw[latn] = sub
		}
		m := sub[shaw]
		if m == nil {
			m = &shawMeta{ipa: ipa, freq: freq}
			sub[shaw] = m
		} else {
			if freq > m.freq {
				m.freq = freq
				m.ipa = ipa
			}
		}
		if isNP0 {
			m.hasNP0 = true
		} else {
			m.hasNonNP0 = true
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	rawConv, err := os.ReadFile(convPath)
	if err != nil {
		return nil, err
	}
	type convItem struct {
		Shaw string `json:"Shaw"`
		Tag  string `json:"tag"`
	}
	var convMap map[string][]convItem
	if err := json.Unmarshal(rawConv, &convMap); err != nil {
		return nil, err
	}

	resolveArrow := func(latn, shaw, tag string) string {
		if !strings.Contains(shaw, "⬌") {
			return shaw
		}
		if hm, ok := heteronymDefaults[latn]; ok {
			if pick, ok := hm[tag]; ok {
				return pick
			}
			if pick, ok := hm["0"]; ok {
				return pick
			}
		}
		opts := strings.Split(shaw, "⬌")
		// Check highest BNC frequency in kingsleyreadlexicon.tsv
		best := opts[0]
		bestFreq := -1
		if sub := byWordShaw[latn]; sub != nil {
			for _, o := range opts {
				o = cleanReadLexShaw(o)
				if m := sub[o]; m != nil && m.freq > bestFreq {
					bestFreq = m.freq
					best = o
				}
			}
		}
		return cleanReadLexShaw(best)
	}

	out := make(map[string][]data.ShawVariant, len(convMap)+4096)
	for latn, items := range convMap {
		key := strings.ToLower(latn)
		var flags uint8
		if wordHasNP0[key] && !wordHasNonNP0[key] {
			flags |= data.FlagProperOnly
		}

		// Merge items that resolve to the same Shavian spelling while preserving order.
		var order []string
		posByShaw := map[string][]string{}
		for _, it := range items {
			sh := resolveArrow(key, cleanReadLexShaw(it.Shaw), it.Tag)
			if _, ok := posByShaw[sh]; !ok {
				order = append(order, sh)
			}
			posByShaw[sh] = append(posByShaw[sh], strings.ToLower(it.Tag))
		}

		vars := make([]data.ShawVariant, 0, len(order))
		for _, sh := range order {
			var ipa string
			if sub := byWordShaw[key]; sub != nil {
				if m := sub[sh]; m != nil {
					ipa = m.ipa
				}
			}
			var syls uint8
			var vst []uint8
			if ipa != "" {
				syls, vst = extractReadLexStress(sh, ipa)
			} else if amVars, ok := american[key]; ok && len(amVars) > 0 && shawdoc.CountShavianVowels(amVars[0].Shavian) == shawdoc.CountShavianVowels(sh) {
				syls = amVars[0].Syllables
				vst = amVars[0].VowelStress
			} else {
				nv := shawdoc.CountShavianVowels(sh)
				if nv <= 1 {
					syls = 1
					if nv == 1 {
						vst = []uint8{1}
					}
				} else {
					syls = uint8(nv)
					vst = make([]uint8, nv)
					vst[0] = 1
				}
			}
			vars = append(vars, data.ShawVariant{
				Shavian:     sh,
				POS:         posByShaw[sh],
				Syllables:   syls,
				VowelStress: vst,
				Flags:       flags,
			})
		}
		out[key] = vars
	}

	// Also add any single-word NP0 proper nouns from kingsleyreadlexicon.tsv that weren't in readlex_converter.json.
	for latn, sub := range byWordShaw {
		if _, exists := out[latn]; exists || strings.Contains(latn, " ") {
			continue
		}
		var bestShaw string
		var bestMeta *shawMeta
		for sh, m := range sub {
			if bestMeta == nil || m.freq > bestMeta.freq {
				bestShaw = sh
				bestMeta = m
			}
		}
		if bestMeta != nil {
			var flags uint8
			if wordHasNP0[latn] && !wordHasNonNP0[latn] {
				flags |= data.FlagProperOnly
			}
			syls, vst := extractReadLexStress(bestShaw, bestMeta.ipa)
			out[latn] = []data.ShawVariant{{
				Shavian:     bestShaw,
				POS:         []string{"0"},
				Syllables:   syls,
				VowelStress: vst,
				Flags:       flags,
			}}
		}
	}

	return out, nil
}
