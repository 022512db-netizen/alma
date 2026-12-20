package embedrun

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// tokenizer is a tokenizer.json as transformers.js runs it: added tokens
// split out first, then per section a normalizer, a pre-tokenizer and the
// model, and the template's special tokens around the ids. Two families are
// reproduced: SentencePiece Unigram (the XLM-RoBERTa family: multilingual-e5,
// paraphrase-multilingual-MiniLM) with the nmt_nfkc normalizer and
// Metaspace, and BERT WordPiece (all-MiniLM-L6-v2, wordpiece.go).
type tokenizer struct {
	ids        map[string]int // tokens_to_ids, added tokens included
	scores     []float64
	outside    map[string]bool // added tokens that are not vocab pieces
	maxPiece   int             // longest vocab piece, in code points
	unkID      int
	added      []string
	addedSet   map[string]bool
	collapse   *regexp.Regexp // the Replace normalizer, nil if none
	collapseTo string
	prefix     bool // Metaspace prepends the replacement char
	repl       string
	bos, eos   int
	maxLen     int
	wsSplit    bool // WhitespaceSplit runs before Metaspace
	lstrip     map[string]bool
	rstrip     map[string]bool
	wp         *wordPiece // the WordPiece model; nil for Unigram
}

type tokJSON struct {
	AddedTokens []struct {
		ID      int    `json:"id"`
		Content string `json:"content"`
		Lstrip  bool   `json:"lstrip"`
		Rstrip  bool   `json:"rstrip"`
	} `json:"added_tokens"`
	Normalizer *struct {
		Type        string `json:"type"`
		Normalizers []struct {
			Type    string `json:"type"`
			Pattern struct {
				Regex  *string `json:"Regex"`
				String *string `json:"String"`
			} `json:"pattern"`
			Content string `json:"content"`
		} `json:"normalizers"`
		CleanText    bool  `json:"clean_text"`
		Chinese      bool  `json:"handle_chinese_chars"`
		StripAccents *bool `json:"strip_accents"`
		Lowercase    bool  `json:"lowercase"`
	} `json:"normalizer"`
	PreTokenizer *struct {
		preTokJSON
		PreTokenizers []preTokJSON `json:"pretokenizers"`
	} `json:"pre_tokenizer"`
	PostProcessor *struct {
		Type   string `json:"type"`
		Single []struct {
			SpecialToken *struct {
				ID string `json:"id"`
			} `json:"SpecialToken"`
			Sequence *struct {
				ID string `json:"id"`
			} `json:"Sequence"`
		} `json:"single"`
	} `json:"post_processor"`
	Model struct {
		Type     string          `json:"type"`
		UnkID    *int            `json:"unk_id"`
		Vocab    json.RawMessage `json:"vocab"`
		UnkToken *string         `json:"unk_token"`
		Prefix   *string         `json:"continuing_subword_prefix"`
		MaxChars *float64        `json:"max_input_chars_per_word"`
	} `json:"model"`
}

type preTokJSON struct {
	Type          string  `json:"type"`
	Replacement   string  `json:"replacement"`
	PrependScheme *string `json:"prepend_scheme"`
}

func loadTokenizer(path string, maxLen int) (*tokenizer, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseTokenizer(b, maxLen)
}

