package embedrun

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

// The tiny graph is a two-layer BERT built like the exported encoders and
// quantized the same way (onnxruntime quantize_dynamic, per-channel int8):
// the same 22 ops as multilingual-e5-small. Its hidden states match what
// onnxruntime computed for it.
func TestTinyGraphMatchesOnnxRuntime(t *testing.T) {
	n, err := loadNet(filepath.Join("testdata", "tiny.onnx"))
	if err != nil {
		t.Fatal(err)
	}
	ops := map[string]bool{}
	for _, nd := range n.g.nodes {
		ops[nd.op] = true
	}
	if len(ops) != 22 {
		t.Fatalf("ops = %v", ops)
	}
	var cases []struct {
		IDs    []int64   `json:"ids"`
		Hidden []float64 `json:"hidden"`
	}
	readJSON(t, filepath.Join("testdata", "tiny_hidden.json"), &cases)
	for _, c := range cases {
		L := len(c.IDs)
		ones := make([]int64, L)
		for i := range ones {
			ones[i] = 1
		}
		res, err := n.run(t.Context(), map[string]*tensor{
			"input_ids":      {dt: dtInt64, shape: []int{1, L}, i: c.IDs},
			"attention_mask": {dt: dtInt64, shape: []int{1, L}, i: ones},
			"token_type_ids": {dt: dtInt64, shape: []int{1, L}, i: make([]int64, L)},
		})
		if err != nil {
			t.Fatal(err)
		}
		h := res["last_hidden_state"]
		if !slices.Equal(h.shape, []int{1, L, 16}) || len(h.f) != len(c.Hidden) {
			t.Fatalf("%v: shape %v", c.IDs, h.shape)
		}
		var worst float64
		for i, v := range h.f {
			worst = max(worst, math.Abs(float64(v)-c.Hidden[i]))
		}
		if worst > 1e-3 {
			t.Errorf("%v: max diff %g", c.IDs, worst)
		}
	}
}

// The tokenizer gives the ids transformers.js gave for the same
// tokenizer.json: normalization, added tokens, Viterbi ties, unknown runs,
// Metaspace and truncation to model_max_length (24 here).
func TestTokenizerMatchesTransformersJS(t *testing.T) {
	tok, err := loadTokenizer(filepath.Join("testdata", "tinytok", "tokenizer.json"), 24)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Text string  `json:"text"`
		IDs  []int64 `json:"ids"`
	}
	readJSON(t, filepath.Join("testdata", "tinytok_ids.json"), &cases)
	if len(cases) < 30 {
		t.Fatalf("%d cases", len(cases))
	}
	for _, c := range cases {
		if got := tok.encode(c.Text); !slices.Equal(got, c.IDs) {
			t.Errorf("%q: %v, want %v", c.Text, got, c.IDs)
		}
	}
}

func TestLoadRejectsWhatItDoesNotReproduce(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "tinytok", "tokenizer.json"))
	if err != nil {
		t.Fatal(err)
	}
	var j map[string]any
	if err := json.Unmarshal(b, &j); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(m map[string]any){
		"wordpiece": func(m map[string]any) { m["model"].(map[string]any)["type"] = "WordPiece" },
		"bpe":       func(m map[string]any) { m["model"].(map[string]any)["type"] = "BPE" },
		"first":     func(m map[string]any) { m["pre_tokenizer"].(map[string]any)["prepend_scheme"] = "first" },
		"nfc":       func(m map[string]any) { m["normalizer"] = map[string]any{"type": "NFC"} },
	} {
		var c map[string]any
		_ = json.Unmarshal(b, &c)
		edit(c)
		out, _ := json.Marshal(c)
		if _, err := parseTokenizer(out, 0); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	n, err := loadNet(filepath.Join("testdata", "tiny.onnx"))
	if err != nil {
		t.Fatal(err)
	}
	n.steps[len(n.steps)-1].op = "LayerNormalization"
	if _, err := n.run(t.Context(), map[string]*tensor{
		"input_ids":      {dt: dtInt64, shape: []int{1, 2}, i: []int64{0, 2}},
		"attention_mask": {dt: dtInt64, shape: []int{1, 2}, i: []int64{1, 1}},
		"token_type_ids": {dt: dtInt64, shape: []int{1, 2}, i: []int64{0, 0}},
	}); err == nil {
		t.Error("an unknown op ran")
	}
	if _, err := parseNet([]byte{0x3a, 0x05, 0x0a}); err == nil {
		t.Error("a cut model parsed")
	}
}

