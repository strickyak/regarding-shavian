package pdf

import (
	"fmt"
	"io"
	"strings"

	"github.com/strickyak/regarding-shavian/internal/ttf"
	"github.com/strickyak/regarding-shavian/pkg/shawdoc"
)

// Default system font locations on Linux.
const (
	DefaultShavianFontPath = "/usr/share/fonts/truetype/noto/NotoSansShavian-Regular.ttf"
	DefaultLatinFontPath   = "/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf"
)

// Palette for Stage 2 Part-of-Speech coloring.
var (
	ColorBlack = RGB{0.00, 0.00, 0.00}
	ColorVerb  = RGB{0.82, 0.08, 0.08} // Red for VB, VBD, VBG, VBN, VBP, VBZ
	ColorNoun  = RGB{0.07, 0.29, 0.78} // Blue for NN, NNS, NNP, NNPS
	ColorAdj   = RGB{0.07, 0.52, 0.16} // Green for JJ, JJR, JJS
)

// ColorForPOSGroup returns the fill RGB color for pg when POS coloring is active.
func ColorForPOSGroup(pg shawdoc.POSGroup) RGB {
	switch pg {
	case shawdoc.POSVerb:
		return ColorVerb
	case shawdoc.POSNoun:
		return ColorNoun
	case shawdoc.POSAdj:
		return ColorAdj
	default:
		return ColorBlack
	}
}

// StressStyle selects the vector shape used for vowel stress marks.
type StressStyle string

const (
	StressStyleDot    StressStyle = "dot"
	StressStyleMacron StressStyle = "macron"
)

// StressRail selects how stress marks are vertically positioned relative to vowel glyphs.
type StressRail string

const (
	// StressRailFixed places all primary/secondary stress marks along a uniform tight rail
	// relative to the Shavian short-vowel x-height (546/1000 em) and baseline, allowing
	// tight marks (especially macrons) to overstrike tall 𐑿 cleanly without breaking the line rail.
	StressRailFixed StressRail = "fixed"
	// StressRailAdaptive lifts/drops stress marks outside each glyph's individual yMax/yMin bbox.
	StressRailAdaptive StressRail = "adaptive"
)

// RenderOptions configures typesetting from a shawdoc.Document to PDF.
type RenderOptions struct {
	ShavianFontPath string
	LatinFontPath   string
	PageWidth       float64     // Points (default 612 = US Letter)
	PageHeight      float64     // Points (default 792 = US Letter)
	Margin          float64     // Points (default 54 = 0.75 in)
	FontSize        float64     // Points (default 14)
	LineHeightMult  float64     // Line height multiplier (default 1.55)
	ParaSpacingMult float64     // Extra paragraph gap multiplier (default 0.65)
	ColorPOS        bool        // Stage 2: color verbs=red, nouns=blue, adjectives=green
	ShowStress      bool        // Stage 3: mark primary (above) and secondary (below) vowel stress on multi-syllable words
	StressStyle     StressStyle // "macron" or "dot" (default "macron")
	StressRail      StressRail  // "fixed" or "adaptive" (default "fixed")
	StressGapEm     float64     // Vertical center offset from x-height/bbox in ems (0 = auto per style)
}

// DefaultRenderOptions returns sensible defaults for Letter-sized Shavian PDFs.
func DefaultRenderOptions() RenderOptions {
	return RenderOptions{
		ShavianFontPath: DefaultShavianFontPath,
		LatinFontPath:   DefaultLatinFontPath,
		PageWidth:       612,
		PageHeight:      792,
		Margin:          54,
		FontSize:        14,
		LineHeightMult:  1.55,
		ParaSpacingMult: 0.65,
		StressStyle:     StressStyleMacron,
		StressRail:      StressRailFixed,
	}
}

type shapedGlyph struct {
	r        rune
	ef       *EmbeddedFont
	gid      uint16
	widthPt  float64
	color    RGB
	letter   shawdoc.Letter
	sylls    int
}

type layoutItemKind uint8

const (
	itemCluster layoutItemKind = iota // contiguous non-whitespace glyphs (never broken mid-cluster unless wider than line)
	itemSpace                         // horizontal space
	itemNewline                       // explicit intra-paragraph line break
)

type layoutItem struct {
	kind    layoutItemKind
	glyphs  []shapedGlyph
	widthPt float64
}

