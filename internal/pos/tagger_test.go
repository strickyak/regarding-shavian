package pos

import "testing"

func TestWinkSpecsAndHomographs(t *testing.T) {
	tg, err := NewTagger()
	if err != nil {
		t.Fatalf("NewTagger: %v", err)
	}

	assertPOS := func(sentence string, want []string) {
		t.Helper()
		toks := tg.TagSentence(sentence)
		if len(toks) != len(want) {
			var got []string
			for _, tk := range toks {
				got = append(got, tk.Value+"/"+tk.POS)
			}
			t.Fatalf("sentence %q: got %d tokens %v, want %d %v", sentence, len(toks), got, len(want), want)
		}
		for i, tk := range toks {
			if tk.POS != want[i] {
				t.Errorf("sentence %q token[%d] %q: got POS %q, want %q", sentence, i, tk.Value, tk.POS, want[i])
			}
		}
	}

	// Ported directly from wink-pos-tagger/test/wink-pos-tagger-specs.js
	assertPOS("this is a simple sentence", []string{"DT", "VBZ", "DT", "JJ", "NN"})
	assertPOS("The horses were broken in and ridden in two weeks.",
		[]string{"DT", "NNS", "VBD", "VBN", "IN", "CC", "VBN", "IN", "CD", "NNS", "."})
	assertPOS("I would like to eat a banana.",
		[]string{"PRP", "MD", "VB", "TO", "VB", "DT", "NN", "."})
	assertPOS("I Like to have tea everyday",
		[]string{"PRP", "VBP", "TO", "VB", "NN", "JJ"})
	assertPOS("what o'hara", []string{"WP", "NNP"})
	assertPOS("I am feeling", []string{"PRP", "VBP", "VBG"})
	assertPOS("I have a feeling", []string{"PRP", "VBP", "DT", "NN"})

	// Classic Shavian homograph sentences
	assertPOS("I like to read. I have read many books.",
		[]string{"PRP", "VBP", "TO", "VB", ".", "PRP", "VBP", "VBN", "JJ", "NNS", "."})
	assertPOS("Please record the new record.",
		[]string{"UH", "VB", "DT", "JJ", "NN", "."})
	assertPOS("They live in a live studio.",
		[]string{"PRP", "VBP", "IN", "DT", "JJ", "NN", "."})
	assertPOS("The cold wind began to wind down.",
		[]string{"DT", "JJ", "NN", "VBD", "TO", "VB", "RB", "."})

	// Sentence-initial common words should NOT become spurious NNP, while true names DO!
	assertPOS("Books are great.", []string{"NNS", "VBP", "JJ", "."})
	assertPOS("Green apples taste good.", []string{"JJ", "NNS", "VBP", "JJ", "."})
	assertPOS("London is beautiful.", []string{"NNP", "VBZ", "JJ", "."})
}

func TestLemmatizer(t *testing.T) {
	tg, err := NewTagger()
	if err != nil {
		t.Fatalf("NewTagger: %v", err)
	}
	toks := tg.TagSentence("I ate the entire pizza as I was feeling hungry.")
	wantLemmas := map[string]string{
		"ate":     "eat",
		"feeling": "feel",
		"was":     "be",
		"hungry":  "hungry",
		"pizza":   "pizza",
	}
	for _, tk := range toks {
		if want, ok := wantLemmas[tk.Normal]; ok && tk.Lemma != want {
			t.Errorf("token %q (POS=%s): got lemma %q, want %q", tk.Value, tk.POS, tk.Lemma, want)
		}
	}
}
