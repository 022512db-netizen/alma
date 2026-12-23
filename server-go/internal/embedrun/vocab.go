package embedrun

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

// vocabJSON is a tokenizer.json's model.vocab: an object of ids (WordPiece)
// or a list of [piece, score] (Unigram), as text, or already read.
type vocabJSON struct {
	raw    []byte
	pieces []string
	scores []float64
	taken  bool // the text held vocabTaken: pieces and scores hold the list
}

// vocabTaken stands in the JSON for a list readTokJSON has read itself.
const vocabTaken = "-1"

func (v *vocabJSON) UnmarshalJSON(b []byte) error {
	if string(b) == vocabTaken {
		v.taken = true
		return nil
	}
	*v = vocabJSON{raw: bytes.Clone(b)}
	return nil
}

func (v *vocabJSON) unigram() ([]string, []float64, error) {
	if v.taken {
		return v.pieces, v.scores, nil
	}
	return unigramVocab(v.raw)
}

// readTokJSON is json.Unmarshal(b, &tokJSON{}). A multilingual vocab is a
// quarter of a million entries and nearly the whole file, which
// encoding/json walks three times and turns into two and a half million
// small values. It is read here in one pass and the rest is left to
// encoding/json; a file that is not plainly that shape goes there whole.
func readTokJSON(b []byte) (*tokJSON, error) {
	if start, ok := vocabList(b); ok {
		if pieces, scores, n, ok := plainVocab(b[start:]); ok {
			rest := make([]byte, 0, len(b)-n+len(vocabTaken))
			rest = append(rest, b[:start]...)
			rest = append(rest, vocabTaken...)
			rest = append(rest, b[start+n:]...)
			j := &tokJSON{}
			if err := json.Unmarshal(rest, j); err == nil && j.Model.Vocab.taken {
				j.Model.Vocab.pieces, j.Model.Vocab.scores = pieces, scores
				return j, nil
			}
		}
	}
	j := &tokJSON{}
	if err := json.Unmarshal(b, j); err != nil {
		return nil, err
	}
	// A file that says -1 itself has no vocab.
	j.Model.Vocab.taken = false
	return j, nil
}

// vocabList is where the list of the file's only "vocab" key begins. A
// quote inside a JSON string is escaped, so the bytes "vocab" with their
// quotes can only be a string of their own, and a colon makes it a key.
func vocabList(b []byte) (int, bool) {
	key := []byte(`"vocab"`)
	i := bytes.Index(b, key)
	if i <= 0 || b[i-1] == '\\' || bytes.Contains(b[i+len(key):], key) {
		return 0, false
	}
	i = space(b, i+len(key))
	if i >= len(b) || b[i] != ':' {
		return 0, false
	}
	i = space(b, i+1)
	return i, i < len(b) && b[i] == '['
}

func space(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\n' || b[i] == '\t' || b[i] == '\r') {
		i++
	}
	return i
}

// plainVocab reads the JSON list b begins with, [[piece, score], ...], and
// says how long it is. It takes only what encoding/json would read to the
// same values; anything else is ok false.
func plainVocab(b []byte) (pieces []string, scores []float64, n int, ok bool) {
	var text strings.Builder // every piece, end to end: one string for all
	var ends []int
	at := func(i int, c byte) (int, bool) {
		i = space(b, i)
		return i + 1, i < len(b) && b[i] == c
	}
	i, good := at(0, '[')
	if !good {
		return nil, nil, 0, false
	}
	for {
		if i, good = at(i, '['); !good {
			return nil, nil, 0, false
		}
		if i, good = at(i, '"'); !good {
			return nil, nil, 0, false
		}
		start, plain := i, true
		for ; i < len(b) && b[i] != '"'; i++ {
			switch {
			case b[i] < 0x20:
				return nil, nil, 0, false
			case b[i] == '\\':
				plain = false
				i++
			}
		}
		if i >= len(b) {
			return nil, nil, 0, false
		}
		if s := b[start:i]; !utf8.Valid(s) {
			return nil, nil, 0, false
		} else if plain {
			text.Write(s)
		} else {
			var u string
			if json.Unmarshal(b[start-1:i+1], &u) != nil {
				return nil, nil, 0, false
			}
			text.WriteString(u)
		}
		ends = append(ends, text.Len())
		if i, good = at(i+1, ','); !good {
			return nil, nil, 0, false
		}
		i = space(b, i)
		start = i
		if i = number(b, i); i < 0 {
			return nil, nil, 0, false
		}
		f, err := strconv.ParseFloat(string(b[start:i]), 64)
		if err != nil {
			return nil, nil, 0, false
		}
		scores = append(scores, f)
		if i, good = at(i, ']'); !good {
			return nil, nil, 0, false
		}
		if i = space(b, i); i < len(b) && b[i] == ',' {
			i++
			continue
		}
		if i, good = at(i, ']'); !good {
			return nil, nil, 0, false
		}
		break
	}
	all, from := text.String(), 0
	pieces = make([]string, len(ends))
	for k, end := range ends {
		pieces[k], from = all[from:end], end
	}
	return pieces, append(make([]float64, 0, len(scores)), scores...), i, true
}

// number is the end of the JSON number at i, or -1.
func number(b []byte, i int) int {
	digits := func() bool {
		from := i
		for i < len(b) && b[i] >= '0' && b[i] <= '9' {
			i++
		}
		return i > from
	}
	if i < len(b) && b[i] == '-' {
		i++
	}
	if i < len(b) && b[i] == '0' {
		i++
	} else if !digits() {
		return -1
	}
	if i < len(b) && b[i] == '.' {
		i++
		if !digits() {
			return -1
		}
	}
	if i < len(b) && (b[i] == 'e' || b[i] == 'E') {
		i++
		if i < len(b) && (b[i] == '+' || b[i] == '-') {
			i++
		}
		if !digits() {
			return -1
		}
	}
	return i
}
