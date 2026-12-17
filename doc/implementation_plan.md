# English-to-Shavian Translator & PDF Renderer (`regarding-shavian`)

## Goal Description

Build a pure-Go, MIT-licensed English-to-Shavian translation and typesetting pipeline in [regarding-shavian](file:///home/strick/github.com/strickyak/regarding-shavian/LICENSE), structured as two composable CLI tools connected by an intermediate JSON document format:

1. **Translator (`cmd/en2shaw`)**: Tokenizes English text (preserving whitespace and paragraph structure), performs Penn Treebank Part-of-Speech (POS) tagging and lemmatization (ported from MIT-licensed `winkjs`), transliterates words into the Shavian alphabet with syllable and lexical-stress metadata supporting **both** orthodox Kingsley Read Shavian (`-dialect readlex`, powered by MIT-licensed `Shavian-info/readlex` with `ISLEDict` OOV fallback) and General American phonetic Shavian (`-dialect american`, powered by `ISLEDict` & `nwah/to-shavian` rules), and emits **Intermediate JSON**.
2. **PDF Renderer (`cmd/shaw2pdf`)**: Reads the Intermediate JSON and typesets Shavian text into a standalone PDF with embedded TrueType fonts (`Noto Sans Shavian` + `Noto Sans` fallback) and a UTF-16BE `ToUnicode` CMap (so Shavian text is selectable and extractable via `pdftotext`).

We will execute the build in **three sequential stages**, verifying each stage with unit tests and rendered PDF checks before advancing:

- **Stage 1 — Core Multi-Dialect Translator, Intermediate JSON & Monochrome Shavian PDF**: Full POS-disambiguated English-to-Shavian translation (`-dialect readlex|american`) -> JSON -> paginated monochrome Shavian PDF.
- **Stage 2 — Part-of-Speech Coloring (`-color-pos`)**: Render Verbs (`VB*`) in **Red**, Common/Proper Nouns (`NN*`) in **Blue**, Adjectives (`JJ*`) in **Green**, and all other tokens in **Black**.
- **Stage 3 — Multi-Syllable Vowel Stress Marks (`-show-stress`, `dot` vs. `macron` experimentation)**: For multi-syllable words (`syllables >= 2`), draw stress marks **above** each Shavian vowel carrying primary/major stress (`ˈ`) and **below** each Shavian vowel carrying secondary/minor stress (`ˌ`), supporting both **dots** and **macrons** (`-stress-style dot|macron`) as well as tight uniform x-height rails vs. adaptive bounding-box clearance (`-stress-rail fixed|adaptive`) so we can visually compare and choose the best typographic compromise (including how marks sit on or overstrike tall `𐑿`).

```mermaid
flowchart LR
  In["English UTF-8 Text"] --> Tok["Tokenizer (Whitespace-Preserving)"]
  Tok --> POS["Go POS Tagger & Lemmatizer (ported from winkjs)"]
  POS --> Lex["Dual-Dialect Lexicon: ReadLex (-dialect readlex) & ISLEDict (-dialect american)"]
  Lex --> JSON["Intermediate JSON (.shaw.json)"]
  JSON --> Layout["Paragraph & Line-Wrap Layout"]
  Layout --> PDF["PDF Writer (Type0 CIDFont + POS Colors + Dot/Macron Stress Marks)"]
```

---

## User Review Required

> [!IMPORTANT]
> **Cloning Upstream MIT Reference Repositories**: At the start of Stage 1, we will `git clone`:
> 1. `https://github.com/Shavian-info/readlex` into `/home/strick/github.com/Shavian-info/readlex` (MIT License — orthodox Kingsley Read Shavian lexicon with BNC C5 POS tags, IPA stress, and corpus frequencies).
> 2. `https://github.com/winkjs/wink-lexicon` and `https://github.com/winkjs/wink-lemmatizer` into `/home/strick/github.com/winkjs/` alongside [wink-pos-tagger](file:///home/strick/github.com/winkjs/wink-pos-tagger/package.json) (MIT License — frequency-ordered unigram POS tags, WordNet tables, and lemmatization tables).
>
> All upstream data is compiled by `cmd/build-data` into compact `//go:embed` blobs inside `regarding-shavian` so runtime builds require zero external repositories or Node.js tooling.

> [!NOTE]
> **Default Dialect & Font Loading**:
> - `-dialect` in `cmd/en2shaw` will accept `readlex` (default — orthodox Kingsley Read / Androcles Standard Shavian, falling back to `ISLEDict` for out-of-vocabulary American words/names) and `american` (General American phonetic Shavian from `ISLEDict` + curated overrides).
> - `cmd/shaw2pdf` defaults to loading the system-installed `/usr/share/fonts/truetype/noto/NotoSansShavian-Regular.ttf` and `/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf` (overridable via `-shavian-font` and `-latin-font`), keeping our repo 100% pure MIT without bundling OFL font binaries.

---

## Intermediate JSON Specification (`pkg/shawdoc`)

The intermediate JSON schema records the chosen `dialect` and captures everything needed across all three stages (and future HTML/SVG/EPUB renderers) while remaining clean and easy to inspect with `jq`:

```json
{
  "version": 1,
  "title": "Sample",
  "dialect": "readlex",
  "paragraphs": [
    {
      "tokens": [
        {
          "kind": "word",
          "latin": "I",
          "shavian": "𐑲",
          "pos": "PRP",
          "pos_group": "other",
          "lemma": "i",
          "syllables": 1,
          "letters": [
            { "r": "𐑲", "vowel": true, "stress": 1 }
          ]
        },
        {
          "kind": "space",
          "latin": " ",
          "shavian": " "
        },
        {
          "kind": "word",
          "latin": "recorded",
          "shavian": "𐑮𐑦𐑒𐑹𐑛𐑦𐑛",
          "pos": "VBD",
          "pos_group": "verb",
          "lemma": "record",
          "syllables": 3,
          "letters": [
            { "r": "𐑮" },
            { "r": "𐑦", "vowel": true },
            { "r": "𐑒" },
            { "r": "𐑹", "vowel": true, "stress": 1 },
            { "r": "𐑛" },
            { "r": "𐑦", "vowel": true },
            { "r": "𐑛" }
          ]
        },
        {
          "kind": "punct",
          "latin": ".",
          "shavian": ".",
          "pos": "."
        }
      ]
    }
  ]
}
```

- **`kind`**: `"word"`, `"punct"`, `"number"`, `"symbol"`, `"space"`, or `"newline"` (soft line break within a paragraph; blank lines split paragraphs).
- **`pos` & `pos_group`**: `pos` preserves the exact Penn Treebank tag (`VBD`, `NNP`, `JJ`, `PRP`, etc.); `pos_group` normalizes strictly to:
  - `"verb"` for `VB`, `VBD`, `VBG`, `VBN`, `VBP`, `VBZ`
  - `"noun"` for `NN`, `NNS`, `NNP`, `NNPS`
  - `"adj"` for `JJ`, `JJR`, `JJS`
  - `"other"` for all other tags (`MD`, `PRP`, `PRP$`, `RB*`, `DT`, `IN`, `CC`, punctuation, etc.)
- **`syllables` & `letters`**: Every Shavian word token decomposes its `"shavian"` string (including any leading naming dot `·`) into `letters`, marking the 24 Shavian vowels (`𐑦..𐑭` `U+10466..U+1046D` and `𐑰..𐑿` `U+10470..U+1047F` — explicitly excluding consonants `𐑮` `U+1046E` and `𐑯` `U+1046F`) with `vowel: true` and `stress: 1` (major/primary `ˈ`), `stress: 2` (minor/secondary `ˌ`), or `0`/omitted (unstressed).

---

## Proposed Changes

### Licensing, Module Setup & Attribution

Initialize the Go module and document all MIT upstream attributions clearly.

#### [NEW] [go.mod](file:///home/strick/github.com/strickyak/regarding-shavian/go.mod)
- Module `github.com/strickyak/regarding-shavian` targeting Go `1.26` with zero external runtime C dependencies (pure Go standard library).

#### [NEW] [THIRD_PARTY_NOTICES.md](file:///home/strick/github.com/strickyak/regarding-shavian/THIRD_PARTY_NOTICES.md)
- Full copyright and MIT license notices crediting:
  - **The Read Lexicon (`Shavian-info/readlex`)** — MIT License (`github.com/Shavian-info/readlex`)
  - **Noah Burney (`nwah/to-shavian`)** — MIT License ([LICENSE](file:///home/strick/github.com/nwah/to-shavian/LICENSE))
  - **ISLEdict (Illinois Speech and Language Engineering Group / Mark Hasegawa-Johnson, UIUC)** — MIT License ([ISLEDict.txt](file:///home/strick/github.com/nwah/to-shavian/src/data/ISLEDict.txt))
  - **winkJS (`wink-pos-tagger`, `wink-lexicon`, `wink-lemmatizer` / GRAYPE Systems Private Limited)** — MIT License ([LICENSE](file:///home/strick/github.com/winkjs/wink-pos-tagger/LICENSE)), including fnTBL (Johns Hopkins University / Radu Florian & Grace Ngai) and WordNet (Princeton University) acknowledgements.

#### [NEW] [README.md](file:///home/strick/github.com/strickyak/regarding-shavian/README.md)
- Usage guide, CLI examples (`en2shaw -dialect readlex|american`, `shaw2pdf -color-pos -show-stress -stress-style dot|macron`), Intermediate JSON schema documentation, and credits.

---

### Intermediate Document Schema (`pkg/shawdoc`)

Shared Go types and JSON serialization/validation used by both translator and renderer.

#### [NEW] [doc.go](file:///home/strick/github.com/strickyak/regarding-shavian/pkg/shawdoc/doc.go)
```go
package shawdoc

type Dialect string

const (
	DialectReadLex  Dialect = "readlex"
	DialectAmerican Dialect = "american"
)

type Stress uint8

const (
	StressNone      Stress = 0
	StressPrimary   Stress = 1 // Mark above vowel (in multi-syllable words)
	StressSecondary Stress = 2 // Mark below vowel (in multi-syllable words)
)

type POSGroup string

const (
	POSOther POSGroup = "other"
	POSVerb  POSGroup = "verb" // VB, VBD, VBG, VBN, VBP, VBZ -> Red
	POSNoun  POSGroup = "noun" // NN, NNS, NNP, NNPS -> Blue
	POSAdj   POSGroup = "adj"  // JJ, JJR, JJS -> Green
)

type Letter struct {
	Rune   string `json:"r"`
	Vowel  bool   `json:"vowel,omitempty"`
	Stress Stress `json:"stress,omitempty"`
}

type Token struct {
	Kind      string   `json:"kind"` // word, punct, number, symbol, space, newline
	Latin     string   `json:"latin"`
	Shavian   string   `json:"shavian"`
	POS       string   `json:"pos,omitempty"`
	POSGroup  POSGroup `json:"pos_group,omitempty"`
	Lemma     string   `json:"lemma,omitempty"`
	Proper    bool     `json:"proper,omitempty"`
	Syllables int      `json:"syllables,omitempty"`
	Letters   []Letter `json:"letters,omitempty"`
}

type Paragraph struct {
	Tokens []Token `json:"tokens"`
}

type Document struct {
	Version    int         `json:"version"`
	Title      string      `json:"title,omitempty"`
	Dialect    Dialect     `json:"dialect,omitempty"`
	Paragraphs []Paragraph `json:"paragraphs"`
}
```

---

### Offline Lexicon & Rule Compiler (`cmd/build-data` & `internal/data`)

A reproducible build tool (`go generate ./...`) that compiles upstream MIT data from `Shavian-info/readlex`, `nwah/to-shavian`, and `winkjs` into compact gzip-compressed embedded assets so `en2shaw` starts fast and runs anywhere as a single binary.

#### [NEW] [main.go](file:///home/strick/github.com/strickyak/regarding-shavian/cmd/build-data/main.go)
1. **ReadLex Compiler (`-dialect readlex`)**:
   - Parses `readlex.json` / `readlex.tsv` (`Latn`, `Shaw`, BNC C5 `pos`, `ipa`, and BNC `freq`), sorting variants per headword by `freq` descending so common pronunciations always win ties.
   - Maps BNC C5 POS tags (`NN1`/`NN2`/`NP0`, `VVB`/`VVD`/`VVG`/`VVN`/`VVZ`/`VVI`/`VM0`/`VB*`/`VH*`/`VD*`, `AJ0`/`AJC`/`AJS`, `AV0`, `PNP`, `AT0`/`DT0`, `PRP`, `CJC`, etc.) to equivalent Penn Treebank tags so our POS tagger disambiguates homographs (`read`, `live`, `record`, `object`, `present`, `wind`, `use`, `close`, `lead`, `tear`, etc.) seamlessly.
   - Preserves all 5 orthodox single-letter Shavian word-signs (`the`=`𐑞`, `to`=`𐑑`, `and`=`𐑯`, `of`=`𐑝`, `for`=`𐑓`, each `syllables: 1`).
   - Aligns `ˈ` (`StressPrimary`) and `ˌ` (`StressSecondary`) markers from ReadLex's `ipa` onto the vowel letters in `Shaw` (counting syllable nuclei directly from Shavian vowels, cross-referencing `ISLEDict` whenever an entry's IPA omits explicit stress).
2. **ISLEDict Compiler (`-dialect american` & OOV fallback for `readlex`)** (enhancing [build-lexicon.js](file:///home/strick/github.com/nwah/to-shavian/src/tools/build-lexicon.js) and [mapping.js](file:///home/strick/github.com/nwah/to-shavian/src/data/mapping.js)):
   - Parses all ~282k entries in [ISLEDict.txt](file:///home/strick/github.com/nwah/to-shavian/src/data/ISLEDict.txt), splitting on word (` # `) and syllable (` . `) boundaries while retaining `ˈ` and `ˌ` per phone:
     - Compound vowels (`𐑸`, `𐑹`, `𐑺`, `𐑻`, `𐑼`, `𐑽`, `𐑾`, `𐑿`) inherit any stress attached to their constituent phones (e.g., `j` + `ˈu` -> `𐑿` with `StressPrimary`; `ˈɑ` + `ɹ` -> `𐑸` with `StressPrimary`).
     - Syllabic consonants (`ˈn̩` -> `𐑩𐑯`, `ˌl̩` -> `𐑩𐑤`) attach their stress solely to the leading vowel `𐑩`.
   - **Fixes `to-shavian` variant selection bugs**: prefers entries with explicit stress over unstressed entries (fixing `wind` noun -> `𐑢𐑦𐑯𐑛`), prefers `/w/` over `/hw/`, and applies curated overrides (`to`->`𐑑`, `the`->`𐑞`, `and`->`𐑯`, `of`->`𐑝`, `a` (`DT`)->`𐑩`, `ate`->`𐑱𐑑`).
3. **`winkjs` Lexicon & Context-Rule Compiler**:
   - Extracts the MIT unigram POS dictionary, WordNet exception/morphological tables (`wink-lexicon`), lemmatizer rules (`wink-lemmatizer`), and the 4 fnTBL context-rule sets ([pos-rules-le0.js](file:///home/strick/github.com/winkjs/wink-pos-tagger/src/rules/pos-rules-le0.js), [value-rules-le0.js](file:///home/strick/github.com/winkjs/wink-pos-tagger/src/rules/value-rules-le0.js), [pos-rules-ge0.js](file:///home/strick/github.com/winkjs/wink-pos-tagger/src/rules/pos-rules-ge0.js), [value-rules-ge0.js](file:///home/strick/github.com/winkjs/wink-pos-tagger/src/rules/value-rules-ge0.js)) into compact embedded data/Go tables.

#### [NEW] [embed.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/data/embed.go)
- Uses `//go:embed` + `compress/gzip` to load the compiled ReadLex lexicon, ISLEDict lexicon, and POS tagger tables on demand (`sync.Once`).

---

### Tokenizer, POS Tagger & Lemmatizer (`internal/pos`)

A faithful, idiomatic pure-Go port of `wink-pos-tagger` paired with a whitespace-preserving Go tokenizer.

#### [NEW] [tokenizer.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/pos/tokenizer.go)
- Splits English text into paragraphs (separated by blank lines `\n\s*\n`) and tokens (`word`, `number`, `punct`, `symbol`, `space`, `newline`), handling contractions (`don't`, `I've`, `John's`, `dogs'`), curly/straight apostrophes (`’`/`'`), hyphenated words, numbers, and punctuation while preserving exact spacing and line breaks.

#### [NEW] [tagger.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/pos/tagger.go)
- Tags non-whitespace sentence token slices using:
  1. **Unigram & L2 Morphological Tagger** (ported from [unigram-tagger.js](file:///home/strick/github.com/winkjs/wink-pos-tagger/src/unigram-tagger.js)).
  2. **4-Pass fnTBL Context Rules Engine** (ported from [rules-engine.js](file:///home/strick/github.com/winkjs/wink-pos-tagger/src/rules-engine.js)).
  3. **Lemmatizer & Capitalized-NNP Rule** (ported from [wink-pos-tagger.js](file:///home/strick/github.com/winkjs/wink-pos-tagger/src/wink-pos-tagger.js#L153-L202) + `wink-lemmatizer`).

#### [NEW] [tagger_test.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/pos/tagger_test.go)
- Ports test cases from [wink-pos-tagger-specs.js](file:///home/strick/github.com/winkjs/wink-pos-tagger/test/wink-pos-tagger-specs.js) plus homograph test pairs.

---

### Multi-Dialect Shavian Transliterator (`internal/translit` & `cmd/en2shaw`)

Translates POS-tagged tokens into `shawdoc.Document` for the selected `Dialect` (`readlex` or `american`).

#### [NEW] [translit.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/translit/translit.go)
- **Dialect Lookup Order**:
  - In `readlex` mode: queries ReadLex first (matching mapped POS, breaking ties by BNC `freq`); if a rare word or proper name is absent from ReadLex, falls back to `ISLEDict`, then morphological fallback (`lemma` + `-ing`/`-ed`/`-(e)s` or `CamelCase`).
  - In `american` mode: queries `ISLEDict` (+ curated American overrides) first, then morphological fallback.
- **Possessives (`'s` / `s'`) & Morphological Fallback**: Assimilates voicing (`𐑦𐑟` / `𐑕` / `𐑟` and `𐑦𐑛` / `𐑑` / `𐑛`) to the preceding Shavian phoneme and increments `syllables` whenever `𐑦𐑙`, `𐑦𐑛`, or `𐑦𐑟` adds a vowel nucleus.
- **Proper Noun Naming Dot (`·`, U+00B7)**: Prepends `·` for genuine proper nouns (`NNP`/`NNPS` or proper-only dictionary entries), while ensuring ordinary sentence-initial capitalized words (`The`, `When`, `In`) do not get spurious naming dots.

#### [NEW] [main.go](file:///home/strick/github.com/strickyak/regarding-shavian/cmd/en2shaw/main.go)
- CLI flags:
  - `-dialect` (`readlex` [default] or `american`)
  - `-in` (default `stdin`), `-out` (default `stdout`)
  - `-title`, `-compact` (minified JSON), `-plain` (convenience flag emitting plain UTF-8 Shavian text)

---

### TrueType Metrics & Pure-Go PDF Renderer (`internal/ttf`, `internal/pdf`, `cmd/shaw2pdf`)

A self-contained pure-Go TrueType Format-12 `cmap`/`glyf` reader and PDF 1.4 `Type0`/`CIDFontType2` writer supporting SMP Shavian (`U+10450..U+1047F`), `NotoSans` fallback for punctuation/digits/`·`, selectable UTF-16BE `ToUnicode` text extraction, POS coloring, and flexible stress-mark rendering.

#### [NEW] [ttf.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/ttf/ttf.go)
- Pure-Go parser for TrueType tables (`head`, `hhea`, `maxp`, `OS/2`, `post`, `cmap` Format 4 & Format 12, `hmtx`, `loca`, `glyf`), exposing `LookupGID`, `AdvanceWidth`, and `GlyphBBox(gid) (xMin, yMin, xMax, yMax)` in font design units (`UPM = 1000`).

#### [NEW] [pdf.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/pdf/pdf.go)
- Pure-Go PDF 1.4 writer with `Type0` / `Identity-H` embedded TrueType fonts (`NotoSansShavian` + `NotoSans` fallback), UTF-16BE `/ToUnicode` CMap, greedy word-wrapping paragraph layout, configurable page dimensions/margins/font size/leading, and multi-page pagination.

#### [NEW] [render.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/pdf/render.go)
Implements the three staged rendering capabilities via `RenderOptions`:
1. **Stage 1 (Baseline Monochrome)**: Renders all tokens in black (`0 0 0 rg`).
2. **Stage 2 (`ColorPOS bool` / `-color-pos`)**: Sets fill color per token based on `token.POSGroup`:
   - `POSVerb` (`VB*`): **Red** — RGB `(0.80, 0.08, 0.08)` (`#CC1414`)
   - `POSNoun` (`NN*`): **Blue** — RGB `(0.08, 0.28, 0.76)` (`#1447C2`)
   - `POSAdj` (`JJ*`): **Green** — RGB `(0.08, 0.50, 0.16)` (`#148029`)
   - `POSOther`: **Black** — RGB `(0, 0, 0)`
3. **Stage 3 (`ShowStress bool` / `-show-stress`, Style & Placement Experimentation)**:
   When `token.Syllables >= 2`, draws a vector stress mark horizontally centered over `(xMin + xMax) / 2` of each stressed vowel (`StressPrimary` above, `StressSecondary` below), inheriting the word's active fill color:
   - **Mark Styles (`-stress-style macron|dot`)**:
     - `macron`: Crisp horizontal bar with rounded/butt caps (default width `~58%` of vowel advance width, clamped to `[0.20 em, 0.36 em]`, thickness `~0.048 em`). Because a macron is flat and compact vertically, it fits much tighter alongside tall (`𐑐..𐑙`, `𐑿`) and deep (`𐑚..𐑣`) Shavian glyphs.
     - `dot`: Filled vector circle (4-segment cubic Bézier, radius `~0.052 em`).
   - **Vertical Rail Modes (`-stress-rail fixed|adaptive` + `-stress-gap` in ems)**:
     - `fixed` (tight x-height rail): Places all primary marks along a uniform rail just above x-height (`y = baseline + (546 + gap) * scale`, e.g. `+620 UPM` for macrons) and all secondary marks along a uniform rail just below baseline (`y = baseline - (10 + gap) * scale`, e.g. `-85 UPM`). On tall `𐑿` (`yMax = 781`), a tight macron cleanly overstrikes the upper stem (similar to a `t` crossbar) without breaking the horizontal reading line or requiring wide line spacing.
     - `adaptive` (bounding-box clearance): Uses `max(yMax, 546) + gap` above and `min(yMin, -10) - gap` below so marks never intersect `𐑿`.

> [!TIP]
> **Stage 3 Visual Experimentation Sheet**: During Stage 3, we will render a dedicated sample comparison PDF (`samples/stress-comparison.pdf` + PNG preview via `pdftoppm`) showcasing `macron` vs. `dot` and `fixed` (tight/overstrike) vs. `adaptive` on `𐑿`-words (*music*, *united*, *continue*, *reputation*, *value*, *university*) surrounded by tall and deep Shavian letters, so we can set the cleanest default parameters based on real rendered output.

#### [NEW] [main.go](file:///home/strick/github.com/strickyak/regarding-shavian/cmd/shaw2pdf/main.go)
- CLI flags:
  - `-in` (Intermediate JSON path, default `stdin`)
  - `-out` (output PDF path, required)
  - `-color-pos` (Stage 2: enable verb=red, noun=blue, adj=green)
  - `-show-stress` (Stage 3: enable major/minor vowel stress marks on multi-syllable words)
  - `-stress-style` (`macron` or `dot`)
  - `-stress-rail` (`fixed` or `adaptive`) and `-stress-gap` (fine-tuning offset in ems)
  - `-font-size` (default `14.0`), `-line-height` (default `1.55`), `-page` (`letter` or `a4`), `-shavian-font`, `-latin-font`

---

## Staged Execution Order

1. **Stage 1**:
   - Clone `Shavian-info/readlex` into `/home/strick/github.com/Shavian-info/readlex`, and `winkjs/wink-lexicon` + `winkjs/wink-lemmatizer` into `/home/strick/github.com/winkjs/`.
   - Build `pkg/shawdoc`, `cmd/build-data`, `internal/data`, `internal/pos`, `internal/translit` (with `-dialect readlex|american`), `cmd/en2shaw`, `internal/ttf`, `internal/pdf` (monochrome baseline), and `cmd/shaw2pdf`.
   - Run unit tests + generate Stage 1 PDFs in both `readlex` and `american` dialects, verifying extracted UTF-8 Shavian text via `pdftotext` and visual rendering via `pdftoppm`.
2. **Stage 2**:
   - Wire `-color-pos` RGB state transitions into `internal/pdf/render.go` and `cmd/shaw2pdf` + add PDF content-stream color unit tests and visual verification.
3. **Stage 3**:
   - Implement `-show-stress` with `-stress-style macron|dot` and `-stress-rail fixed|adaptive` in `internal/pdf/render.go` and `cmd/shaw2pdf` + unit tests + render the visual comparison sheet (`dot` vs. `macron`, tight overstrike on `𐑿` vs. adaptive clearance) and tune defaults.

---

## Verification Plan

### Automated Tests

Run the complete test suite across all packages:
```bash
go test -v ./...
```
Key automated checks:
- **`internal/pos`**: Sentence POS-tagging & lemmatization specs ported from `wink-pos-tagger` + homograph disambiguation pairs (`read`, `live`, `record`, `object`, `present`, `wind`).
- **`internal/translit`**:
  - Dialect comparison tests verifying `-dialect readlex` (e.g., `for` -> `𐑓`, orthodox Read Standard vowel distinctions like *father* vs. *bother*) alongside `-dialect american` (`for` -> `𐑓𐑹`, General American `ISLEDict` vowels) and OOV fallback.
  - Proper noun naming dot (`·𐑦𐑙𐑜𐑤𐑦𐑖`, `·𐑖𐑱𐑝𐑾𐑯`/`·𐑖𐑱𐑝𐑰𐑩𐑯`), possessive voicing, and morphological fallback (`-ing`, `-ed`, `-s`, `CamelCase`).
  - Multi-syllable vowel & stress extraction across both dialects (`music`, `united`, `aardvark`, `recorded`, vs. monosyllabic `book` -> `syllables: 1`).
- **`internal/ttf` & `internal/pdf`**:
  - Format 12 `cmap` lookup and glyph bounding boxes on `/usr/share/fonts/truetype/noto/NotoSansShavian-Regular.ttf`.
  - End-to-end tests across Stage 1, Stage 2 (`-color-pos`), and Stage 3 (`-show-stress` with both `macron` and `dot`, `fixed` and `adaptive`), running `pdfinfo`, `pdftotext`, and `pdftoppm -png -r 200`.

### Manual Verification

```bash
# 1. Translate English text in ReadLex (default) or American dialect to Intermediate JSON
go run ./cmd/en2shaw -dialect readlex -in samples/demo.txt -out samples/demo-readlex.shaw.json
go run ./cmd/en2shaw -dialect american -in samples/demo.txt -out samples/demo-american.shaw.json

# 2. Render Stage 1 (monochrome), Stage 2 (POS colors), and Stage 3 (macron vs. dot stress comparison)
go run ./cmd/shaw2pdf -in samples/demo-readlex.shaw.json -out samples/demo-stage1.pdf
go run ./cmd/shaw2pdf -in samples/demo-readlex.shaw.json -color-pos -out samples/demo-stage2-pos.pdf
go run ./cmd/shaw2pdf -in samples/demo-readlex.shaw.json -color-pos -show-stress -stress-style macron -stress-rail fixed -out samples/demo-stage3-macron.pdf
go run ./cmd/shaw2pdf -in samples/demo-readlex.shaw.json -color-pos -show-stress -stress-style dot -stress-rail fixed -out samples/demo-stage3-dot.pdf
```
