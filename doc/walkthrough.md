# Walkthrough: `regarding-shavian` English-to-Shavian Translator & PDF Renderer

## What Was Built

All components were built in 100% pure Go (no CGo, no external Go module dependencies, and no Node.js/npm execution) under MIT licensing:

1. **Intermediate JSON Document Schema** — [doc.go](file:///home/strick/github.com/strickyak/regarding-shavian/pkg/shawdoc/doc.go)
   - Defines `Document`, `Paragraph`, `Token`, and per-character `Letter` records capturing surface `latin`, `shavian`, Penn Treebank `pos`, coarse `pos_group` (`verb`, `noun`, `adj`, `other`), `lemma`, `syllables`, and per-vowel `stress` (`1` = primary/major, `2` = secondary/minor).
   - Explicitly classifies all 48 Shavian code points (`U+10450..U+1047F`) into 24 consonants (including `𐑮` `U+1046E` and `𐑯` `U+1046F`) and 24 vowels/compound vowels (`𐑦..𐑭`, `𐑰..𐑿`).

2. **Pure-Go Upstream Data Compiler & Embedded Bundle** — [main.go](file:///home/strick/github.com/strickyak/regarding-shavian/cmd/build-data/main.go), [types.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/data/types.go), [codec.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/data/codec.go), [embed.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/data/embed.go)
   - Compiles MIT lexical and POS sources into a single 5.91 MiB `//go:embed` binary bundle (`13,462` `wink-lexicon` POS entries, `77,262` WordNet sense bitmasks, `5,647` lemmatizer exceptions, `272` fnTBL context transformation rules, `254,427` `ISLEDict` American headwords, and `78,135` `ReadLex` orthodox Shavian headwords).
   - Full MIT, fnTBL, and WordNet attributions are documented in [THIRD_PARTY_NOTICES.md](file:///home/strick/github.com/strickyak/regarding-shavian/THIRD_PARTY_NOTICES.md).

3. **Whitespace-Preserving Tokenizer, POS Tagger & Multi-Dialect Transliterator** — [tokenizer.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/pos/tokenizer.go), [tagger.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/pos/tagger.go), [translit.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/translit/translit.go), [main.go](file:///home/strick/github.com/strickyak/regarding-shavian/cmd/en2shaw/main.go)
   - Preserves paragraphs, newlines, and spaces while splitting contractions internally for accurate 4-pass fnTBL POS tagging.
   - Supports `-dialect readlex` (orthodox Kingsley Read Shavian, e.g. `for` -> `𐑓`, with `ISLEDict` OOV fallback) and `-dialect american` (General American phonetic Shavian from `ISLEDict` with fixes for `a` -> `𐑩`, `ate` -> `𐑱𐑑`, and stressed `wind` noun -> `𐑢𐑦𐑯𐑛`).
   - Prevents spurious proper-noun naming dots (`·`) on sentence-initial common nouns, adjectives, and hyphenated prefixes while preserving `·` on genuine proper names (including multi-word names like `·𐑒𐑦𐑙𐑟𐑤𐑦 ·𐑮𐑰𐑛`).

4. **TrueType SMP Parser & Three-Stage PDF Renderer** — [ttf.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/ttf/ttf.go), [pdf.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/pdf/pdf.go), [render.go](file:///home/strick/github.com/strickyak/regarding-shavian/internal/pdf/render.go), [main.go](file:///home/strick/github.com/strickyak/regarding-shavian/cmd/shaw2pdf/main.go)
   - **Stage 1 (Monochrome Baseline)**: Parses 32-bit Format-12 `cmap` and `glyf` tables from `/usr/share/fonts/truetype/noto/NotoSansShavian-Regular.ttf` paired with `NotoSans-Regular.ttf` fallback, embedding `Type0` / `Identity-H` CIDFonts with UTF-16BE surrogate-pair `/ToUnicode` CMaps.
   - **Stage 2 (`-color-pos`)**: Colors Verbs (`VB*`) **Red**, Common/Proper Nouns (`NN*`) **Blue**, Adjectives (`JJ*`) **Green**, and all other tokens **Black**.
   - **Stage 3 (`-show-stress`)**: Draws vector stress marks above primary-stressed vowels and below secondary-stressed vowels on multi-syllable words (`syllables >= 2`), supporting `-stress-style dot|macron`, `-stress-rail fixed|adaptive`, and `-stress-gap`.

---

## Tall `𐑿` (*yew*) & Macron vs. Dot Experimentation Findings

> [!TIP]
> **Optical Arch Centering on `𐑿` (`U+1047F`)**: Inspecting `NotoSansShavian-Regular.ttf`'s glyph outline for `𐑿` (*yew*, ligature of `𐑘` + `𐑵`, `bbox = [0, -10, 580, 781]`) showed that the tall ascender (`781 UPM`) sits exclusively on the narrow left `𐑘` stem, while the right ~62% of the glyph (`𐑵`) is an open x-height vowel arch (`536 UPM`). By horizontally centering fixed-rail primary stress marks at `68%` of `𐑿`'s bounding box width, **both** `-stress-style macron` and `-stress-style dot` sit cleanly along the tight uniform x-height rail directly over `𐑿`'s vowel arch without colliding with its left stem or requiring wider line spacing (`-stress-rail adaptive` is also available to lift marks above `781 UPM`).

Generated sample files:
- Input English prose: [demo.txt](file:///home/strick/github.com/strickyak/regarding-shavian/samples/demo.txt)
- Canonical Intermediate JSON (default `-dialect readlex` with `american` OOV fallback): [demo.shaw.json](file:///home/strick/github.com/strickyak/regarding-shavian/samples/demo.shaw.json)
- Canonical Rendered PDF (POS colors + default `macron` + `fixed` rail stress marks): [demo.pdf](file:///home/strick/github.com/strickyak/regarding-shavian/samples/demo.pdf)
- Earlier comparison PDFs preserved in `/tmp/regarding-shavian-samples/` (`demo-stage1.pdf`, `demo-stage2-pos.pdf`, `demo-stage3-*.pdf`).

---

## Validation Results

- `GOWORK=off go vet ./...` — clean (0 warnings/errors).
- `GOWORK=off go test -v -count=1 ./...` — all unit and integration tests pass across `pkg/shawdoc`, `internal/data`, `internal/pos`, `internal/translit`, `internal/ttf`, and `internal/pdf`.
- `pdftotext` & `pdfinfo` verification — verified valid PDF 1.4 structure and lossless UTF-8 Shavian extraction (`·𐑤𐑳𐑯𐑛𐑩𐑯`, `𐑮𐑰𐑛` vs. `𐑮𐑧𐑛`, `𐑮𐑦𐑒𐑹𐑛` vs. `𐑮𐑧𐑒𐑹𐑛`, `𐑢𐑦𐑯𐑛` vs. `𐑢𐑲𐑯𐑛`, `𐑪𐑚𐑡𐑧𐑒𐑑𐑕` vs. `𐑩𐑚𐑡𐑧𐑒𐑑`) across all three stages.
- `pdftoppm` visual inspection — verified rendered PNG pages at 180–220 DPI across Stage 1, Stage 2, and all four Stage 3 stress-mark combinations.