// RenderDocument typesets doc into a PDF 1.4 stream written to out.
func RenderDocument(out io.Writer, doc *shawdoc.Document, opts RenderOptions) error {
	if opts.ShavianFontPath == "" {
		opts.ShavianFontPath = DefaultShavianFontPath
	}
	if opts.LatinFontPath == "" {
		opts.LatinFontPath = DefaultLatinFontPath
	}
	if opts.PageWidth <= 0 {
		opts.PageWidth = 612
	}
	if opts.PageHeight <= 0 {
		opts.PageHeight = 792
	}
	if opts.Margin <= 0 {
		opts.Margin = 54
	}
	if opts.FontSize <= 0 {
		opts.FontSize = 14
	}
	if opts.LineHeightMult <= 0 {
		opts.LineHeightMult = 1.55
	}
	if opts.ParaSpacingMult <= 0 {
		opts.ParaSpacingMult = 0.65
	}

	shavTTF, err := ttf.LoadFile(opts.ShavianFontPath)
	if err != nil {
		return fmt.Errorf("load shavian font %q: %w", opts.ShavianFontPath, err)
	}
	latnTTF, err := ttf.LoadFile(opts.LatinFontPath)
	if err != nil {
		return fmt.Errorf("load latin fallback font %q: %w", opts.LatinFontPath, err)
	}

	fShav := NewEmbeddedFont("F1", shavTTF)
	fLatn := NewEmbeddedFont("F2", latnTTF)

	w := &Writer{
		Title: doc.Title,
		Fonts: []*EmbeddedFont{fShav, fLatn},
	}

	maxLineW := opts.PageWidth - 2*opts.Margin
	if maxLineW <= opts.FontSize*2 {
		return fmt.Errorf("page margins leave insufficient text width (%.1f pt)", maxLineW)
	}

	lineH := opts.FontSize * opts.LineHeightMult
	paraGap := opts.FontSize * opts.ParaSpacingMult

	var page *PageCanvas
	var cursorY float64

	startNewPage := func() {
		page = w.NewPage(opts.PageWidth, opts.PageHeight)
		cursorY = opts.PageHeight - opts.Margin - opts.FontSize
	}
	startNewPage()

	black := RGB{0, 0, 0}

	// Optional document title header (rendered in NotoSans / NotoSansShavian at 1.35x size)
	if strings.TrimSpace(doc.Title) != "" {
		titleSize := opts.FontSize * 1.35
		titleItems := shapePlainString(doc.Title, titleSize, black, fShav, fLatn)
		titleLines := wrapItems(titleItems, maxLineW)
		titleOpts := opts
		titleOpts.ShowStress = false
		for _, ln := range titleLines {
			if cursorY < opts.Margin {
				startNewPage()
			}
			drawLine(page, opts.Margin, cursorY, titleSize, ln, titleOpts)
			cursorY -= titleSize * 1.45
		}
		cursorY -= paraGap * 0.8
	}

	for pIdx, para := range doc.Paragraphs {
		if pIdx > 0 {
			cursorY -= paraGap
		}
		items := shapeParagraph(para, opts, fShav, fLatn)
		lines := wrapItems(items, maxLineW)
		for _, ln := range lines {
			if cursorY < opts.Margin {
				startNewPage()
			}
			drawLine(page, opts.Margin, cursorY, opts.FontSize, ln, opts)
			cursorY -= lineH
		}
	}

	_, err = w.WriteTo(out)
	return err
}

func selectFontForRune(r rune, fShav, fLatn *EmbeddedFont) (*EmbeddedFont, uint16, bool) {
	// Prefer Shavian font for the 48 Shavian letters; use Latin companion font for punctuation,
	// digits, naming dot ·, ring point ⸰, spaces, and untranslated Latin fallback.
	if shawdoc.IsShavianRune(r) {
		if gid, ok := fShav.UseRune(r); ok {
			return fShav, gid, true
		}
	}
	if gid, ok := fLatn.UseRune(r); ok {
		return fLatn, gid, true
	}
	if gid, ok := fShav.UseRune(r); ok {
		return fShav, gid, true
	}
	// Fallback replacement character '?'
	if gid, ok := fLatn.UseRune('?'); ok {
		return fLatn, gid, true
	}
	return nil, 0, false
}

func shapePlainString(s string, fontSize float64, color RGB, fShav, fLatn *EmbeddedFont) []layoutItem {
	var items []layoutItem
	var cur []shapedGlyph
	var curW float64
	flush := func() {
		if len(cur) > 0 {
			items = append(items, layoutItem{kind: itemCluster, glyphs: cur, widthPt: curW})
			cur = nil
			curW = 0
		}
	}
	spaceW := measureSpace(fontSize, fLatn)
	for _, r := range s {
		if r == '\n' {
			flush()
			items = append(items, layoutItem{kind: itemNewline})
			continue
		}
		if r == ' ' || r == '\t' {
			flush()
			w := spaceW
			if r == '\t' {
				w *= 4
			}
			items = append(items, layoutItem{kind: itemSpace, widthPt: w})
			continue
		}
		ef, gid, ok := selectFontForRune(r, fShav, fLatn)
		if !ok {
			continue
		}
		gw := float64(ef.TTF.Advance1000(gid)) / 1000.0 * fontSize
		cur = append(cur, shapedGlyph{r: r, ef: ef, gid: gid, widthPt: gw, color: color})
		curW += gw
	}
	flush()
	return items
}