// parseTokenizer accepts only the shapes it reproduces: anything else (a
// BPE model, another normalizer or pre-tokenizer) is an error, so a model
// it would tokenize differently is never run.
func parseTokenizer(b []byte, maxLen int) (*tokenizer, error) {
	var j tokJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, err
	}
	t := &tokenizer{ids: map[string]int{}, addedSet: map[string]bool{}, lstrip: map[string]bool{}, rstrip: map[string]bool{}, maxLen: maxLen}
	var err error
	switch j.Model.Type {
	case "Unigram":
		err = t.parseUnigram(&j)
	case "WordPiece":
		err = t.parseWordPiece(&j)
	default:
		err = fmt.Errorf("embedrun: tokenizer model %q", j.Model.Type)
	}
	if err != nil {
		return nil, err
	}
	// tokens_to_ids then takes the added tokens' ids; added_tokens_map
	// keeps the last of a repeated content.
	for _, a := range j.AddedTokens {
		if _, ok := t.ids[a.Content]; !ok && t.wp == nil {
			if t.outside == nil {
				t.outside = map[string]bool{}
			}
			t.outside[a.Content] = true
		}
		t.ids[a.Content] = a.ID
		t.lstrip[a.Content], t.rstrip[a.Content] = a.Lstrip, a.Rstrip
		if a.Content != "" && !t.addedSet[a.Content] {
			t.added = append(t.added, a.Content)
			t.addedSet[a.Content] = true
		}
	}
	pp := j.PostProcessor
	if pp == nil || pp.Type != "TemplateProcessing" || len(pp.Single) != 3 || pp.Single[0].SpecialToken == nil || pp.Single[1].Sequence == nil || pp.Single[2].SpecialToken == nil {
		return nil, fmt.Errorf("embedrun: tokenizer post-processor")
	}
	t.bos, t.eos = t.id(pp.Single[0].SpecialToken.ID), t.id(pp.Single[2].SpecialToken.ID)
	return t, nil
}

func (t *tokenizer) parseUnigram(j *tokJSON) error {
	if j.Model.UnkID == nil {
		return fmt.Errorf("embedrun: tokenizer model %q", j.Model.Type)
	}
	vocab, scores, err := unigramVocab(j.Model.Vocab)
	if err != nil {
		return err
	}
	t.unkID, t.scores = *j.Model.UnkID, scores
	t.ids = make(map[string]int, len(vocab)+8)
	for i, s := range vocab {
		t.ids[s] = i
		t.maxPiece = max(t.maxPiece, utf8.RuneCountInString(s))
	}
	if t.unkID < 0 || t.unkID >= len(vocab) || len(vocab) == 0 {
		return fmt.Errorf("embedrun: unk_id %d", t.unkID)
	}
	lo := math.Inf(1)
	for _, s := range t.scores {
		lo = min(lo, s)
	}
	t.scores[t.unkID] = lo - 10
	// The normalizer is Precompiled alone or followed by the Replace that
	// collapses spaces.
	n := j.Normalizer
	switch {
	case n != nil && n.Type == "Precompiled":
	case n != nil && n.Type == "Sequence" && len(n.Normalizers) > 0 && n.Normalizers[0].Type == "Precompiled":
		for _, x := range n.Normalizers[1:] {
			if x.Type != "Replace" || x.Pattern.Regex == nil || *x.Pattern.Regex != " {2,}" || t.collapse != nil {
				return fmt.Errorf("embedrun: tokenizer normalizer %s", x.Type)
			}
			t.collapse, t.collapseTo = regexp.MustCompile(` {2,}`), x.Content
		}
	default:
		return fmt.Errorf("embedrun: tokenizer normalizer")
	}
	// The pre-tokenizer is Metaspace, alone or after WhitespaceSplit.
	if j.PreTokenizer == nil {
		return fmt.Errorf("embedrun: tokenizer pre-tokenizer")
	}
	p := j.PreTokenizer.preTokJSON
	if p.Type == "Sequence" {
		seq := j.PreTokenizer.PreTokenizers
		if len(seq) != 2 || seq[0].Type != "WhitespaceSplit" {
			return fmt.Errorf("embedrun: tokenizer pre-tokenizer")
		}
		t.wsSplit, p = true, seq[1]
	}
	if p.Type != "Metaspace" || p.Replacement == "" {
		return fmt.Errorf("embedrun: tokenizer pre-tokenizer")
	}
	t.repl = p.Replacement
	switch {
	case p.PrependScheme == nil || *p.PrependScheme == "always":
		t.prefix = true
	case *p.PrependScheme == "never":
	default:
		// "first" prepends on the first section only; not reproduced.
		return fmt.Errorf("embedrun: prepend_scheme %q", *p.PrependScheme)
	}
	return nil
}

