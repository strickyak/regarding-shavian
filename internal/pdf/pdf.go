// Package pdf implements a pure-Go PDF 1.4 writer with TrueType Type0/Identity-H
// CIDFont embedding and UTF-16BE ToUnicode CMap generation (supporting SMP scripts
// like Shavian U+10450..U+1047F), plus paragraph layout for shawdoc.Document.
package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/strickyak/regarding-shavian/internal/ttf"
)

// RGB represents an sRGB color with components in [0.0, 1.0].
type RGB struct {
	R, G, B float64
}

// EmbeddedFont wraps a parsed ttf.Font together with usage tracking for PDF subsetting/CMap.
type EmbeddedFont struct {
	ResourceName string // e.g. "F1", "F2"
	TTF          *ttf.Font
	usedGIDs     map[uint16]rune
}

// NewEmbeddedFont wraps f under a PDF resource name (such as "F1").
func NewEmbeddedFont(resName string, f *ttf.Font) *EmbeddedFont {
	return &EmbeddedFont{
		ResourceName: resName,
		TTF:          f,
		usedGIDs:     make(map[uint16]rune),
	}
}

// UseRune looks up r in f and records its GID for /W and /ToUnicode emission.
func (ef *EmbeddedFont) UseRune(r rune) (uint16, bool) {
	gid, ok := ef.TTF.LookupGID(r)
	if !ok {
		return 0, false
	}
	if _, exists := ef.usedGIDs[gid]; !exists {
		ef.usedGIDs[gid] = r
	}
	return gid, true
}

// PageCanvas accumulates PDF graphics and text operators for a single page.
type PageCanvas struct {
	Width   float64
	Height  float64
	buf     bytes.Buffer
	curRGB  RGB
	hasRGB  bool
}

// SetFillColor emits an `rg` fill-color change only when c differs from the active color.
func (p *PageCanvas) SetFillColor(c RGB) {
	if p.hasRGB && almostEqual(p.curRGB.R, c.R) && almostEqual(p.curRGB.G, c.G) && almostEqual(p.curRGB.B, c.B) {
		return
	}
	p.curRGB = c
	p.hasRGB = true
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f rg\n", c.R, c.G, c.B)
}

// SetStrokeColor emits an `RG` stroke-color operator.
func (p *PageCanvas) SetStrokeColor(c RGB) {
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f RG\n", c.R, c.G, c.B)
}

// DrawGlyphs emits a positioned glyph run at (x, y) using ef at fontSize points.
func (p *PageCanvas) DrawGlyphs(ef *EmbeddedFont, fontSize, x, y float64, gids []uint16) {
	if len(gids) == 0 {
		return
	}
	fmt.Fprintf(&p.buf, "BT /%s %.2f Tf 1 0 0 1 %.3f %.3f Tm <", ef.ResourceName, fontSize, x, y)
	for _, gid := range gids {
		fmt.Fprintf(&p.buf, "%04X", gid)
	}
	p.buf.WriteString("> Tj ET\n")
}

// DrawFilledCircle draws a filled vector circle centered at (cx, cy) with radius r
// using the current fill color (4-segment cubic Bezier approximation).
func (p *PageCanvas) DrawFilledCircle(cx, cy, r float64) {
	const kappa = 0.5522847498307936
	k := r * kappa
	fmt.Fprintf(&p.buf, "%.3f %.3f m\n", cx+r, cy)
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", cx+r, cy+k, cx+k, cy+r, cx, cy+r)
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", cx-k, cy+r, cx-r, cy+k, cx-r, cy)
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", cx-r, cy-k, cx-k, cy-r, cx, cy-r)
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", cx+k, cy-r, cx+r, cy-k, cx+r, cy)
	p.buf.WriteString("f\n")
}

// DrawFilledPill draws a filled horizontal capsule/macron centered at (cx, cy)
// with total width w and vertical thickness h using the current fill color.
func (p *PageCanvas) DrawFilledPill(cx, cy, w, h float64) {
	if w <= h {
		p.DrawFilledCircle(cx, cy, h/2)
		return
	}
	r := h / 2.0
	halfBody := (w - h) / 2.0
	leftX := cx - halfBody
	rightX := cx + halfBody
	const kappa = 0.5522847498307936
	k := r * kappa

	fmt.Fprintf(&p.buf, "%.3f %.3f m\n", leftX, cy+r)
	fmt.Fprintf(&p.buf, "%.3f %.3f l\n", rightX, cy+r)
	// Right semicircular cap
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", rightX+k, cy+r, rightX+r, cy+k, rightX+r, cy)
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", rightX+r, cy-k, rightX+k, cy-r, rightX, cy-r)
	// Bottom edge
	fmt.Fprintf(&p.buf, "%.3f %.3f l\n", leftX, cy-r)
	// Left semicircular cap
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", leftX-k, cy-r, leftX-r, cy-k, leftX-r, cy)
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", leftX-r, cy+k, leftX-k, cy+r, leftX, cy+r)
	p.buf.WriteString("f\n")
}

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 0.0005
}

