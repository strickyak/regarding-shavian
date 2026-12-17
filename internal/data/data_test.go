package data

import "testing"

func TestLoadBundle(t *testing.T) {
	b, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if len(b.POSLexicon) < 10000 {
		t.Fatalf("POSLexicon too small: %d", len(b.POSLexicon))
	}
	if tags := b.POSLexicon["the"]; len(tags) == 0 || tags[0] != "DT" {
		t.Fatalf("POSLexicon['the'] = %v, want DT first", tags)
	}
	if tags := b.POSLexicon["'s"]; len(tags) == 0 || tags[0] != "POS" {
		t.Fatalf("POSLexicon[\"'s\"] = %v, want POS first", tags)
	}
	if b.VerbExceptions["ate"] != "eat" {
		t.Fatalf("VerbExceptions['ate'] = %q, want 'eat'", b.VerbExceptions["ate"])
	}
	if b.WordNet["eat"]&WNVerb == 0 {
		t.Fatalf("WordNet['eat'] missing WNVerb flag: %08b", b.WordNet["eat"])
	}

	// Check ReadLex entries
	forVars := b.ReadLex["for"]
	if len(forVars) == 0 || forVars[0].Shavian != "𐑓" || forVars[0].Syllables != 1 {
		t.Fatalf("ReadLex['for'] = %+v, want 𐑓 (1 syl)", forVars)
	}
	musicRL := b.ReadLex["music"]
	if len(musicRL) == 0 || musicRL[0].Shavian != "𐑥𐑿𐑟𐑦𐑒" || musicRL[0].Syllables != 2 || len(musicRL[0].VowelStress) != 2 || musicRL[0].VowelStress[0] != 1 {
		t.Fatalf("ReadLex['music'] = %+v", musicRL)
	}
	repRL := b.ReadLex["reputation"]
	if len(repRL) == 0 || repRL[0].Syllables != 4 || repRL[0].VowelStress[0] != 2 || repRL[0].VowelStress[2] != 1 {
		t.Fatalf("ReadLex['reputation'] = %+v, want secondary stress on v0 and primary on v2", repRL)
	}
	abRL := b.ReadLex["aberration"]
	if len(abRL) == 0 || abRL[0].Shavian != "𐑨𐑚𐑼𐑱𐑖𐑩𐑯" || abRL[0].VowelStress[0] != 2 || abRL[0].VowelStress[1] != 0 || abRL[0].VowelStress[2] != 1 {
		t.Fatalf("ReadLex['aberration'] = %+v, want [2 0 1 0]", abRL)
	}

	// Check AmericanLex entries
	forAm := b.AmericanLex["for"]
	if len(forAm) == 0 || forAm[0].Shavian != "𐑓𐑹" {
		t.Fatalf("AmericanLex['for'] = %+v, want 𐑓𐑹", forAm)
	}
	ateAm := b.AmericanLex["ate"]
	if len(ateAm) == 0 || ateAm[0].Shavian != "𐑱𐑑" {
		t.Fatalf("AmericanLex['ate'] = %+v, want 𐑱𐑑", ateAm)
	}
	aardAm := b.AmericanLex["aardvark"]
	if len(aardAm) == 0 || aardAm[0].Shavian != "𐑸𐑛𐑝𐑸𐑒" || aardAm[0].Syllables != 2 || aardAm[0].VowelStress[0] != 1 || aardAm[0].VowelStress[1] != 2 {
		t.Fatalf("AmericanLex['aardvark'] = %+v, want 𐑸𐑛𐑝𐑸𐑒 [1 2]", aardAm)
	}
}
