package embedrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
)

// Model is one embedding model loaded from transformers.js's cache folder
// for it (<cacheDir>/<hfId>): tokenizer.json, tokenizer_config.json and
// onnx/model_quantized.onnx, the files the worker's dtype q8 reads.
type Model struct {
	net *net
	tok *tokenizer
	out string
	tt  bool // the graph takes token_type_ids
}

// ModelFile is the graph a q8 pipeline loads, relative to the model folder.
var ModelFile = filepath.Join("onnx", "model_quantized.onnx")

// Load reads the model in dir. A model whose graph or tokenizer this
// package does not reproduce is an error, never a different embedding.
func Load(dir string) (*Model, error) {
	maxLen := 0
	if b, err := os.ReadFile(filepath.Join(dir, "tokenizer_config.json")); err == nil {
		var c struct {
			ModelMaxLength *float64 `json:"model_max_length"`
			RemoveSpace    bool     `json:"remove_space"`
			LowerAccent    bool     `json:"do_lowercase_and_remove_accent"`
		}
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, fmt.Errorf("embedrun: tokenizer_config.json: %w", err)
		}
		if c.RemoveSpace || c.LowerAccent {
			return nil, errors.New("embedrun: tokenizer preprocessing not reproduced")
		}
		if c.ModelMaxLength != nil && *c.ModelMaxLength > 0 && *c.ModelMaxLength < 1<<30 {
			maxLen = int(*c.ModelMaxLength)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	tok, err := loadTokenizer(filepath.Join(dir, "tokenizer.json"), maxLen)
	if err != nil {
		return nil, err
	}
	n, err := loadNet(filepath.Join(dir, ModelFile))
	if err != nil {
		return nil, err
	}
	return newModel(n, tok)
}

func newModel(n *net, tok *tokenizer) (*Model, error) {
	m := &Model{net: n, tok: tok}
	has := map[string]bool{}
	for _, in := range n.g.inputs {
		if _, init := n.g.inits[in]; !init {
			has[in] = true
		}
	}
	if !has["input_ids"] || !has["attention_mask"] {
		return nil, fmt.Errorf("embedrun: graph inputs %v", n.g.inputs)
	}
	m.tt = has["token_type_ids"]
	want := 2
	if m.tt {
		want = 3
	}
	if len(has) != want {
		return nil, fmt.Errorf("embedrun: graph inputs %v", n.g.inputs)
	}
	switch {
	case slices.Contains(n.g.outputs, "last_hidden_state"):
		m.out = "last_hidden_state"
	case slices.Contains(n.g.outputs, "token_embeddings"):
		m.out = "token_embeddings"
	default:
		return nil, fmt.Errorf("embedrun: graph outputs %v", n.g.outputs)
	}
	return m, nil
}

// Tokens is the input ids text is fed as.
func (m *Model) Tokens(text string) []int64 { return m.tok.encode(text) }

// Embed is extractor(text, {pooling: 'mean', normalize: true}) for one
// text: the hidden states averaged over the tokens, then L2-normalized,
// rounded to float32 where transformers.js stores them.
func (m *Model) Embed(text string) ([]float32, error) {
	return m.EmbedContext(context.Background(), text)
}

// EmbedContext is Embed, given up between two steps of the graph once ctx
// ends: a long text takes a good part of a second of every core.
func (m *Model) EmbedContext(ctx context.Context, text string) ([]float32, error) {
	ids := m.tok.encode(text)
	L := len(ids)
	ones := make([]int64, L)
	for i := range ones {
		ones[i] = 1
	}
	feeds := map[string]*tensor{
		"input_ids":      {dt: dtInt64, shape: []int{1, L}, i: ids},
		"attention_mask": {dt: dtInt64, shape: []int{1, L}, i: ones},
	}
	if m.tt {
		feeds["token_type_ids"] = &tensor{dt: dtInt64, shape: []int{1, L}, i: make([]int64, L)}
	}
	res, err := m.net.run(ctx, feeds)
	if err != nil {
		return nil, err
	}
	h := res[m.out]
	if h == nil || h.dt != dtFloat || len(h.shape) != 3 || h.shape[0] != 1 || h.shape[1] != L {
		return nil, errors.New("embedrun: unexpected hidden state")
	}
	return pool(h.f, L, h.shape[2]), nil
}

// pool is mean_pooling over an all-ones mask, then normalize(2, -1), with
// transformers.js's float32 stores: the norm is summed in a Float32Array.
func pool(h []float32, L, D int) []float32 {
	out := make([]float32, D)
	for k := range D {
		var sum float64
		for j := range L {
			sum += float64(h[j*D+k])
		}
		out[k] = float32(sum / float64(L))
	}
	var acc float32
	for _, v := range out {
		acc = float32(float64(acc) + float64(v)*float64(v))
	}
	nrm := float32(math.Sqrt(float64(acc)))
	for i, v := range out {
		out[i] = float32(float64(v) / float64(nrm))
	}
	return out
}