// unigramVocab reads a Unigram model's vocab, [[piece, score], ...], token
// by token: a quarter of a million entries decoded one by one into []any
// made most of a model load's garbage.
func unigramVocab(raw []byte) ([]string, []float64, error) {
	bad := errors.New("embedrun: tokenizer model \"Unigram\"")
	d := json.NewDecoder(bytes.NewReader(raw))
	delim := func(want json.Delim) bool {
		tok, err := d.Token()
		return err == nil && tok == want
	}
	if !delim('[') {
		return nil, nil, bad
	}
	var vocab []string
	var scores []float64
	for i := 0; d.More(); i++ {
		if !delim('[') {
			return nil, nil, fmt.Errorf("embedrun: vocab entry %d", i)
		}
		a, err1 := d.Token()
		b, err2 := d.Token()
		s, ok1 := a.(string)
		f, ok2 := b.(float64)
		if err1 != nil || err2 != nil || !ok1 || !ok2 || !delim(']') {
			return nil, nil, fmt.Errorf("embedrun: vocab entry %d", i)
		}
		vocab, scores = append(vocab, s), append(scores, f)
	}
	if !delim(']') {
		return nil, nil, bad
	}
	return slices.Clip(vocab), slices.Clip(scores), nil
}

// inVocab says whether piece is one of the vocab's pieces: a key of ids
// not set apart as an added token from outside the vocab.
func (t *tokenizer) inVocab(piece string) bool {
	_, ok := t.ids[piece]
	return ok && !t.outside[piece]
}

func (t *tokenizer) id(piece string) int {
	if id, ok := t.ids[piece]; ok {
		return id
	}
	return t.unkID
}

func (t *tokenizer) score(id int) float64 {
	if id < 0 || id >= len(t.scores) {
		return math.NaN()
	}
	return t.scores[id]
}

// sections is text cut at the added tokens, with the whitespace next to an
// added token that strips trimmed away (_encode_text).
func (t *tokenizer) sections(text string) []string {
	secs := t.split(text)
	for i := range secs {
		if !t.addedSet[secs[i]] {
			continue
		}
		if t.lstrip[secs[i]] && i > 0 {
			secs[i-1] = strings.TrimRightFunc(secs[i-1], jsSpace)
		}
		if t.rstrip[secs[i]] && i < len(secs)-1 {
			secs[i+1] = strings.TrimLeftFunc(secs[i+1], jsSpace)
		}
	}
	return secs
}

// split cuts the added tokens out of text, the longest match at each
// position (DictionarySplitter).
func (t *tokenizer) split(text string) []string {
	var out []string
	start := 0
	for i := 0; i < len(text); {
		match := ""
		for _, a := range t.added {
			if len(a) > len(match) && strings.HasPrefix(text[i:], a) {
				match = a
			}
		}
		if match == "" {
			i++
			continue
		}
		if i > start {
			out = append(out, text[start:i])
		}
		out = append(out, match)
		i += len(match)
		start = i
	}
	if start < len(text) {
		out = append(out, text[start:])
	}
	return out
}

var (
	ctlDrop  = regexp.MustCompile(`[\x{1}-\x{8}\x{B}\x{E}-\x{1F}\x{7F}\x{8F}\x{9F}]`)
	ctlSpace = regexp.MustCompile(`[\x{9}\x{A}\x{C}\x{D}\x{A0}\x{1680}\x{2000}-\x{200F}\x{2028}\x{2029}\x{202F}\x{205F}\x{2581}\x{3000}\x{FEFF}\x{FFFD}]`)
)

// fullTilde stays as it is: sentencepiece does not fold it to ~.
const fullTilde = rune(0xFF5E)

// normalize is the Precompiled (nmt_nfkc) normalizer as transformers.js
// applies it, then the Replace that collapses runs of spaces.
func (t *tokenizer) normalize(s string) string {
	s = ctlDrop.ReplaceAllString(s, "")
	s = ctlSpace.ReplaceAllString(s, " ")
	if strings.Contains(s, "～") {
		parts := strings.Split(s, "～")
		for i, p := range parts {
			parts[i] = norm.NFKC.String(p)
		}
		s = strings.Join(parts, "～")
	} else {
		s = norm.NFKC.String(s)
	}
	if t.collapse != nil {
		s = t.collapse.ReplaceAllLiteralString(s, t.collapseTo)
	}
	return s
}

type latNode struct {
	id, pos, n int
	score      float64
	prev       int // index into the lattice, -1 for none
	back       float64
}

