// Command en2shaw translates English UTF-8 text into the intermediate Shavian
// JSON format (or plain Shavian text with -plain).
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/strickyak/regarding-shavian/internal/translit"
	"github.com/strickyak/regarding-shavian/pkg/shawdoc"
)

func main() {
	var (
		inPath     = flag.String("in", "", "input English UTF-8 file (default: stdin)")
		outPath    = flag.String("out", "", "output Intermediate JSON file (default: stdout)")
		dialectStr = flag.String("dialect", "readlex", "Shavian dialect: readlex (orthodox Kingsley Read) or american (ISLEDict)")
		title      = flag.String("title", "", "optional document title stored in intermediate JSON")
		compact    = flag.Bool("compact", false, "emit compact single-line JSON instead of indented JSON")
		plain      = flag.Bool("plain", false, "emit plain UTF-8 Shavian text instead of intermediate JSON")
	)
	flag.Parse()
	log.SetFlags(0)

	dialect, err := shawdoc.ParseDialect(*dialectStr)
	if err != nil {
		log.Fatalf("en2shaw: %v", err)
	}

	var in io.Reader = os.Stdin
	if *inPath != "" {
		f, err := os.Open(*inPath)
		if err != nil {
			log.Fatalf("en2shaw: open %s: %v", *inPath, err)
		}
		defer f.Close()
		in = f
	}
	raw, err := io.ReadAll(in)
	if err != nil {
		log.Fatalf("en2shaw: read input: %v", err)
	}

	tr, err := translit.New()
	if err != nil {
		log.Fatalf("en2shaw: init translator: %v", err)
	}
	doc := tr.Translate(string(raw), translit.Options{
		Dialect: dialect,
		Title:   *title,
	})

	var out io.Writer = os.Stdout
	if *outPath != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			log.Fatalf("en2shaw: create %s: %v", *outPath, err)
		}
		defer func() {
			if cerr := f.Close(); cerr != nil {
				log.Fatalf("en2shaw: close %s: %v", *outPath, cerr)
			}
		}()
		out = f
	}

	if *plain {
		if _, err := fmt.Fprintln(out, doc.PlainText()); err != nil {
			log.Fatalf("en2shaw: write plain text: %v", err)
		}
		return
	}
	if err := doc.WriteJSON(out, *compact); err != nil {
		log.Fatalf("en2shaw: write JSON: %v", err)
	}
}
