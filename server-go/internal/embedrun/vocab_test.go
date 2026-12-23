package embedrun

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// unigramVocab takes what the []any decode took, entry for entry.
func TestUnigramVocab(t *testing.T) {
	v, s, err := unigramVocab([]byte(` [ ["<unk>", 0], ["▁a\"b", -1.5e2] ,["x",-3]] `))
	if err != nil || !slices.Equal(v, []string{"<unk>", "▁a\"b", "x"}) || !slices.Equal(s, []float64{0, -150, -3}) {
		t.Fatalf("%q %v %v", v, s, err)
	}
	for _, bad := range []string{
		``, `null`, `{}`, `[["a"]]`, `[["a", 1, 2]]`, `[[1, "a"]]`, `[["a", "1"]]`, `[["a", null]]`, `["a"]`, `[["a", 1]`,
	} {
		if _, _, err := unigramVocab([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}

// slowTok is the file read by encoding/json alone.
func slowTok(b []byte) (*tokJSON, error) {
	j := &tokJSON{}
	if err := json.Unmarshal(b, j); err != nil {
		return nil, err
	}
	j.Model.Vocab.taken = false
	return j, nil
}

func sameTok(t *testing.T, b []byte) (taken bool) {
	t.Helper()
	fast, err1 := readTokJSON(b)
	slow, err2 := slowTok(b)
	if (err1 == nil) != (err2 == nil) {
		t.Fatalf("%.300q: %v, encoding/json: %v", b, err1, err2)
	}
	if err1 != nil {
		return false
	}
	taken = fast.Model.Vocab.taken
	fv, fs, err1 := fast.Model.Vocab.unigram()
	sv, ss, err2 := slow.Model.Vocab.unigram()
	if (err1 == nil) != (err2 == nil) || !slices.Equal(fv, sv) || !slices.Equal(fs, ss) {
		t.Fatalf("%.300q: %.200q %.200v %v, encoding/json: %.200q %.200v %v", b, fv, fs, err1, sv, ss, err2)
	}
	fast.Model.Vocab, slow.Model.Vocab = vocabJSON{}, vocabJSON{}
	if !reflect.DeepEqual(fast, slow) {
		t.Fatalf("%.300q: the rest differs", b)
	}
	return taken
}

// The one-pass reader gives what encoding/json gives, or leaves the file to
// it: files of the shape, near misses, and random damage to both.
func TestReadTokJSON(t *testing.T) {
	good := `{"version":"1.0","added_tokens":[{"id":0,"content":"<s>"}],"model":{"type":"Unigram","unk_id":0, "vocab" : [ ["<unk>", 0], ["▁a\"b\\", -1.5e2] ,["\u4f60\ud83d\ude00",-3],["\n",-0.0],["",1E-3]], "byte_fallback":false}}`
	if !sameTok(t, []byte(good)) {
		t.Fatal("the plain shape went to encoding/json")
	}
	for _, s := range []string{
		``, `{}`, `null`, `{"model":{"vocab":-1}}`, `{"model":{"vocab":null}}`, `{"model":{"vocab":[]}}`, `{"model":{"vocab":{"a":0,"b":1}}}`,
		`{"vocab":[["a",1]],"model":{"type":"Unigram"}}`,                   // not the model's
		`{"model":{"vocab":[["a",1]],"Vocab":[["b",2]]}}`,                  // encoding/json takes the last
		`{"model":{"Vocab":[["b",2]],"vocab":[["a",1]]}}`,                  //
		`{"model":{"vocab":[["a",1]],"vocab":[["b",2]]}}`,                  //
		`{"model":{"type":"\"vocab\":[[","vocab":[["a",1]]}}`,              // the key inside a string
		`{"model":{"type":"x\\"  ,"vocab":[["a",01]]}}`,                    // not numbers in JSON
		`{"model":{"vocab":[["a",1.]]}}`, `{"model":{"vocab":[["a",+1]]}}`, //
		`{"model":{"vocab":[["a",.5]]}}`, `{"model":{"vocab":[["a",1e999]]}}`, //
		`{"model":{"vocab":[["a",NaN]]}}`, `{"model":{"vocab":[["a",-]]}}`, //
		"{\"model\":{\"vocab\":[[\"\xff\",1]]}}", "{\"model\":{\"vocab\":[[\"a\nb\",1]]}}",
		`{"model":{"vocab":[["\ud83d",1],["\x",2]]}}`, `{"model":{"vocab":[["\ud83d",1]]}}`,
		`{"model":{"vocab":[["a",1],]}}`, `{"model":{"vocab":[["a",1]]`, `{"model":{"vocab":[["a",1]]}} x`, `{"model":{"vocab":[["a",1]`,
	} {
		sameTok(t, []byte(s))
	}
	rnd := rand.New(rand.NewPCG(4, 17))
	bits := []byte("[]{}\",:\\ \n0123456789-+.eEuabc\xff")
	taken := 0
	for range 60000 {
		b := []byte(good)
		for range 1 + rnd.IntN(3) {
			i := rnd.IntN(len(b))
			switch rnd.IntN(3) {
			case 0:
				b[i] = bits[rnd.IntN(len(bits))]
			case 1:
				b = slices.Delete(b, i, i+1)
			default:
				b = slices.Insert(b, i, bits[rnd.IntN(len(bits))])
			}
		}
		if sameTok(t, b) {
			taken++
		}
	}
	if taken < 1000 {
		t.Errorf("only %d damaged files were read in one pass", taken)
	}
}

// The real files are read in one pass, to the tokenizer encoding/json makes.
func TestReadTokJSONModels(t *testing.T) {
	seen := false
	for _, env := range []string{"ALMA_EMBEDRUN_E5_DIR", "ALMA_EMBEDRUN_PMINILM_DIR", "ALMA_EMBEDRUN_MINILM_DIR"} {
		dir := os.Getenv(env)
		if dir == "" {
			continue
		}
		seen = true
		b, err := os.ReadFile(filepath.Join(dir, "tokenizer.json"))
		if err != nil {
			t.Fatal(err)
		}
		if taken := sameTok(t, b); taken != (env != "ALMA_EMBEDRUN_MINILM_DIR") {
			t.Errorf("%s: read in one pass: %v", env, taken)
		}
	}
	if !seen {
		t.Skip("no model folder given")
	}
}
