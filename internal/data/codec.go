package data

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
)

const bundleMagic = "SHAWDAT1"

// Encode writes b as a gzip-compressed binary stream to w.
func Encode(w io.Writer, b *Bundle) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(gz, 1<<16)
	ew := &encWriter{w: bw}

	ew.raw([]byte(bundleMagic))

	// Build intern pool of POS tags & small strings used repeatedly.
	poolIdx := map[string]uint16{}
	var pool []string
	intern := func(s string) uint16 {
		if id, ok := poolIdx[s]; ok {
			return id
		}
		id := uint16(len(pool))
		pool = append(pool, s)
		poolIdx[s] = id
		return id
	}
	for _, tags := range b.POSLexicon {
		for _, t := range tags {
			intern(t)
		}
	}
	for pass := 0; pass < 4; pass++ {
		for k, rules := range b.ContextRules[pass] {
			intern(k)
			for _, r := range rules {
				intern(r.WillBe)
			}
		}
	}
	for _, lex := range []map[string][]ShawVariant{b.ReadLex, b.AmericanLex} {
		for _, vars := range lex {
			for _, v := range vars {
				for _, p := range v.POS {
					intern(p)
				}
			}
		}
	}

	// 1. Intern pool
	ew.u32(uint32(len(pool)))
	for _, s := range pool {
		ew.str(s)
	}

	// 2. POSLexicon
	ew.u32(uint32(len(b.POSLexicon)))
	for word, tags := range b.POSLexicon {
		ew.str(word)
		ew.u8(uint8(len(tags)))
		for _, t := range tags {
			ew.u16(poolIdx[t])
		}
	}

	// 3. WordNet bitmasks
	ew.u32(uint32(len(b.WordNet)))
	for word, mask := range b.WordNet {
		ew.str(word)
		ew.u8(mask)
	}

	// 4. Lemmatizer exception maps
	for _, m := range []map[string]string{b.AdjExceptions, b.NounExceptions, b.VerbExceptions} {
		ew.u32(uint32(len(m)))
		for k, v := range m {
			ew.str(k)
			ew.str(v)
		}
	}

	// 5. 4 passes of ContextRules
	for pass := 0; pass < 4; pass++ {
		rm := b.ContextRules[pass]
		ew.u32(uint32(len(rm)))
		for posKey, rules := range rm {
			ew.u16(poolIdx[posKey])
			ew.u16(uint16(len(rules)))
			for _, r := range rules {
				ew.u8(uint8(r.ThenPosAt))
				ew.u16(poolIdx[r.WillBe])
				ew.u8(uint8(len(r.Preds)))
				for _, p := range r.Preds {
					ew.u8(uint8(p.Op))
					ew.u8(uint8(p.Prop))
					ew.u8(uint8(p.Delta))
					ew.u8(uint8(p.RangeMin))
					ew.u8(uint8(p.RangeMax))
					ew.u8(uint8(p.Kind))
					ew.u8(uint8(len(p.Values)))
					for _, val := range p.Values {
						ew.str(val)
					}
				}
			}
		}
	}

	// 6. ReadLex & AmericanLex
	for _, lex := range []map[string][]ShawVariant{b.ReadLex, b.AmericanLex} {
		ew.u32(uint32(len(lex)))
		for hw, vars := range lex {
			ew.str(hw)
			ew.u8(uint8(len(vars)))
			for _, v := range vars {
				ew.str(v.Shavian)
				ew.u8(v.Syllables)
				ew.u8(v.Flags)
				ew.u8(uint8(len(v.POS)))
				for _, p := range v.POS {
					ew.u16(poolIdx[p])
				}
				ew.u8(uint8(len(v.VowelStress)))
				ew.raw(v.VowelStress)
			}
		}
	}

	if ew.err != nil {
		return ew.err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	return gz.Close()
}

