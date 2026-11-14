package discord

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"sync"
)

// The content type @discordjs/rest gives a file part it has no type for:
// magic-bytes.js 1.13.0's filetypeinfo(data)[0].mime, through
// OverwrittenMimeTypes, else application/octet-stream. magic-tree.json is
// magic-bytes' pattern tree as createTree() builds it (each node's matches
// kept as their mime, or null), dumped from the package.

//go:embed magic-tree.json
var magicTreeJSON []byte

type magicNode struct {
	M []*string             `json:"m"`
	B map[string]*magicNode `json:"b"`
	// has is whether the node had a matches array (an empty one still
	// replaces the guess).
	has bool
}

func (n *magicNode) UnmarshalJSON(b []byte) error {
	type raw magicNode
	var r struct {
		raw
		M *[]*string `json:"m"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	*n = magicNode(r.raw)
	if r.M != nil {
		n.M, n.has = *r.M, true
	}
	return nil
}

type magicTree struct {
	Offset   [][2]json.RawMessage `json:"offset"`
	NoOffset *magicNode           `json:"noOffset"`
	offsets  []magicOffset
}

type magicOffset struct {
	at   int
	node *magicNode
}

var (
	magicOnce sync.Once
	magic     magicTree
)

func loadMagic() *magicTree {
	magicOnce.Do(func() {
		if err := json.Unmarshal(magicTreeJSON, &magic); err != nil {
			panic("discord: magic-tree.json: " + err.Error())
		}
		for _, kv := range magic.Offset {
			var k string
			var n magicNode
			if json.Unmarshal(kv[0], &k) != nil || json.Unmarshal(kv[1], &n) != nil {
				panic("discord: magic-tree.json: bad offset")
			}
			at, err := strconv.ParseInt(k, 0, 64) // new Number("0x04")
			if err != nil {
				panic("discord: magic-tree.json: bad offset " + k)
			}
			magic.offsets = append(magic.offsets, magicOffset{int(at), &n})
		}
	})
	return &magic
}

// filetypeMatches is filetypeinfo(bytes) as the mimes of its matches.
func filetypeMatches(data []byte) []*string {
	t := loadMagic()
	for _, o := range t.offsets {
		if o.at >= len(data) {
			continue
		}
		if g := walkMagic(o.at, data, o.node); len(g) > 0 {
			return g
		}
	}
	if t.NoOffset == nil {
		return nil
	}
	return walkMagic(0, data, t.NoOffset)
}

func magicHex(data []byte, i int) string {
	if i < 0 || i >= len(data) {
		return "0xnan" // toHex(undefined)
	}
	const digits = "0123456789abcdef"
	b := data[i]
	return "0x" + string([]byte{digits[b>>4], digits[b&15]})
}

func walkMagic(i int, data []byte, step *magicNode) []*string {
	var guess []*string
	for {
		cur := magicHex(data, i)
		if q := step.B["?"]; q != nil && step.B[cur] == nil {
			step = q
		} else {
			step = step.B[cur]
		}
		if step == nil {
			return guess
		}
		if step.has {
			guess = append([]*string{}, step.M...)
		}
		i++
	}
}

// overwrittenMimeTypes is @discordjs/rest's OverwrittenMimeTypes.
var overwrittenMimeTypes = map[string]string{"image/apng": "image/png"}

// fileContentType is the type @discordjs/rest gives a file part; undici
// writes an empty one as application/octet-stream.
func fileContentType(data []byte) string {
	g := filetypeMatches(data)
	if len(g) == 0 || g[0] == nil || *g[0] == "" {
		return "application/octet-stream"
	}
	if v, ok := overwrittenMimeTypes[*g[0]]; ok {
		return v
	}
	return *g[0]
}