// pieces is the Viterbi segmentation of one pre-tokenized section.
func (t *tokenizer) pieces(s string) []string {
	chars := []rune(s)
	L := len(chars)
	nodes := []latNode{{id: -1, prev: -1}, {id: -1, pos: L, prev: -1}}
	begin := make([][]int, L+1)
	end := make([][]int, L+1)
	begin[L] = append(begin[L], 1)
	end[0] = append(end[0], 0)
	insert := func(pos, n int, score float64, id int) {
		nodes = append(nodes, latNode{id: id, pos: pos, n: n, score: score, prev: -1})
		k := len(nodes) - 1
		begin[pos] = append(begin[pos], k)
		end[pos+n] = append(end[pos+n], k)
	}
	for pos := range L {
		single := false
		for n := 1; n <= t.maxPiece && pos+n <= L; n++ {
			piece := string(chars[pos : pos+n])
			if !t.inVocab(piece) {
				continue
			}
			id := t.id(piece)
			insert(pos, n, t.score(id), id)
			if n == 1 {
				single = true
			}
		}
		if !single {
			insert(pos, 1, t.scores[t.unkID], t.unkID)
		}
	}
	for pos := 0; pos <= L; pos++ {
		if len(begin[pos]) == 0 {
			return nil
		}
		for _, r := range begin[pos] {
			best, bestScore := -1, 0.0
			for _, l := range end[pos] {
				sc := nodes[l].back + nodes[r].score
				if best < 0 || sc > bestScore {
					best, bestScore = l, sc
				}
			}
			if best < 0 {
				return nil
			}
			nodes[r].prev, nodes[r].back = best, bestScore
		}
	}
	var out []string
	for k := nodes[1].prev; k >= 0 && nodes[k].prev >= 0; k = nodes[k].prev {
		out = append(out, string(chars[nodes[k].pos:nodes[k].pos+nodes[k].n]))
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// fuseUnk joins runs of unknown pieces into one (fuse_unk).
func (t *tokenizer) fuseUnk(arr []string) []string {
	known := func(p string) bool { return t.id(p) != t.unkID }
	var fused []string
	for i := 0; i < len(arr); {
		fused = append(fused, arr[i])
		if known(arr[i]) {
			i++
			continue
		}
		for i++; i < len(arr) && !known(arr[i]); i++ {
			last := fused[len(fused)-1]
			if id, ok := t.ids[last]; !ok || id != t.unkID {
				fused[len(fused)-1] = last + arr[i]
			}
		}
	}
	return fused
}

// metaspace is the Metaspace pre-tokenizer on one piece.
func (t *tokenizer) metaspace(x string) string {
	x = strings.ReplaceAll(x, " ", t.repl)
	if t.prefix && !strings.HasPrefix(x, t.repl) {
		x = t.repl + x
	}
	return x
}

// unigramTokens is one normalized section through the pre-tokenizer and
// the Unigram model: the pieces of every word, unknown runs fused across
// the section.
func (t *tokenizer) unigramTokens(x string) []string {
	words := []string{x}
	if t.wsSplit {
		words = strings.FieldsFunc(x, jsSpace)
	}
	var out []string
	for _, w := range words {
		out = append(out, t.pieces(t.metaspace(w))...)
	}
	return t.fuseUnk(out)
}

// encode is the input ids the feature-extraction pipeline feeds the model
// for one text: the template's tokens around the section tokens, cut to
// maxLen.
func (t *tokenizer) encode(text string) []int64 {
	ids := []int64{int64(t.bos)}
	for _, sec := range t.sections(text) {
		if sec == "" {
			continue
		}
		if t.addedSet[sec] {
			ids = append(ids, int64(t.id(sec)))
			continue
		}
		var toks []string
		if t.wp != nil {
			x := t.wp.normalize(sec)
			if x == "" {
				continue
			}
			toks = t.wp.tokens(bertWords(x), t.ids)
		} else {
			x := t.normalize(sec)
			if x == "" {
				continue
			}
			toks = t.unigramTokens(x)
		}
		for _, p := range toks {
			ids = append(ids, int64(t.id(p)))
		}
	}
	ids = append(ids, int64(t.eos))
	if t.maxLen > 0 && len(ids) > t.maxLen {
		ids = ids[:t.maxLen]
	}
	return ids
}