// Decode reads a gzip-compressed binary stream into a Bundle.
func Decode(r io.Reader) (*Bundle, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("gzip reader: %w", err)
	}
	defer gz.Close()

	dr := &decReader{r: bufio.NewReaderSize(gz, 1<<16)}
	magic := dr.bytes(len(bundleMagic))
	if string(magic) != bundleMagic {
		return nil, fmt.Errorf("invalid data bundle magic %q", string(magic))
	}

	poolLen := int(dr.u32())
	pool := make([]string, poolLen)
	for i := 0; i < poolLen; i++ {
		pool[i] = dr.str()
	}

	b := &Bundle{}

	posLen := int(dr.u32())
	b.POSLexicon = make(map[string][]string, posLen)
	for i := 0; i < posLen; i++ {
		w := dr.str()
		n := int(dr.u8())
		tags := make([]string, n)
		for j := 0; j < n; j++ {
			tags[j] = pool[dr.u16()]
		}
		b.POSLexicon[w] = tags
	}

	wnLen := int(dr.u32())
	b.WordNet = make(map[string]uint8, wnLen)
	for i := 0; i < wnLen; i++ {
		w := dr.str()
		b.WordNet[w] = dr.u8()
	}

	readStrMap := func() map[string]string {
		n := int(dr.u32())
		m := make(map[string]string, n)
		for i := 0; i < n; i++ {
			k := dr.str()
			v := dr.str()
			m[k] = v
		}
		return m
	}
	b.AdjExceptions = readStrMap()
	b.NounExceptions = readStrMap()
	b.VerbExceptions = readStrMap()

	for pass := 0; pass < 4; pass++ {
		nKeys := int(dr.u32())
		rm := make(map[string][]ContextRule, nKeys)
		for i := 0; i < nKeys; i++ {
			posKey := pool[dr.u16()]
			nRules := int(dr.u16())
			rules := make([]ContextRule, nRules)
			for j := 0; j < nRules; j++ {
				thenAt := int8(dr.u8())
				willBe := pool[dr.u16()]
				nPreds := int(dr.u8())
				preds := make([]RulePred, nPreds)
				for k := 0; k < nPreds; k++ {
					op := RuleOp(dr.u8())
					prop := RuleProp(dr.u8())
					delta := int8(dr.u8())
					rMin := int8(dr.u8())
					rMax := int8(dr.u8())
					kind := MatchKind(dr.u8())
					nVals := int(dr.u8())
					vals := make([]string, nVals)
					for m := 0; m < nVals; m++ {
						vals[m] = dr.str()
					}
					preds[k] = RulePred{
						Op: op, Prop: prop, Delta: delta,
						RangeMin: rMin, RangeMax: rMax,
						Kind: kind, Values: vals,
					}
				}
				rules[j] = ContextRule{Preds: preds, ThenPosAt: thenAt, WillBe: willBe}
			}
			rm[posKey] = rules
		}
		b.ContextRules[pass] = rm
	}

	readShawLex := func() map[string][]ShawVariant {
		n := int(dr.u32())
		m := make(map[string][]ShawVariant, n)
		for i := 0; i < n; i++ {
			hw := dr.str()
			nv := int(dr.u8())
			vars := make([]ShawVariant, nv)
			for j := 0; j < nv; j++ {
				shaw := dr.str()
				syl := dr.u8()
				flags := dr.u8()
				np := int(dr.u8())
				var pos []string
				if np > 0 {
					pos = make([]string, np)
					for k := 0; k < np; k++ {
						pos[k] = pool[dr.u16()]
					}
				}
				ns := int(dr.u8())
				var stress []uint8
				if ns > 0 {
					stress = make([]uint8, ns)
					copy(stress, dr.bytes(ns))
				}
				vars[j] = ShawVariant{
					Shavian: shaw, POS: pos, Syllables: syl,
					VowelStress: stress, Flags: flags,
				}
			}
			m[hw] = vars
		}
		return m
	}
	b.ReadLex = readShawLex()
	b.AmericanLex = readShawLex()

	if dr.err != nil {
		return nil, dr.err
	}
	return b, nil
}

type encWriter struct {
	w   *bufio.Writer
	buf [4]byte
	err error
}

func (e *encWriter) raw(b []byte) {
	if e.err != nil || len(b) == 0 {
		return
	}
	_, e.err = e.w.Write(b)
}

func (e *encWriter) u8(v uint8) {
	if e.err != nil {
		return
	}
	e.err = e.w.WriteByte(v)
}

func (e *encWriter) u16(v uint16) {
	if e.err != nil {
		return
	}
	binary.LittleEndian.PutUint16(e.buf[:2], v)
	_, e.err = e.w.Write(e.buf[:2])
}

func (e *encWriter) u32(v uint32) {
	if e.err != nil {
		return
	}
	binary.LittleEndian.PutUint32(e.buf[:4], v)
	_, e.err = e.w.Write(e.buf[:4])
}

func (e *encWriter) str(s string) {
	if len(s) > 0xFFFF {
		s = s[:0xFFFF]
	}
	e.u16(uint16(len(s)))
	if e.err != nil {
		return
	}
	_, e.err = e.w.WriteString(s)
}

type decReader struct {
	r   *bufio.Reader
	buf [4]byte
	err error
}

func (d *decReader) bytes(n int) []byte {
	if d.err != nil || n == 0 {
		return nil
	}
	out := make([]byte, n)
	_, d.err = io.ReadFull(d.r, out)
	return out
}

func (d *decReader) u8() uint8 {
	if d.err != nil {
		return 0
	}
	b, err := d.r.ReadByte()
	if err != nil {
		d.err = err
		return 0
	}
	return b
}

func (d *decReader) u16() uint16 {
	if d.err != nil {
		return 0
	}
	if _, err := io.ReadFull(d.r, d.buf[:2]); err != nil {
		d.err = err
		return 0
	}
	return binary.LittleEndian.Uint16(d.buf[:2])
}

func (d *decReader) u32() uint32 {
	if d.err != nil {
		return 0
	}
	if _, err := io.ReadFull(d.r, d.buf[:4]); err != nil {
		d.err = err
		return 0
	}
	return binary.LittleEndian.Uint32(d.buf[:4])
}

func (d *decReader) str() string {
	n := int(d.u16())
	if d.err != nil || n == 0 {
		return ""
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(d.r, b); err != nil {
		d.err = err
		return ""
	}
	return string(b)
}