func measureSpace(fontSize float64, fLatn *EmbeddedFont) float64 {
	if gid, ok := fLatn.UseRune(' '); ok {
		return float64(fLatn.TTF.Advance1000(gid)) / 1000.0 * fontSize
	}
	return fontSize * 0.26
}

func shapeParagraph(para shawdoc.Paragraph, opts RenderOptions, fShav, fLatn *EmbeddedFont) []layoutItem {
	var items []layoutItem
	var curCluster []shapedGlyph
	var curW float64

	flushCluster := func() {
		if len(curCluster) > 0 {
			items = append(items, layoutItem{
				kind:    itemCluster,
				glyphs:  curCluster,
				widthPt: curW,
			})
			curCluster = nil
			curW = 0
		}
	}

	spaceUnit := measureSpace(opts.FontSize, fLatn)

	for _, tok := range para.Tokens {
		switch tok.Kind {
		case shawdoc.KindNewline:
			flushCluster()
			items = append(items, layoutItem{kind: itemNewline})
			continue
		case shawdoc.KindSpace:
			flushCluster()
			w := 0.0
			for _, r := range tok.Shavian {
				if r == '\t' {
					w += spaceUnit * 4
				} else {
					w += spaceUnit
				}
			}
			if w == 0 {
				w = spaceUnit
			}
			items = append(items, layoutItem{kind: itemSpace, widthPt: w})
			continue
		}

		tokColor := ColorBlack
		if opts.ColorPOS {
			pg := tok.POSGroup
			if pg == "" && tok.POS != "" {
				pg = shawdoc.GroupForPOS(tok.POS)
			}
			tokColor = ColorForPOSGroup(pg)
		}
		// Build letters slice if absent (e.g. punct, numbers, or hand-edited JSON)
		letters := tok.Letters
		if len(letters) == 0 {
			letters = shawdoc.BuildLetters(tok.Shavian, nil)
		}

		for _, lt := range letters {
			for _, r := range lt.Rune {
				if r == '\u2060' || r == '\u200B' || (r >= 0xFE00 && r <= 0xFE0F) {
					continue
				}
				// Multi-word dictionary entries (e.g. "a la carte") may contain internal spaces
				if r == ' ' {
					flushCluster()
					items = append(items, layoutItem{kind: itemSpace, widthPt: spaceUnit})
					continue
				}
				ef, gid, ok := selectFontForRune(r, fShav, fLatn)
				if !ok {
					continue
				}
				gw := float64(ef.TTF.Advance1000(gid)) / 1000.0 * opts.FontSize
				curCluster = append(curCluster, shapedGlyph{
					r:       r,
					ef:      ef,
					gid:     gid,
					widthPt: gw,
					color:   tokColor,
					letter:  lt,
					sylls:   tok.Syllables,
				})
				curW += gw
			}
		}
	}
	flushCluster()
	return items
}

type positionedGlyph struct {
	x float64
	g shapedGlyph
}

func wrapItems(items []layoutItem, maxW float64) [][]positionedGlyph {
	var lines [][]positionedGlyph
	var curLine []positionedGlyph
	cursorX := 0.0
	pendingSpace := 0.0

	flushLine := func() {
		lines = append(lines, curLine)
		curLine = nil
		cursorX = 0
		pendingSpace = 0
	}

	for _, it := range items {
		switch it.kind {
		case itemNewline:
			flushLine()
		case itemSpace:
			if len(curLine) > 0 {
				pendingSpace += it.widthPt
			}
		case itemCluster:
			if len(curLine) > 0 && cursorX+pendingSpace+it.widthPt > maxW {
				flushLine()
			}
			startX := cursorX
			if len(curLine) > 0 {
				startX += pendingSpace
			}
			pendingSpace = 0
			x := startX
			for _, g := range it.glyphs {
				// Hard-wrap an ultra-long single word if it alone exceeds maxW
				if len(curLine) > 0 && x+g.widthPt > maxW && startX == 0 {
					flushLine()
					x = 0
				}
				curLine = append(curLine, positionedGlyph{x: x, g: g})
				x += g.widthPt
			}
			cursorX = x
		}
	}
	if len(curLine) > 0 || len(lines) == 0 {
		lines = append(lines, curLine)
	}
	return lines
}

