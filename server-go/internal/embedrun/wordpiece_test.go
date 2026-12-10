package embedrun

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The BERT tokenizer (all-MiniLM-L6-v2's shape) and the Unigram one with
// WhitespaceSplit before Metaspace and added tokens that strip
// (paraphrase-multilingual-MiniLM's) give the ids transformers.js gave for
// the same files: clean_text, CJK spacing by UTF-16 unit, lowercasing with
// the final sigma, accent stripping, BERT punctuation, greedy pieces, the
// per-word length cap and truncation to model_max_length.
func TestWordPieceAndSequenceMatchTransformersJS(t *testing.T) {
	for _, name := range []string{"tinywp", "tinyspm"} {
		t.Run(name, func(t *testing.T) {
			var cfg struct {
				Max int `json:"model_max_length"`
			}
			readJSON(t, filepath.Join("testdata", name, "tokenizer_config.json"), &cfg)
			tok, err := loadTokenizer(filepath.Join("testdata", name, "tokenizer.json"), cfg.Max)
			if err != nil {
				t.Fatal(err)
			}
			var cases []struct {
				Text string  `json:"text"`
				IDs  []int64 `json:"ids"`
			}
			readJSON(t, filepath.Join("testdata", name+"_ids.json"), &cases)
			if len(cases) < 40 {
				t.Fatalf("%d cases", len(cases))
			}
			for _, c := range cases {
				if got := tok.encode(c.Text); !slices.Equal(got, c.IDs) {
					t.Errorf("%q: %v, want %v", c.Text, got, c.IDs)
				}
			}
		})
	}
}

func TestWordPieceRejectsWhatItDoesNotReproduce(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "tinywp", "tokenizer.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseTokenizer(b, 0); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(m map[string]any){
		"precompiled": func(m map[string]any) { m["normalizer"] = map[string]any{"type": "Precompiled"} },
		"whitespace":  func(m map[string]any) { m["pre_tokenizer"] = map[string]any{"type": "Whitespace"} },
		"unk":         func(m map[string]any) { m["model"].(map[string]any)["unk_token"] = "<unk>" },
		"no prefix":   func(m map[string]any) { delete(m["model"].(map[string]any), "continuing_subword_prefix") },
		"list vocab":  func(m map[string]any) { m["model"].(map[string]any)["vocab"] = []any{[]any{"a", 0.0}} },
		"unigram":     func(m map[string]any) { m["model"].(map[string]any)["type"] = "Unigram" },
		"no post":     func(m map[string]any) { delete(m, "post_processor") },
	} {
		var c map[string]any
		_ = json.Unmarshal(b, &c)
		edit(c)
		out, _ := json.Marshal(c)
		if _, err := parseTokenizer(out, 0); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	b, err = os.ReadFile(filepath.Join("testdata", "tinyspm", "tokenizer.json"))
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(m map[string]any){
		"split last": func(m map[string]any) {
			p := m["pre_tokenizer"].(map[string]any)["pretokenizers"].([]any)
			p[0], p[1] = p[1], p[0]
		},
		"three": func(m map[string]any) {
			p := m["pre_tokenizer"].(map[string]any)
			p["pretokenizers"] = append(p["pretokenizers"].([]any), map[string]any{"type": "WhitespaceSplit"})
		},
		"bert normalizer": func(m map[string]any) { m["normalizer"] = map[string]any{"type": "BertNormalizer"} },
	} {
		var c map[string]any
		_ = json.Unmarshal(b, &c)
		edit(c)
		out, _ := json.Marshal(c)
		if _, err := parseTokenizer(out, 0); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestJSLower(t *testing.T) {
	sigma, final, small := string(rune(0x3A3)), string(rune(0x3C2)), string(rune(0x3C3))
	alpha, aSmall := string(rune(0x391)), string(rune(0x3B1))
	for in, want := range map[string]string{
		"ABC":                       "abc",
		sigma:                       small,
		alpha + sigma:               aSmall + final,
		alpha + sigma + alpha:       aSmall + small + aSmall,
		alpha + sigma + ".":         aSmall + final + ".",
		alpha + sigma + "'" + alpha: aSmall + small + "'" + aSmall,
		" " + sigma + alpha:         " " + small + aSmall,
		string(rune(0x130)):         "i" + string(rune(0x307)),
	} {
		if got := jsLower(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