func TestOps(t *testing.T) {
	i64 := func(shape []int, v ...int64) *tensor { return &tensor{dt: dtInt64, shape: shape, i: v} }
	f32 := func(shape []int, v ...float32) *tensor { return &tensor{dt: dtFloat, shape: shape, f: v} }
	data := f32([]int{2, 3}, 0, 1, 2, 3, 4, 5)

	s, err := slice([]*tensor{data, i64([]int{1}, -1), i64([]int{1}, -100), i64([]int{1}, 1), i64([]int{1}, -2)})
	if err != nil || !slices.Equal(s.shape, []int{2, 2}) || !slices.Equal(s.f, []float32{2, 0, 5, 3}) {
		t.Errorf("slice back: %v %v %v", s, err, s.f)
	}
	g, err := gather(new(mem), data, i64([]int{2}, -1, 0), 1)
	if err != nil || !slices.Equal(g.shape, []int{2, 2}) || !slices.Equal(g.f, []float32{2, 0, 5, 3}) {
		t.Errorf("gather: %v %v", g, err)
	}
	r, err := reshape(data, i64([]int{2}, 0, -1), false)
	if err != nil || !slices.Equal(r.shape, []int{2, 3}) {
		t.Errorf("reshape: %v %v", r, err)
	}
	if _, err := reshape(data, i64([]int{2}, 4, -1), false); err == nil {
		t.Error("reshape 6 to 4x?")
	}
	tr, err := transpose(new(mem), data, nil)
	if err != nil || !slices.Equal(tr.f, []float32{0, 3, 1, 4, 2, 5}) {
		t.Errorf("transpose: %v %v", tr, err)
	}
	b, err := elementwise(new(mem), "Sub", f32([]int{2, 1}, 10, 20), f32([]int{3}, 1, 2, 3))
	if err != nil || !slices.Equal(b.f, []float32{9, 8, 7, 19, 18, 17}) {
		t.Errorf("broadcast: %v %v", b, err)
	}
	rm, err := reduceMean(data, []int64{-1}, false)
	if err != nil || !slices.Equal(rm.shape, []int{2}) || !slices.Equal(rm.f, []float32{1, 4}) {
		t.Errorf("reduceMean: %v %v", rm, err)
	}
	q, err := dynQuant(new(mem), f32([]int{4}, -1, 0, 0.5, 2))
	if err != nil {
		t.Fatal(err)
	}
	// scale 3/255, zero point 85; 0.5 is 42.5 steps, rounded to even
	if q[1].f[0] != float32(3.0/255) || q[2].b[0] != 85 || !slices.Equal(q[0].b, []byte{0, 85, 127, 255}) {
		t.Errorf("dynQuant: %v %v %v", q[0].b, q[1].f, q[2].b)
	}
	mi, err := matMulInteger(new(mem), &tensor{dt: dtUint8, shape: []int{1, 2}, b: []byte{3, 5}}, &tensor{dt: dtInt8, shape: []int{2, 2}, b: []byte{1, 0xff, 2, 4}},
		&tensor{dt: dtUint8, shape: []int{}, b: []byte{1}}, &tensor{dt: dtInt8, shape: []int{2}, b: []byte{0, 1}})
	// (3-1)*1 + (5-1)*2 = 10; (3-1)*(-1-1) + (5-1)*(4-1) = 8
	if err != nil || !slices.Equal(mi.n, []int32{10, 8}) {
		t.Errorf("matMulInteger: %v %v", mi, err)
	}
}

func TestPool(t *testing.T) {
	v := pool([]float32{1, 2, 3, 6}, 2, 2)
	// mean (2, 4), norm sqrt(20)
	if math.Abs(float64(v[0])-2/math.Sqrt(20)) > 1e-7 || math.Abs(float64(v[1])-4/math.Sqrt(20)) > 1e-7 {
		t.Fatal(v)
	}
}

// TestParity runs each real model Go runs against vectors transformers.js
// and onnxruntime (optimizations off) computed for the same texts. Opt-in:
// each variable names a copy of the model folder (Xenova/<model>).
func TestParity(t *testing.T) {
	for _, c := range []struct{ env, fixture string }{
		{"ALMA_EMBEDRUN_E5_DIR", "e5_fixture.json"},
		{"ALMA_EMBEDRUN_MINILM_DIR", "minilm_fixture.json"},
		{"ALMA_EMBEDRUN_PMINILM_DIR", "pminilm_fixture.json"},
	} {
		t.Run(c.env, func(t *testing.T) {
			dir := os.Getenv(c.env)
			if dir == "" {
				t.Skip(c.env + " not set")
			}
			parity(t, dir, filepath.Join("testdata", c.fixture))
		})
	}
}

