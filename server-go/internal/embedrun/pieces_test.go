package embedrun

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// piecesRef is the segmentation as transformers.js writes it: the whole
// lattice first, then the best path through it. pieces must agree, ties
// included.
func piecesRef(t *tokenizer, s string) []string {
	type node struct {
		id, pos, n int
		score      float64
		prev       int
		back       float64
	}
	chars := []rune(s)
	L := len(chars)
	nodes := []node{{id: -1, prev: -1}, {id: -1, pos: L, prev: -1}}
	begin, end := make([][]int, L+1), make([][]int, L+1)
	begin[L] = append(begin[L], 1)
	end[0] = append(end[0], 0)
	insert := func(pos, n int, score float64, id int) {
		nodes = append(nodes, node{id: id, pos: pos, n: n, score: score, prev: -1})
		k := len(nodes) - 1
		begin[pos] = append(begin[pos], k)
		end[pos+n] = append(end[pos+n], k)
	}
	for pos := range L {
		single := false
		for n := 1; n <= t.maxPiece && pos+n <= L; n++ {
			piece := string(chars[pos : pos+n])
			if _, ok := t.ids[piece]; !ok || t.outside[piece] {
				continue
			}
			id := t.id(piece)
			insert(pos, n, t.score(id), id)
			single = single || n == 1
		}
		if !single {
			insert(pos, 1, t.scores[t.unkID], t.unkID)
		}
	}
	for pos := 0; pos <= L; pos++ {
		for _, r := range begin[pos] {
			best, bestScore := -1, 0.0
			for _, l := range end[pos] {
				if sc := nodes[l].back + nodes[r].score; best < 0 || sc > bestScore {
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
	slices.Reverse(out)
	return out
}

func TestPiecesMatchTheLattice(t *testing.T) {
	dirs := []string{filepath.Join("testdata", "tinytok")}
	for _, env := range []string{"ALMA_EMBEDRUN_E5_DIR", "ALMA_EMBEDRUN_PMINILM_DIR"} {
		if d := os.Getenv(env); d != "" {
			dirs = append(dirs, d)
		}
	}
	words := strings.Fields("the release plan 今天 的 会议 讨论 了 発表 計画 を 確認 する build-server slow() again… \xff\xfe a aa aaa aaaa ▁ ▁▁ é e\u0301 🙂 👨‍👩‍👧 한국어 ничего internationalization <unk> </s> 0123456789 ———— ........")
	for _, dir := range dirs {
		tok, err := loadTokenizer(filepath.Join(dir, "tokenizer.json"), 0)
		if err != nil {
			t.Fatal(err)
		}
		var vocab []string
		for s := range tok.ids {
			if vocab = append(vocab, s); len(vocab) == 5000 {
				break
			}
		}
		r := rand.New(rand.NewPCG(11, 12))
		for i := range 400 {
			var b strings.Builder
			for range r.IntN(30) {
				switch r.IntN(4) {
				case 0:
					b.WriteString(vocab[r.IntN(len(vocab))])
				case 1:
					b.WriteString("▁")
				default:
					b.WriteString(words[r.IntN(len(words))])
				}
			}
			s := b.String()
			if got, want := tok.pieces(s), piecesRef(tok, s); !slices.Equal(got, want) {
				t.Fatalf("%s %d: %q\n got %q\nwant %q", dir, i, s, got, want)
			}
		}
	}
}
