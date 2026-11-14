//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// The team GET routes the Go server answers from Node's team state
// (internal/team): the key order of the composed status, which the
// field-by-field checks elsewhere do not see.

// ctTopKeys returns the keys of the object at path (nested object keys)
// in the order the raw JSON has them.
func ctTopKeys(t *testing.T, raw []byte, path ...string) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	for depth := 0; ; depth++ {
		if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
			t.Fatalf("not an object at %v: %v %v", path[:depth], tok, err)
		}
		var keys []string
		descended := false
		for dec.More() {
			tok, err := dec.Token()
			if err != nil {
				t.Fatal(err)
			}
			k := tok.(string)
			if depth < len(path) && k == path[depth] {
				descended = true
				break
			}
			keys = append(keys, k)
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				t.Fatal(err)
			}
		}
		if depth == len(path) {
			return keys
		}
		if !descended {
			t.Fatalf("no %q in %s", path[depth], raw)
		}
	}
}

func TestCtTeamStatusOrder(t *testing.T) {
	c := newClient(t)
	// route: GET /api/team/status
	r := c.get("/api/team/status").Want(200)
	if got := strings.Join(ctTopKeys(t, r.Body), ","); got != "mode,host,client,me" {
		t.Fatalf("status keys %s", got)
	}
	// { ...hostSettings, ...hostStatus, port, lanAddresses, relay }: relay keeps
	// the settings' place, lanAddresses comes after hostStatus.
	host := ctTopKeys(t, r.Body, "host")
	idx := map[string]int{}
	for i, k := range host {
		idx[k] = i
	}
	for _, k := range []string{"enabled", "port", "name", "relay", "running", "connectedMembers", "lanAddresses"} {
		if _, ok := idx[k]; !ok {
			t.Fatalf("host keys %v: no %s", host, k)
		}
	}
	if !(idx["enabled"] < idx["port"] && idx["relay"] < idx["running"] && idx["connectedMembers"] < idx["lanAddresses"] && host[len(host)-1] == "lanAddresses") {
		t.Fatalf("host key order %v", host)
	}

	// route: GET /api/team/drafts
	d := c.get("/api/team/drafts").Want(200)
	if got := strings.Join(ctTopKeys(t, d.Body), ","); got != "draft" {
		t.Fatalf("drafts: %s", d.Body)
	}
	// route: GET /api/team/host/members
	assertShape(t, "host members", c.get("/api/team/host/members").Want(200).Obj(), obj{"members": "array"})
	// route: GET /api/team/host/invites
	assertShape(t, "host invites", c.get("/api/team/host/invites").Want(200).Obj(), obj{"invites": "array"})
}
