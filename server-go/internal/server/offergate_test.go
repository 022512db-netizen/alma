package server

import "testing"

func TestOfferGateBothSkills(t *testing.T) {
	for _, name := range []string{"herdr", "board", "Board"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ALMA_NODE_GEN_OFFER_GATE", "")
			t.Setenv("ALMA_NODE_GEN_OWNER", "")
			t.Setenv("ALMA_NODE_GEN_REGISTRY", "")
			if !offerGated[lower(name)] {
				t.Fatalf("%s has no offer gate", name)
			}
			up := func() (bool, string) { return true, "online" }
			down := func() (bool, string) { return false, "offline" }
			// Node idle: Go decides.
			if got, why := offerGate("th", name, false, false, up); !got || why != "" {
				t.Fatalf("no Node body, herdr up: %v %q", got, why)
			}
			if got, why := offerGate("th", name, false, true, down); got || why != "" {
				t.Fatalf("no Node body, herdr down: %v %q", got, why)
			}
			// Node's body there: its answer stays the one used, agree or not.
			if got, _ := offerGate("th", name, true, false, up); got {
				t.Fatalf("Node says not offered, Go says up: got offered")
			}
			if got, _ := offerGate("th", name, true, true, down); !got {
				t.Fatalf("Node says offered, Go says down: got not offered")
			}
			// Kill switch: Node's alone; no Node body is not built in Go.
			t.Setenv("ALMA_NODE_GEN_OFFER_GATE", "1")
			if _, why := offerGate("th", name, false, false, up); why == "" {
				t.Fatalf("kill switch with no Node body built in Go")
			}
			if got, why := offerGate("th", name, true, true, down); !got || why != "" {
				t.Fatalf("kill switch, Node offered: %v %q", got, why)
			}
		})
	}
	for _, name := range []string{"image-gen", "personal-agent", "references"} {
		if offerGated[name] {
			t.Fatalf("%s has an offer gate", name)
		}
	}
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