// Writer builds a multi-page PDF 1.4 document.
type Writer struct {
	Title string
	Fonts []*EmbeddedFont
	Pages []*PageCanvas
}

// NewPage appends and returns a new PageCanvas with dimensions (width, height) in points.
func (w *Writer) NewPage(width, height float64) *PageCanvas {
	p := &PageCanvas{Width: width, Height: height}
	w.Pages = append(w.Pages, p)
	return p
}

type pdfObject struct {
	id   int
	body []byte
}

// WriteTo serializes the complete PDF 1.4 file (including embedded TrueType streams,
// /W arrays, /ToUnicode UTF-16BE CMaps, page tree, and xref table) to out.
func (w *Writer) WriteTo(out io.Writer) (int64, error) {
	var objs []pdfObject
	nextID := 1
	allocID := func() int {
		id := nextID
		nextID++
		return id
	}
	setObj := func(id int, body []byte) {
		objs = append(objs, pdfObject{id: id, body: body})
	}

	catalogID := allocID()
	pagesID := allocID()

	// Emit Type0 font hierarchies for each used EmbeddedFont.
	fontObjIDs := make(map[string]int, len(w.Fonts))
	for _, ef := range w.Fonts {
		if len(ef.usedGIDs) == 0 {
			continue
		}
		fontFileID := allocID()
		fontDescID := allocID()
		cidFontID := allocID()
		toUniID := allocID()
		type0ID := allocID()
		fontObjIDs[ef.ResourceName] = type0ID

		// 1. Compressed /FontFile2 stream
		compTTF, err := flateBytes(ef.TTF.Raw)
		if err != nil {
			return 0, err
		}
		setObj(fontFileID, buildStreamObject(
			fmt.Sprintf("<< /Length %d /Length1 %d /Filter /FlateDecode >>", len(compTTF), len(ef.TTF.Raw)),
			compTTF,
		))

		// 2. /FontDescriptor
		tf := ef.TTF
		baseName := tf.PostScriptName
		descDict := fmt.Sprintf(
			"<< /Type /FontDescriptor /FontName /%s /Flags 4 /FontBBox [%d %d %d %d] /ItalicAngle %.1f /Ascent %d /Descent %d /CapHeight %d /StemV 80 /FontFile2 %d 0 R >>",
			baseName,
			tf.Scale1000(tf.FontBBox[0]), tf.Scale1000(tf.FontBBox[1]),
			tf.Scale1000(tf.FontBBox[2]), tf.Scale1000(tf.FontBBox[3]),
			tf.ItalicAngle,
			tf.Scale1000(tf.Ascent),
			tf.Scale1000(tf.Descent),
			tf.Scale1000(tf.CapHeight),
			fontFileID,
		)
		setObj(fontDescID, []byte(descDict))

		// 3. /CIDFontType2 with /W table for used GIDs
		gids := make([]int, 0, len(ef.usedGIDs))
		for gid := range ef.usedGIDs {
			gids = append(gids, int(gid))
		}
		sort.Ints(gids)
		var wArr strings.Builder
		wArr.WriteByte('[')
		for _, g := range gids {
			fmt.Fprintf(&wArr, " %d [%d]", g, tf.Advance1000(uint16(g)))
		}
		wArr.WriteString(" ]")

		cidDict := fmt.Sprintf(
			"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW 1000 /W %s /CIDToGIDMap /Identity >>",
			baseName, fontDescID, wArr.String(),
		)
		setObj(cidFontID, []byte(cidDict))

		// 4. /ToUnicode CMap (UTF-16BE including surrogate pairs for SMP U+10450..U+1047F!)
		cmapText := buildToUnicodeCMap(gids, ef.usedGIDs)
		compCMap, err := flateBytes([]byte(cmapText))
		if err != nil {
			return 0, err
		}
		setObj(toUniID, buildStreamObject(
			fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>", len(compCMap)),
			compCMap,
		))

		// 5. /Type0 wrapper font
		type0Dict := fmt.Sprintf(
			"<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>",
			baseName, cidFontID, toUniID,
		)
		setObj(type0ID, []byte(type0Dict))
	}

	// Build shared /Font resource dictionary string
	var fontRes strings.Builder
	fontRes.WriteString("<<")
	for _, ef := range w.Fonts {
		if id, ok := fontObjIDs[ef.ResourceName]; ok {
			fmt.Fprintf(&fontRes, " /%s %d 0 R", ef.ResourceName, id)
		}
	}
	fontRes.WriteString(" >>")

	// Emit pages
	if len(w.Pages) == 0 {
		w.NewPage(612, 792)
	}
	pageIDs := make([]int, 0, len(w.Pages))
	for _, pg := range w.Pages {
		contentID := allocID()
		pageID := allocID()
		pageIDs = append(pageIDs, pageID)

		compStream, err := flateBytes(pg.buf.Bytes())
		if err != nil {
			return 0, err
		}
		setObj(contentID, buildStreamObject(
			fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>", len(compStream)),
			compStream,
		))

		pageDict := fmt.Sprintf(
			"<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font %s >> /Contents %d 0 R >>",
			pagesID, pg.Width, pg.Height, fontRes.String(), contentID,
		)
		setObj(pageID, []byte(pageDict))
	}

	var kids strings.Builder
	kids.WriteByte('[')
	for _, pid := range pageIDs {
		fmt.Fprintf(&kids, " %d 0 R", pid)
	}
	kids.WriteString(" ]")
	setObj(pagesID, []byte(fmt.Sprintf("<< /Type /Pages /Kids %s /Count %d >>", kids.String(), len(pageIDs))))

	infoID := 0
	if w.Title != "" {
		infoID = allocID()
		setObj(infoID, []byte(fmt.Sprintf("<< /Title %s /Producer (regarding-shavian) >>", encodePDFUTF16String(w.Title))))
	} else {
		infoID = allocID()
		setObj(infoID, []byte("<< /Producer (regarding-shavian) >>"))
	}

	setObj(catalogID, []byte(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID)))

	// Sort objects by ID ascending so xref emission is sequential.
	sort.Slice(objs, func(i, j int) bool { return objs[i].id < objs[j].id })

	var pdfBuf bytes.Buffer
	pdfBuf.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")

	offsets := make([]int, nextID)
	for _, o := range objs {
		offsets[o.id] = pdfBuf.Len()
		fmt.Fprintf(&pdfBuf, "%d 0 obj\n", o.id)
		pdfBuf.Write(o.body)
		pdfBuf.WriteString("\nendobj\n")
	}

	xrefOffset := pdfBuf.Len()
	fmt.Fprintf(&pdfBuf, "xref\n0 %d\n", nextID)
	pdfBuf.WriteString("0000000000 65535 f \n")
	for id := 1; id < nextID; id++ {
		fmt.Fprintf(&pdfBuf, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&pdfBuf, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		nextID, catalogID, infoID, xrefOffset)

	n, err := out.Write(pdfBuf.Bytes())
	return int64(n), err
}