func parity(t *testing.T, dir, fixture string) {
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Text string    `json:"text"`
		IDs  []int64   `json:"ids"`
		Vec  []float64 `json:"vec"`
		ORT  []float64 `json:"ort"`
	}
	readJSON(t, fixture, &cases)
	exact := 0
	defer func() {
		// Most texts land on one reference to the last digit: the same
		// computation, not an approximation of it.
		if exact*2 < len(cases) {
			t.Errorf("%d of %d texts reproduce a reference exactly", exact, len(cases))
		}
	}()
	for _, c := range cases {
		if got := m.Tokens(c.Text); !slices.Equal(got, c.IDs) {
			t.Errorf("%.40q: ids %v, want %v", c.Text, got, c.IDs)
			continue
		}
		v, err := m.Embed(c.Text)
		if err != nil {
			t.Fatal(err)
		}
		var js, rt, djs, drt float64
		for i, x := range v {
			js += float64(x) * c.Vec[i]
			rt += float64(x) * c.ORT[i]
			djs = max(djs, math.Abs(float64(x)-c.Vec[i]))
			drt = max(drt, math.Abs(float64(x)-c.ORT[i]))
		}
		t.Logf("%.30q: cos js %.6f ort %.6f, max diff js %.2g ort %.2g", c.Text, js, rt, djs, drt)
		if min(djs, drt) < 1e-6 {
			exact++
		}
		// Int8 activations are chaotic: an ulp in a LayerNorm sum flips a
		// value at a rounding tie and the change spreads. transformers.js
		// (onnxruntime-node 1.21) and onnxruntime 1.24 differ by up to
		// 0.998 on these texts for e5 and 0.989 for the paraphrase model,
		// onnxruntime with and without graph optimizations by 0.992.
		if max(js, rt) < 0.995 || min(js, rt) < 0.985 {
			t.Errorf("%.40q: cosine js %f ort %f", c.Text, js, rt)
		}
	}
}

func TestParseTensorCopiesRawBytes(t *testing.T) {
	buildProto := func(dt byte, raw []byte) []byte {
		var buf []byte
		// field 1 (dims): varint 4
		buf = append(buf, (1<<3)|0, byte(len(raw)))
		// field 2 (data_type): varint dt
		buf = append(buf, (2<<3)|0, dt)
		// field 8 (name): "w"
		buf = append(buf, (8<<3)|2, 1, 'w')
		// field 9 (raw_data): bytes
		buf = append(buf, (9<<3)|2, byte(len(raw)))
		buf = append(buf, raw...)
		return buf
	}

	// dtUint8 / dtInt8 raw slices must be copied so the full ONNX protobuf buffer can be GC'd.
	for _, dt := range []byte{dtUint8, dtInt8} {
		msg := buildProto(dt, []byte{11, 22, 33, 44})
		name, ten, err := parseTensor(msg)
		if err != nil || name != "w" {
			t.Fatalf("dt=%d: name=%q err=%v", dt, name, err)
		}
		// Mutate the backing protobuf slice in place.
		for i := len(msg) - 4; i < len(msg); i++ {
			msg[i] = 99
		}
		if !slices.Equal(ten.b, []byte{11, 22, 33, 44}) {
			t.Fatalf("dt=%d: tensor aliased input protobuf buffer: got %v", dt, ten.b)
		}
	}

	// dtBool converts directly to dtInt64 without retaining t.b.
	msg := buildProto(dtBool, []byte{0, 1, 1, 0})
	_, ten, err := parseTensor(msg)
	if err != nil {
		t.Fatal(err)
	}
	if ten.dt != dtInt64 || ten.b != nil || !slices.Equal(ten.i, []int64{0, 1, 1, 0}) {
		t.Fatalf("dtBool parsed as dt=%d b=%v i=%v", ten.dt, ten.b, ten.i)
	}
}

// tinyModel is the synthetic graph and tokenizer as one model.
func tinyModel(t *testing.T) *Model {
	t.Helper()
	n, err := loadNet(filepath.Join("testdata", "tiny.onnx"))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := loadTokenizer(filepath.Join("testdata", "tinytok", "tokenizer.json"), 24)
	if err != nil {
		t.Fatal(err)
	}
	m, err := newModel(n, tok)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// countdown is a context that ends the nth time it is asked.
type countdown struct {
	context.Context
	left int
}

func (c *countdown) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

// A run stops between two steps once its context ends, and the model runs
// the next text as if nothing had been cut short.
func TestEmbedStopsWithItsContext(t *testing.T) {
	m := tinyModel(t)
	const text = "hello world"
	want, err := m.Embed(text)
	if err != nil {
		t.Fatal(err)
	}
	steps := &countdown{Context: context.Background(), left: 1 << 30}
	if _, err := m.EmbedContext(steps, text); err != nil {
		t.Fatal(err)
	}
	asked := 1<<30 - steps.left
	if asked < 3 {
		t.Fatalf("asked %d times", asked)
	}
	for n := range asked {
		if v, err := m.EmbedContext(&countdown{Context: context.Background(), left: n}, text); !errors.Is(err, context.Canceled) || v != nil {
			t.Fatalf("ended after %d: %v %v", n, v, err)
		}
		if v, err := m.Embed(text); err != nil || !slices.Equal(v, want) {
			t.Fatalf("after one cut short at %d: %v %v", n, v, err)
		}
	}
}
