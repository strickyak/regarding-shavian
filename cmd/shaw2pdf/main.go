// Command shaw2pdf renders an Intermediate Shavian JSON document (.shaw.json)
// into a standalone PDF typeset in Shavian.
package main

import (
	"flag"
	"io"
	"log"
	"os"
	"strings"

	"github.com/strickyak/regarding-shavian/internal/pdf"
	"github.com/strickyak/regarding-shavian/pkg/shawdoc"
)

func main() {
	opts := pdf.DefaultRenderOptions()
	var (
		inPath      = flag.String("in", "", "input Intermediate JSON file (default: stdin)")
		outPath     = flag.String("out", "", "output PDF file path (required)")
		pageFmt     = flag.String("page", "letter", "page size: letter or a4")
		stressStyle = flag.String("stress-style", string(opts.StressStyle), "stress mark shape: macron or dot")
		stressRail  = flag.String("stress-rail", string(opts.StressRail), "stress vertical rail: fixed (tight x-height rail, may overstrike tall 𐑿) or adaptive (clear glyph bbox)")
	)
	flag.StringVar(&opts.ShavianFontPath, "shavian-font", opts.ShavianFontPath, "path to TrueType Shavian .ttf font")
	flag.StringVar(&opts.LatinFontPath, "latin-font", opts.LatinFontPath, "path to TrueType fallback Latin/punctuation .ttf font")
	flag.Float64Var(&opts.FontSize, "font-size", opts.FontSize, "body font size in points")
	flag.Float64Var(&opts.LineHeightMult, "line-height", opts.LineHeightMult, "line height multiplier")
	flag.Float64Var(&opts.Margin, "margin", opts.Margin, "page margin in points")
	flag.BoolVar(&opts.ColorPOS, "color-pos", false, "color words by English part of speech (verb=red, noun=blue, adj=green)")
	flag.BoolVar(&opts.ShowStress, "show-stress", false, "mark primary (above) and secondary (below) vowel stress on multi-syllable words")
	flag.Float64Var(&opts.StressGapEm, "stress-gap", 0, "stress mark vertical offset in ems (0 = automatic per style)")
	flag.Parse()
	log.SetFlags(0)

	if *outPath == "" {
		log.Fatalf("shaw2pdf: -out <file.pdf> is required")
	}

	switch strings.ToLower(strings.TrimSpace(*stressStyle)) {
	case "dot":
		opts.StressStyle = pdf.StressStyleDot
	case "macron", "bar":
		opts.StressStyle = pdf.StressStyleMacron
	default:
		log.Fatalf("shaw2pdf: unsupported -stress-style %q (expected dot or macron)", *stressStyle)
	}

	switch strings.ToLower(strings.TrimSpace(*stressRail)) {
	case "fixed":
		opts.StressRail = pdf.StressRailFixed
	case "adaptive":
		opts.StressRail = pdf.StressRailAdaptive
	default:
		log.Fatalf("shaw2pdf: unsupported -stress-rail %q (expected fixed or adaptive)", *stressRail)
	}

	switch strings.ToLower(strings.TrimSpace(*pageFmt)) {
	case "letter":
		opts.PageWidth, opts.PageHeight = 612, 792
	case "a4":
		opts.PageWidth, opts.PageHeight = 595.28, 841.89
	default:
		log.Fatalf("shaw2pdf: unsupported -page %q (expected letter or a4)", *pageFmt)
	}

	var in io.Reader = os.Stdin
	if *inPath != "" {
		f, err := os.Open(*inPath)
		if err != nil {
			log.Fatalf("shaw2pdf: open %s: %v", *inPath, err)
		}
		defer f.Close()
		in = f
	}
	doc, err := shawdoc.ReadJSON(in)
	if err != nil {
		log.Fatalf("shaw2pdf: %v", err)
	}

	out, err := os.Create(*outPath)
	if err != nil {
		log.Fatalf("shaw2pdf: create %s: %v", *outPath, err)
	}
	if err := pdf.RenderDocument(out, doc, opts); err != nil {
		out.Close()
		log.Fatalf("shaw2pdf: render PDF: %v", err)
	}
	if err := out.Close(); err != nil {
		log.Fatalf("shaw2pdf: close %s: %v", *outPath, err)
	}
}
