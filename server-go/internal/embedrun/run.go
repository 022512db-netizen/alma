package embedrun

import (
	"fmt"
	"os"
)

// net is a loaded graph ready to run: Constant nodes folded into values,
// and, for each value a node makes, the last node that reads it.
type net struct {
	g       *graph
	consts  map[string]*tensor
	steps   []*node
	lastUse map[string]int
}

func loadNet(path string) (*net, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseNet(b)
}

func parseNet(b []byte) (*net, error) {
	g, err := parseModel(b)
	if err != nil {
		return nil, err
	}
	n := &net{g: g, consts: map[string]*tensor{}, lastUse: map[string]int{}}
	for _, nd := range g.nodes {
		if nd.op == "Constant" {
			a := nd.attrs["value"]
			if a == nil || a.t == nil || len(nd.out) != 1 {
				return nil, fmt.Errorf("embedrun: Constant without a tensor value")
			}
			n.consts[nd.out[0]] = a.t
			continue
		}
		n.steps = append(n.steps, nd)
	}
	for i, nd := range n.steps {
		for _, in := range nd.in {
			n.lastUse[in] = i
		}
	}
	for _, o := range g.outputs {
		n.lastUse[o] = len(n.steps)
	}
	return n, nil
}

// run evaluates the graph on feeds and returns its outputs.
func (n *net) run(feeds map[string]*tensor) (map[string]*tensor, error) {
	vals := make(map[string]*tensor, len(feeds)+64)
	for k, v := range feeds {
		vals[k] = v
	}
	get := func(name string) (*tensor, bool) {
		if name == "" {
			return nil, true
		}
		if v, ok := vals[name]; ok {
			return v, true
		}
		if v, ok := n.consts[name]; ok {
			return v, true
		}
		v, ok := n.g.inits[name]
		return v, ok
	}
	for i, nd := range n.steps {
		in := make([]*tensor, len(nd.in))
		for j, name := range nd.in {
			v, ok := get(name)
			if !ok {
				return nil, fmt.Errorf("embedrun: %s reads %q before it is made", nd.op, name)
			}
			in[j] = v
		}
		out, err := exec(nd, in)
		if err != nil {
			return nil, err
		}
		for j, name := range nd.out {
			if j < len(out) && name != "" {
				vals[name] = out[j]
			}
		}
		for _, name := range nd.in {
			if n.lastUse[name] == i {
				delete(vals, name)
			}
		}
	}
	res := map[string]*tensor{}
	for _, o := range n.g.outputs {
		v, ok := vals[o]
		if !ok {
			return nil, fmt.Errorf("embedrun: output %q not made", o)
		}
		res[o] = v
	}
	return res, nil
}
