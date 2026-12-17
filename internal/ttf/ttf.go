// Package ttf provides a pure-Go TrueType (.ttf) parser supporting both BMP
// (Format 4) and Supplemental Multilingual Plane (Format 12) cmap tables,
// horizontal advance metrics (hmtx), and per-glyph bounding boxes (loca/glyf).
package ttf

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"strings"
	"unicode/utf16"
)

//GlyphBBox holds glyph outline bounds in font design units (UnitsPerEm).
type GlyphBBox struct {
	XMin       int
	YMin       int
	XMax       int
	YMax       int
	HasOutline bool
}

// Font holds parsed metrics, character-to-glyph mappings, and raw bytes of a TrueType font.
type Font struct {
	Raw            []byte
	PostScriptName string
	UnitsPerEm     int
	Ascent         int
	Descent        int
	LineGap        int
	CapHeight      int
	XHeight        int
	ItalicAngle    float64
	FontBBox       [4]int // xMin, yMin, xMax, yMax in design units
	NumGlyphs      int

	cmap      map[rune]uint16
	advances  []uint16
	bboxes    []GlyphBBox
}

type tableEntry struct {
	offset uint32
	length uint32
}

// LoadFile reads and parses a TrueType font from path.
func LoadFile(path string) (*Font, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

// Parse parses an in-memory TrueType (.ttf) font binary.
func Parse(raw []byte) (*Font, error) {
	if len(raw) < 12 {
		return nil, fmt.Errorf("ttf too short (%d bytes)", len(raw))
	}
	sfntVer := binary.BigEndian.Uint32(raw[0:4])
	if sfntVer != 0x00010000 && sfntVer != 0x74727565 { // 0x00010000 or 'true'
		return nil, fmt.Errorf("unsupported sfnt version 0x%08X (only TrueType .ttf outlines supported)", sfntVer)
	}
	numTables := int(binary.BigEndian.Uint16(raw[4:6]))
	if len(raw) < 12+numTables*16 {
		return nil, fmt.Errorf("ttf truncated table directory")
	}

	tables := make(map[string]tableEntry, numTables)
	for i := 0; i < numTables; i++ {
		off := 12 + i*16
		tag := string(raw[off : off+4])
		toff := binary.BigEndian.Uint32(raw[off+8 : off+12])
		tlen := binary.BigEndian.Uint32(raw[off+12 : off+16])
		if uint64(toff)+uint64(tlen) > uint64(len(raw)) {
			return nil, fmt.Errorf("ttf table %q out of bounds", tag)
		}
		tables[tag] = tableEntry{offset: toff, length: tlen}
	}

	getSlice := func(tag string) ([]byte, bool) {
		te, ok := tables[tag]
		if !ok {
			return nil, false
		}
		return raw[te.offset : te.offset+te.length], true
	}

	head, ok := getSlice("head")
	if !ok || len(head) < 54 {
		return nil, fmt.Errorf("ttf missing or short 'head' table")
	}
	upm := int(binary.BigEndian.Uint16(head[18:20]))
	if upm <= 0 {
		return nil, fmt.Errorf("invalid unitsPerEm %d", upm)
	}
	indexToLocFmt := int16(binary.BigEndian.Uint16(head[50:52]))

	f := &Font{
		Raw:        raw,
		UnitsPerEm: upm,
		FontBBox: [4]int{
			int(int16(binary.BigEndian.Uint16(head[36:38]))),
			int(int16(binary.BigEndian.Uint16(head[38:40]))),
			int(int16(binary.BigEndian.Uint16(head[40:42]))),
			int(int16(binary.BigEndian.Uint16(head[42:44]))),
		},
	}

	hhea, ok := getSlice("hhea")
	if !ok || len(hhea) < 36 {
		return nil, fmt.Errorf("ttf missing or short 'hhea' table")
	}
	f.Ascent = int(int16(binary.BigEndian.Uint16(hhea[4:6])))
	f.Descent = int(int16(binary.BigEndian.Uint16(hhea[6:8])))
	f.LineGap = int(int16(binary.BigEndian.Uint16(hhea[8:10])))
	numHMetrics := int(binary.BigEndian.Uint16(hhea[34:36]))

	maxp, ok := getSlice("maxp")
	if !ok || len(maxp) < 6 {
		return nil, fmt.Errorf("ttf missing or short 'maxp' table")
	}
	f.NumGlyphs = int(binary.BigEndian.Uint16(maxp[4:6]))

	if post, ok := getSlice("post"); ok && len(post) >= 8 {
		fixed := int32(binary.BigEndian.Uint32(post[4:8]))
		f.ItalicAngle = float64(fixed) / 65536.0
	}

	f.CapHeight = int(math.Round(float64(f.Ascent) * 0.7))
	f.XHeight = int(math.Round(float64(upm) * 0.546))
	if os2, ok := getSlice("OS/2"); ok && len(os2) >= 90 {
		ver := binary.BigEndian.Uint16(os2[0:2])
		if ver >= 2 {
			xh := int(int16(binary.BigEndian.Uint16(os2[86:88])))
			ch := int(int16(binary.BigEndian.Uint16(os2[88:90])))
			if xh > 0 {
				f.XHeight = xh
			}
			if ch > 0 {
				f.CapHeight = ch
			}
		}
	}

	f.PostScriptName = "EmbeddedTTF"
	if nameTbl, ok := getSlice("name"); ok {
		if ps := parsePostScriptName(nameTbl); ps != "" {
			f.PostScriptName = ps
		}
	}

	// Parse hmtx
	hmtx, ok := getSlice("hmtx")
	if !ok || len(hmtx) < numHMetrics*4 {
		return nil, fmt.Errorf("ttf missing or short 'hmtx' table")
	}
	f.advances = make([]uint16, f.NumGlyphs)
	var lastAdv uint16
	for i := 0; i < f.NumGlyphs; i++ {
		if i < numHMetrics {
			lastAdv = binary.BigEndian.Uint16(hmtx[i*4 : i*4+2])
		}
		f.advances[i] = lastAdv
	}

	// Parse cmap (Format 12 preferred, Format 4 merged/fallback)
	cmapTbl, ok := getSlice("cmap")
	if !ok {
		return nil, fmt.Errorf("ttf missing 'cmap' table")
	}
	cmap, err := parseCmap(cmapTbl)
	if err != nil {
		return nil, err
	}
	f.cmap = cmap

	// Parse loca + glyf bounding boxes
	f.bboxes = make([]GlyphBBox, f.NumGlyphs)
	loca, hasLoca := getSlice("loca")
	glyf, hasGlyf := getSlice("glyf")
	if hasLoca && hasGlyf {
		offsets := make([]uint32, f.NumGlyphs+1)
		validLoca := false
		if indexToLocFmt == 0 && len(loca) >= (f.NumGlyphs+1)*2 {
			for i := 0; i <= f.NumGlyphs; i++ {
				offsets[i] = uint32(binary.BigEndian.Uint16(loca[i*2:i*2+2])) * 2
			}
			validLoca = true
		} else if indexToLocFmt == 1 && len(loca) >= (f.NumGlyphs+1)*4 {
			for i := 0; i <= f.NumGlyphs; i++ {
				offsets[i] = binary.BigEndian.Uint32(loca[i*4 : i*4+4])
			}
			validLoca = true
		}
		if validLoca {
			for gid := 0; gid < f.NumGlyphs; gid++ {
				start := offsets[gid]
				end := offsets[gid+1]
				if end > start && int(start)+10 <= len(glyf) {
					f.bboxes[gid] = GlyphBBox{
						XMin:       int(int16(binary.BigEndian.Uint16(glyf[start+2 : start+4]))),
						YMin:       int(int16(binary.BigEndian.Uint16(glyf[start+4 : start+6]))),
						XMax:       int(int16(binary.BigEndian.Uint16(glyf[start+6 : start+8]))),
						YMax:       int(int16(binary.BigEndian.Uint16(glyf[start+8 : start+10]))),
						HasOutline: true,
					}
				}
			}
		}
	}

	return f, nil
}

func parsePostScriptName(nameTbl []byte) string {
	if len(nameTbl) < 6 {
		return ""
	}
	count := int(binary.BigEndian.Uint16(nameTbl[2:4]))
	strOff := int(binary.BigEndian.Uint16(nameTbl[4:6]))
	if len(nameTbl) < 6+count*12 {
		return ""
	}
	for i := 0; i < count; i++ {
		rec := nameTbl[6+i*12 : 6+(i+1)*12]
		pid := binary.BigEndian.Uint16(rec[0:2])
		nameID := binary.BigEndian.Uint16(rec[6:8])
		length := int(binary.BigEndian.Uint16(rec[8:10]))
		offset := strOff + int(binary.BigEndian.Uint16(rec[10:12]))
		if nameID != 6 || offset+length > len(nameTbl) {
			continue
		}
		data := nameTbl[offset : offset+length]
		var s string
		if pid == 3 || pid == 0 {
			u16 := make([]uint16, length/2)
			for k := range u16 {
				u16[k] = binary.BigEndian.Uint16(data[k*2 : k*2+2])
			}
			s = string(utf16.Decode(u16))
		} else if pid == 1 {
			s = string(data)
		}
		s = sanitizePDFName(s)
		if s != "" {
			return s
		}
	}
	return ""
}

func sanitizePDFName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func parseCmap(tbl []byte) (map[rune]uint16, error) {
	if len(tbl) < 4 {
		return nil, fmt.Errorf("cmap table too short")
	}
	numSub := int(binary.BigEndian.Uint16(tbl[2:4]))
	if len(tbl) < 4+numSub*8 {
		return nil, fmt.Errorf("cmap directory truncated")
	}

	out := make(map[rune]uint16, 256)
	var fmt4Subs [][]byte
	var fmt12Subs [][]byte

	for i := 0; i < numSub; i++ {
		rec := tbl[4+i*8 : 12+i*8]
		pid := binary.BigEndian.Uint16(rec[0:2])
		if pid != 0 && pid != 3 {
			continue
		}
		soff := int(binary.BigEndian.Uint32(rec[4:8]))
		if soff+4 > len(tbl) {
			continue
		}
		format := binary.BigEndian.Uint16(tbl[soff : soff+2])
		switch format {
		case 4:
			fmt4Subs = append(fmt4Subs, tbl[soff:])
		case 12:
			fmt12Subs = append(fmt12Subs, tbl[soff:])
		}
	}

	for _, sub := range fmt4Subs {
		parseCmapFormat4(sub, out)
	}
	for _, sub := range fmt12Subs {
		parseCmapFormat12(sub, out)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no supported Unicode cmap (format 4 or 12) found")
	}
	return out, nil
}

func parseCmapFormat4(sub []byte, out map[rune]uint16) {
	if len(sub) < 14 {
		return
	}
	length := int(binary.BigEndian.Uint16(sub[2:4]))
	if length > len(sub) {
		length = len(sub)
	}
	sub = sub[:length]
	segCountX2 := int(binary.BigEndian.Uint16(sub[6:8]))
	segCount := segCountX2 / 2
	if len(sub) < 16+segCount*8 {
		return
	}
	endOff := 14
	startOff := 16 + segCount*2
	deltaOff := 16 + segCount*4
	rangeOff := 16 + segCount*6

	for i := 0; i < segCount; i++ {
		endCode := int(binary.BigEndian.Uint16(sub[endOff+i*2 : endOff+i*2+2]))
		startCode := int(binary.BigEndian.Uint16(sub[startOff+i*2 : startOff+i*2+2]))
		if startCode == 0xFFFF && endCode == 0xFFFF {
			break
		}
		idDelta := int(int16(binary.BigEndian.Uint16(sub[deltaOff+i*2 : deltaOff+i*2+2])))
		idRangeOffset := int(binary.BigEndian.Uint16(sub[rangeOff+i*2 : rangeOff+i*2+2]))

		for cp := startCode; cp <= endCode; cp++ {
			var gid uint16
			if idRangeOffset == 0 {
				gid = uint16((cp + idDelta) & 0xFFFF)
			} else {
				idxOff := rangeOff + i*2 + idRangeOffset + (cp-startCode)*2
				if idxOff+2 > len(sub) {
					continue
				}
				g := int(binary.BigEndian.Uint16(sub[idxOff : idxOff+2]))
				if g != 0 {
					gid = uint16((g + idDelta) & 0xFFFF)
				}
			}
			if gid != 0 {
				out[rune(cp)] = gid
			}
		}
	}
}

func parseCmapFormat12(sub []byte, out map[rune]uint16) {
	if len(sub) < 16 {
		return
	}
	nGroups := int(binary.BigEndian.Uint32(sub[12:16]))
	if len(sub) < 16+nGroups*12 {
		return
	}
	for i := 0; i < nGroups; i++ {
		off := 16 + i*12
		startCP := binary.BigEndian.Uint32(sub[off : off+4])
		endCP := binary.BigEndian.Uint32(sub[off+4 : off+8])
		startGID := binary.BigEndian.Uint32(sub[off+8 : off+12])
		for cp := startCP; cp <= endCP; cp++ {
			gid := startGID + (cp - startCP)
			if gid > 0 && gid <= 0xFFFF {
				out[rune(cp)] = uint16(gid)
			}
		}
	}
}

// LookupGID maps a Unicode code point to its 16-bit TrueType Glyph ID.
func (f *Font) LookupGID(r rune) (uint16, bool) {
	gid, ok := f.cmap[r]
	return gid, ok && gid != 0 && int(gid) < f.NumGlyphs
}

// AdvanceUnits returns the horizontal advance width of gid in font design units.
func (f *Font) AdvanceUnits(gid uint16) int {
	if int(gid) >= len(f.advances) {
		return f.UnitsPerEm / 2
	}
	return int(f.advances[gid])
}

// Advance1000 returns the horizontal advance width of gid scaled to PDF 1/1000 em integer units.
func (f *Font) Advance1000(gid uint16) int {
	return f.Scale1000(f.AdvanceUnits(gid))
}

// Scale1000 converts a measurement from font design units to PDF 1/1000 em units.
func (f *Font) Scale1000(units int) int {
	return int(math.Round(float64(units) * 1000.0 / float64(f.UnitsPerEm)))
}

// BBox returns the outline bounding box of gid in font design units.
func (f *Font) BBox(gid uint16) GlyphBBox {
	if int(gid) >= len(f.bboxes) {
		return GlyphBBox{}
	}
	return f.bboxes[gid]
}
