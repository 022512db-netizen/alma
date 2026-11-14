//go:build contract

package contract

import (
	"strings"
	"testing"
)

// B78: the handoff routes' exact answers, now checked in Go, for every
// body rule of handoffQuestionEndpoint.ts and handoffApprovalEndpoint.ts:
// the size caps on the re-stringified body, the action sets, answers and
// reasons, null where undefined is meant, a request nobody waits on.
// Node, Go, go-proxy and TURNS share one golden.
func TestCtHandoffB78(t *testing.T) {
	c := newClient(t)
	const qp, ap = "/api/handoff/user-questions", "/api/handoff/tool-approvals"
	if !pbHandoffMounted(t, c, qp) {
		return
	}
	var lines []string
	step := func(label string, res *ctResp) {
		t.Helper()
		lines = append(lines, label+" -> "+itoa(res.Status)+" "+res.Header.Get("Content-Type")+" "+string(res.Body))
	}
	// Bodies go out byte for byte, as JSON.
	jc := newClient(t)
	jc.hdr.Set("Content-Type", "application/json")
	raw := func(p, b string) *ctResp { return jc.do("POST", p, []byte(b)) }
	step("q get", c.get(qp))
	step("a get", c.get(ap))
	for _, b := range []string{
		`{}`, `{"requestId":1,"response":{"action":"cancel"}}`, `{"requestId":"x","response":"accept"}`,
		`{"requestId":"x","response":null}`, `{"requestId":"x","response":{"action":"maybe"}}`,
		`{"requestId":"x","response":{"action":"accept"}}`, `{"requestId":"x","response":{"action":"accept","answers":{}}}`,
		`{"requestId":"x","response":{"action":"accept","answers":[{"selected":"a"}]}}`,
		`{"requestId":"x","response":{"action":"accept","answers":[null]}}`,
		`{"requestId":"x","response":{"action":"accept","answers":[{"selected":[1]}]}}`,
		`{"requestId":"x","response":{"action":"accept","answers":[{"selected":[],"custom":null}]}}`,
		`{"requestId":"x","response":{"action":"decline","answers":null}}`,
		`{"requestId":"ct-b78-q","response":{"action":"accept","answers":[{"selected":["a"],"custom":"c","extra":1}]}}`,
		`{"requestId":"ct-b78-q","response":{"action":"decline"}}`,
		`{"requestId":"x","response":{"action":"cancel","pad":"` + strings.Repeat("a", 65_400) + `"}}`,
		`{"requestId":"x","response":{"action":"cancel","pad":"` + strings.Repeat("a", 65_600) + `"}}`,
		`{"requestId" : "ct-b78-q" , "response" : {"action" : "cancel", "pad" : "` + strings.Repeat("a", 65_400) + `"}   }` + strings.Repeat(" ", 300),
	} {
		label := b
		if len(label) > 120 {
			label = label[:60] + "…(" + itoa(len(b)) + ")"
		}
		step("q "+label, raw(qp, b))
	}
	for _, b := range []string{
		`{}`, `{"requestId":"x"}`, `{"requestId":"x","response":[]}`,
		`{"requestId":"x","response":{"action":"approve"}}`, `{"requestId":"x","response":{"action":3}}`,
		`{"requestId":"x","response":{"action":"deny_with_reason","reason":3}}`,
		`{"requestId":"x","response":{"action":"deny","reason":null}}`,
		`{"requestId":"ct-b78-a","response":{"action":"deny_with_reason","reason":"no","x":1}}`,
		`{"requestId":"ct-b78-a","response":{"action":"allow_always"}}`,
		`{"requestId":"x","response":{"action":"deny","pad":"` + strings.Repeat("a", 16_300) + `"}}`,
		`{"requestId":"x","response":{"action":"deny","pad":"` + strings.Repeat("a", 16_400) + `"}}`,
	} {
		label := b
		if len(label) > 120 {
			label = label[:60] + "…(" + itoa(len(b)) + ")"
		}
		step("a "+label, raw(ap, b))
	}
	step("q no body", c.do("POST", qp, []byte{}))
	step("a no body", jc.do("POST", ap, []byte{}))
	goldenCompare(t, "handoff_b78.golden", lines)
}
