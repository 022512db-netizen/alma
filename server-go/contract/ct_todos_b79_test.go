//go:build contract

package contract

import (
	"regexp"
	"testing"
)

// B79: POST /api/todos and GET ?threadId= byte for byte, now built in Go:
// the fields kept from each item (primitives and arrays keep none), the
// thread's list read back, the queries querystring reads. The one
// timestamp is masked. Node, Go, go-proxy and TURNS share one golden.
func TestCtTodosB79(t *testing.T) {
	c := newClient(t)
	jc := newClient(t)
	jc.hdr.Set("Content-Type", "application/json")
	stamp := regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z`)
	var lines []string
	step := func(label string, res *ctResp) {
		t.Helper()
		lines = append(lines, label+" -> "+itoa(res.Status)+" "+res.Header.Get("Content-Type")+" "+stamp.ReplaceAllString(string(res.Body), "<ts>"))
	}
	tid := "ct-b79-thread"
	for _, b := range []string{
		`{}`, `{"todos":"nope"}`, `{"todos":null}`, `{"todos":{}}`,
		`{"threadId":"` + tid + `","todos":[{"status":"in_progress","extra":1,"content":"a","activeForm":"A"},5,"s",[],true,{"content":{"x":[1]},"activeForm":null}]}`,
		`{"todos":[{"content":"orphan","status":"pending"}]}`,
		`{"todos":[],"threadId":""}`,
		`{"todos":[],"threadId":null}`,
		`{"todos" : [ {"content" : "spaced"} ] , "threadId" : "ct-b79-other"}`,
	} {
		step("post "+b, jc.do("POST", "/api/todos", []byte(b)))
	}
	for _, q := range []string{"", "?threadId=" + tid, "?threadId=ct-b79-other", "?threadId=ct-b79-%6Fther", "?threadId=", "?threadId=" + tid + "&threadId=" + tid, "?x=1", "?threadId=ct-b79-none"} {
		step("get "+q, c.get("/api/todos"+q))
	}
	// Emptying the thread leaves an empty list behind.
	step("post clear", jc.do("POST", "/api/todos", []byte(`{"threadId":"`+tid+`","todos":[]}`)))
	step("get cleared", c.get("/api/todos?threadId="+tid))
	goldenCompare(t, "todos_b79.golden", lines)
}
