# regarding-shavian

Pure-Go English-to-Shavian translator (`cmd/en2shaw`) and PDF typesetter (`cmd/shaw2pdf`) built around an inspectable Intermediate JSON document format.

Also supports marking some Parts Of Speech with colors (`--color-pos`) and primary and secondary syllable stress with macrons (`--show-stress`).

Licensed under the [MIT License](./LICENSE). See [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md) for upstream MIT credits (**The Read Lexicon** `Shavian-info/readlex`, **Noah Burney** `nwah/to-shavian`, **ISLEdict** UIUC, and **winkJS** `wink-pos-tagger` / `wink-lexicon` / `wink-lemmatizer`).

## Architecture

1. **`cmd/en2shaw` (English UTF-8 -> Intermediate JSON)**:
   - Tokenizes English text while preserving paragraph breaks, line breaks, and spaces.
   - Runs a pure-Go Penn Treebank Part-of-Speech (POS) tagger and WordNet-based lemmatizer (ported from `wink-pos-tagger` & `wink-lemmatizer`) to disambiguate English homographs (*read* `VB` `𐑮𐑰𐑛` vs. *read* `VBN` `𐑮𐑧𐑛`; *record* `VB` `𐑮𐑦𐑒𐑹𐑛` vs. `NN` `𐑮𐑧𐑒𐑹𐑛`; *object* `VB` `𐑩𐑚𐑡𐑧𐑒𐑑` vs. `NN` `𐑪𐑚𐑡𐑧𐑒𐑑`; *live* `VB` `𐑤𐑦𐑝` vs. `JJ` `𐑤𐑲𐑝`; *wind* `NN` `𐑢𐑦𐑯𐑛` vs. `VB` `𐑢𐑲𐑯𐑛`).
   - Supports two Shavian dialects via `-dialect`:
     - **`readlex`** *(default)*: Orthodox Kingsley Read / Androcles Standard Shavian from `Shavian-info/readlex`, automatically falling back to `american` (`ISLEDict`) whenever a word is missing from `readlex`.
     - **`american`**: General American phonetic Shavian compiled from `ISLEDict` (`nwah/to-shavian`).
   - Annotates every word token with its Penn Treebank `pos`, coarse `pos_group` (`verb`, `noun`, `adj`, `other`), `syllables` count, and per-letter Shavian vowel stress (`1` = primary/major, `2` = secondary/minor).

2. **`cmd/shaw2pdf` (Intermediate JSON -> Shavian PDF)**:
   - Pure-Go TrueType parser (`cmap` Format 4 & 32-bit SMP Format 12, `hmtx`, `loca`, `glyf`) and PDF 1.4 `Type0` / `CIDFontType2` / `Identity-H` writer.
   - Pairs `NotoSansShavian-Regular.ttf` (`U+10450..U+1047F`) with `NotoSans-Regular.ttf` (punctuation, digits, proper-noun naming dot `·`, initialism ring point `⸰`, and Latin fallback) and embeds a UTF-16BE `/ToUnicode` CMap so generated PDFs copy/extract genuine UTF-8 Shavian via `pdftotext`.
   - **Part-of-Speech Coloring (`-color-pos`)**: Colors Verbs (`VB*`) **Red**, Common/Proper Nouns (`NN*`) **Blue**, Adjectives (`JJ*`) **Green**, and all other tokens **Black**.
   - **Multi-Syllable Vowel Stress Marks (`-show-stress`)**: Draws vector stress marks above primary-stressed vowels and below secondary-stressed vowels on multi-syllable words (`syllables >= 2`). Defaults to `-stress-style macron -stress-rail fixed` (also supports `-stress-style dot`, `-stress-rail adaptive`, and `-stress-gap`).

## Quick Start

> Note: If a parent directory contains a `go.work` file, prefix commands with `GOWORK=off`.

```bash
# Run all unit and integration tests
GOWORK=off go test -v ./...

# 1. Translate English text into Intermediate JSON (defaults to -dialect readlex with american fallback)
GOWORK=off go run ./cmd/en2shaw \
  -title "·𐑮𐑦𐑜𐑸𐑛𐑦𐑙 ·𐑖𐑱𐑝𐑾𐑯 (Regarding Shavian)" \
  -in samples/demo.txt \
  -out samples/demo.shaw.json

# Or emit plain UTF-8 Shavian text directly
GOWORK=off go run ./cmd/en2shaw -plain -in samples/demo.txt

# 2. Monochrome Shavian PDF
GOWORK=off go run ./cmd/shaw2pdf \
  -in samples/demo.shaw.json \
  -out /tmp/demo-monochrome.pdf

# 3. POS-colored + Multi-syllable vowel stress marks (defaults to macron + fixed rail)
GOWORK=off go run ./cmd/shaw2pdf \
  -in samples/demo.shaw.json \
  -color-pos \
  -show-stress \
  -out samples/demo.pdf
```

## Rebuilding Embedded Lexicon Data

`internal/data/compiled.bin.gz` is pre-compiled and embedded via `//go:embed`, so building and running requires zero external files or Node.js tooling. To re-compile from upstream MIT repositories:

```bash
GOWORK=off go run ./cmd/build-data \
  -to-shavian /path/to/to-shavian \
  -wink-pos /path/to/wink-pos-tagger \
  -wink-lexicon /path/to/wink-lexicon \
  -readlex /path/to/readlex
```
