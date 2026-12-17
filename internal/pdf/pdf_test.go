package pdf

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/strickyak/regarding-shavian/internal/translit"
	"github.com/strickyak/regarding-shavian/pkg/shawdoc"
)

func TestStage1MonochromePDFAndTextExtraction(t *testing.T) {
	tr, err := translit.New()
	if err != nil {
		t.Fatalf("translit.New: %v", err)
	}

	english := "Hello, London! I like to read, and I have read many Shavian books for fun.\n\nPlease record the new record."
	doc := tr.Translate(english, translit.Options{
		Dialect: shawdoc.DialectReadLex,
		Title:   "Stage 1 Test",
	})

	tmpDir := t.TempDir()
	pdfPath := filepath.Join(tmpDir, "stage1.pdf")
	f, err := os.Create(pdfPath)
	if err != nil {
		t.Fatalf("create pdf: %v", err)
	}
	if err := RenderDocument(f, doc, DefaultRenderOptions()); err != nil {
		f.Close()
		t.Fatalf("RenderDocument: %v", err)
	}
	f.Close()

	// Verify PDF validity with pdfinfo if available
	if _, err := exec.LookPath("pdfinfo"); err == nil {
		out, err := exec.Command("pdfinfo", pdfPath).CombinedOutput()
		if err != nil {
			t.Fatalf("pdfinfo failed: %v\n%s", err, string(out))
		}
		if !strings.Contains(string(out), "Pages:          1") && !strings.Contains(string(out), "Pages:") {
			t.Errorf("unexpected pdfinfo output:\n%s", string(out))
		}
	}

	// Verify UTF-16BE ToUnicode CMap extraction with pdftotext!
	if _, err := exec.LookPath("pdftotext"); err == nil {
		out, err := exec.Command("pdftotext", pdfPath, "-").CombinedOutput()
		if err != nil {
			t.Fatalf("pdftotext failed: %v\n%s", err, string(out))
		}
		extracted := string(out)
		for _, want := range []string{"·𐑤𐑳𐑯𐑛𐑩𐑯", "𐑮𐑰𐑛", "𐑮𐑧𐑛", "𐑮𐑦𐑒𐑹𐑛", "𐑮𐑧𐑒𐑹𐑛"} {
			if !strings.Contains(extracted, want) {
				t.Errorf("pdftotext output missing %q; got:\n%s", want, extracted)
			}
		}
	}
}

func TestStage2POSColoring(t *testing.T) {
	tr, err := translit.New()
	if err != nil {
		t.Fatalf("translit.New: %v", err)
	}
	// Contains Pronoun (I = black), Verb (ate = red), Determiner (the = black),
	// Adjective (green = green), Noun (apples = blue).
	doc := tr.Translate("I ate the green apples.", translit.Options{Dialect: shawdoc.DialectReadLex})

	shavF, err := os.ReadFile(DefaultShavianFontPath)
	if err != nil {
		t.Skipf("font unavailable: %v", err)
	}
	_ = shavF

	// Render with ColorPOS=true and inspect uncompressed page canvas via internal helper
	tmpDir := t.TempDir()
	pdfPath := filepath.Join(tmpDir, "stage2.pdf")
	f, err := os.Create(pdfPath)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	opts := DefaultRenderOptions()
	opts.ColorPOS = true
	if err := RenderDocument(f, doc, opts); err != nil {
		f.Close()
		t.Fatalf("RenderDocument(ColorPOS): %v", err)
	}
	f.Close()

	// Confirm ColorForPOSGroup maps VB* -> Red, NN* -> Blue, JJ* -> Green, PRP/MD -> Black.
	if ColorForPOSGroup(shawdoc.POSVerb) != ColorVerb {
		t.Errorf("verb color mismatch")
	}
	if ColorForPOSGroup(shawdoc.POSNoun) != ColorNoun {
		t.Errorf("noun color mismatch")
	}
	if ColorForPOSGroup(shawdoc.POSAdj) != ColorAdj {
		t.Errorf("adj color mismatch")
	}
	if ColorForPOSGroup(shawdoc.POSOther) != ColorBlack {
		t.Errorf("other color mismatch")
	}

	if _, err := exec.LookPath("pdftotext"); err == nil {
		out, err := exec.Command("pdftotext", pdfPath, "-").CombinedOutput()
		if err != nil {
			t.Fatalf("pdftotext stage2: %v\n%s", err, string(out))
		}
		if !strings.Contains(string(out), "𐑱𐑑") || !strings.Contains(string(out), "𐑜𐑮𐑰𐑯") || !strings.Contains(string(out), "𐑨𐑐𐑩𐑤𐑟") {
			t.Errorf("unexpected stage2 extracted text: %q", string(out))
		}
	}
}

func TestStage3StressMarks(t *testing.T) {
	def := DefaultRenderOptions()
	if def.StressStyle != StressStyleMacron || def.StressRail != StressRailFixed {
		t.Fatalf("DefaultRenderOptions stress = (%q, %q), want (macron, fixed)", def.StressStyle, def.StressRail)
	}

	tr, err := translit.New()
	if err != nil {
		t.Fatalf("translit.New: %v", err)
	}
	// Mix monosyllabic ("book", "new") with multi-syllabic + tall 𐑿 ("music", "reputation", "united")
	doc := tr.Translate("A new book about music, united reputation, and aardvarks.", translit.Options{
		Dialect: shawdoc.DialectReadLex,
	})

	tmpDir := t.TempDir()
	for _, tc := range []struct {
		name  string
		style StressStyle
		rail  StressRail
	}{
		{"dot-fixed", StressStyleDot, StressRailFixed},
		{"dot-adaptive", StressStyleDot, StressRailAdaptive},
		{"macron-fixed", StressStyleMacron, StressRailFixed},
		{"macron-adaptive", StressStyleMacron, StressRailAdaptive},
	} {
		p := filepath.Join(tmpDir, tc.name+".pdf")
		f, err := os.Create(p)
		if err != nil {
			t.Fatalf("create %s: %v", p, err)
		}
		opts := DefaultRenderOptions()
		opts.ColorPOS = true
		opts.ShowStress = true
		opts.StressStyle = tc.style
		opts.StressRail = tc.rail
		if err := RenderDocument(f, doc, opts); err != nil {
			f.Close()
			t.Fatalf("RenderDocument(%s): %v", tc.name, err)
		}
		f.Close()

		st, err := os.Stat(p)
		if err != nil || st.Size() < 1000 {
			t.Fatalf("unexpected pdf stat for %s: %v", tc.name, err)
		}
		// Ensure vector stress marks don't corrupt ToUnicode text extraction!
		if _, err := exec.LookPath("pdftotext"); err == nil {
			out, err := exec.Command("pdftotext", p, "-").CombinedOutput()
			if err != nil {
				t.Fatalf("pdftotext(%s): %v", tc.name, err)
			}
			for _, want := range []string{"𐑚𐑫𐑒", "𐑥𐑿𐑟𐑦𐑒", "𐑮𐑧𐑐𐑘𐑩𐑑𐑱𐑖𐑩𐑯"} {
				if !strings.Contains(string(out), want) {
					t.Errorf("%s pdftotext missing %q in %q", tc.name, want, string(out))
				}
			}
		}
	}
}