func drawLine(page *PageCanvas, marginX, baselineY, fontSize float64, glyphs []positionedGlyph, opts RenderOptions) {
	if len(glyphs) == 0 {
		return
	}
	// 1. Batch contiguous adjacent glyphs sharing the same font, color, and exact x-continuity.
	runStart := 0
	for i := 1; i <= len(glyphs); i++ {
		split := i == len(glyphs)
		if !split {
			prev := glyphs[i-1]
			cur := glyphs[i]
			expectedX := prev.x + prev.g.widthPt
			if cur.g.ef != prev.g.ef ||
				!almostEqual(cur.x, expectedX) ||
				!almostEqual(cur.g.color.R, prev.g.color.R) ||
				!almostEqual(cur.g.color.G, prev.g.color.G) ||
				!almostEqual(cur.g.color.B, prev.g.color.B) {
				split = true
			}
		}
		if split {
			first := glyphs[runStart]
			page.SetFillColor(first.g.color)
			gids := make([]uint16, i-runStart)
			for k := runStart; k < i; k++ {
				gids[k-runStart] = glyphs[k].g.gid
			}
			page.DrawGlyphs(first.g.ef, fontSize, marginX+first.x, baselineY, gids)
			runStart = i
		}
	}

	// 2. Stage 3: Draw primary (above) and secondary (below) vowel stress marks on multi-syllable words.
	if !opts.ShowStress {
		return
	}
	style := opts.StressStyle
	if style == "" {
		style = StressStyleMacron
	}
	rail := opts.StressRail
	if rail == "" {
		rail = StressRailFixed
	}
	gapEm := opts.StressGapEm
	if gapEm <= 0 {
		if style == StressStyleMacron {
			gapEm = 0.088 // tight rail just above x-height / below baseline
		} else {
			gapEm = 0.115
		}
	}

	for _, pg := range glyphs {
		if pg.g.sylls < 2 || !pg.g.letter.Vowel || pg.g.letter.Stress == shawdoc.StressNone {
			continue
		}
		tf := pg.g.ef.TTF
		upm := float64(tf.UnitsPerEm)
		bbox := tf.BBox(pg.g.gid)

		// Compute horizontal visual center of the vowel glyph.
		var cx float64
		if bbox.HasOutline {
			// Shavian compound letter 𐑿 (U+1047F, YEW) is a ligature of tall left stem 𐑘
			// (ascending to 781 UPM) and right x-height vowel arch 𐑵 (536 UPM).
			// In fixed x-height rail mode, centering primary stress at 68% across 𐑿's bbox
			// places the dot or macron squarely over the 𐑵 vowel arch along the tight rail!
			frac := 0.50
			if pg.g.r == '𐑿' && rail == StressRailFixed && pg.g.letter.Stress == shawdoc.StressPrimary {
				frac = 0.68
			}
			xUnits := float64(bbox.XMin) + frac*float64(bbox.XMax-bbox.XMin)
			cx = marginX + pg.x + (xUnits/upm)*fontSize
		} else {
			cx = marginX + pg.x + pg.g.widthPt/2.0
		}

		// Short-vowel nominal top/bottom in design units (~0.546 em / -0.010 em).
		shortTopEm := 0.546
		shortBotEm := -0.010
		topEm := shortTopEm
		botEm := shortBotEm
		if rail == StressRailAdaptive && bbox.HasOutline {
			gTop := float64(bbox.YMax) / upm
			if gTop > topEm {
				topEm = gTop
			}
			gBot := float64(bbox.YMin) / upm
			if gBot < botEm {
				botEm = gBot
			}
		}

		var cy float64
		switch pg.g.letter.Stress {
		case shawdoc.StressPrimary:
			cy = baselineY + (topEm+gapEm)*fontSize
		case shawdoc.StressSecondary:
			cy = baselineY + (botEm-gapEm)*fontSize
		default:
			continue
		}

		page.SetFillColor(pg.g.color)
		if style == StressStyleMacron {
			w := pg.g.widthPt * 0.62
			minW := fontSize * 0.21
			maxW := fontSize * 0.36
			if w < minW {
				w = minW
			} else if w > maxW {
				w = maxW
			}
			h := fontSize * 0.048
			page.DrawFilledPill(cx, cy, w, h)
		} else {
			r := fontSize * 0.052
			page.DrawFilledCircle(cx, cy, r)
		}
	}
}