func flateBytes(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(b); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildStreamObject(dict string, stream []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString(dict)
	buf.WriteString("\nstream\n")
	buf.Write(stream)
	buf.WriteString("\nendstream")
	return buf.Bytes()
}

func buildToUnicodeCMap(sortedGIDs []int, gidToRune map[uint16]rune) string {
	var b strings.Builder
	b.WriteString(`/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def
/CMapName /Adobe-Identity-UCS def
/CMapType 2 def
1 begincodespacerange
<0000> <FFFF>
endcodespacerange
`)
	// Emit in chunks of <= 100 entries per Adobe CMap spec.
	for start := 0; start < len(sortedGIDs); start += 100 {
		end := start + 100
		if end > len(sortedGIDs) {
			end = len(sortedGIDs)
		}
		chunk := sortedGIDs[start:end]
		fmt.Fprintf(&b, "%d beginbfchar\n", len(chunk))
		for _, g := range chunk {
			r := gidToRune[uint16(g)]
			u16 := utf16.Encode([]rune{r})
			fmt.Fprintf(&b, "<%04X> <", g)
			for _, code := range u16 {
				fmt.Fprintf(&b, "%04X", code)
			}
			b.WriteString(">\n")
		}
		b.WriteString("endbfchar\n")
	}
	b.WriteString(`endcmap
CMapName currentdict /CMap defineresource pop
end
end
`)
	return b.String()
}

func encodePDFUTF16String(s string) string {
	u16 := utf16.Encode([]rune(s))
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, c := range u16 {
		fmt.Fprintf(&b, "%04X", c)
	}
	b.WriteByte('>')
	return b.String()
}
