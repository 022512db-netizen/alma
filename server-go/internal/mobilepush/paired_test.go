package mobilepush

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// mobile-push.test.ts "lists legacy duplicates once, newest first": the
// duplicate group keeps its newest row; rows sort newest first.
func TestPairedPhones(t *testing.T) {
	db := routetest.DB(t, schema)
	seed(t, db, "tokA", nil, "iPhone", "2026-09-01T00:00:00.000Z")
	seed(t, db, "tokB", nil, "iPhone", "2026-09-10T00:00:00.000Z")
	seed(t, db, "tokC", nil, "iPad", "2026-09-05T00:00:00.000Z")
	seed(t, db, "tokD", "dev-1", "Phone", "2026-09-07T00:00:00.000Z")
	seed(t, db, "tokE", "dev-1", "Phone", "2026-09-06T00:00:00.000Z")
	got, err := PairedPhones(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]any, len(got))
	for i, o := range got {
		out[i] = o
	}
	want := `[{"id":"` + rowID(device{token: "tokB"}) + `","name":"iPhone","appVersion":null,"platform":"ios","lastSeenAt":1788998400000,"revocable":false},` +
		`{"id":"` + rowID(device{deviceID: strp("dev-1")}) + `","name":"Phone","appVersion":null,"platform":"ios","lastSeenAt":1788739200000,"revocable":true},` +
		`{"id":"` + rowID(device{token: "tokC"}) + `","name":"iPad","appVersion":null,"platform":"ios","lastSeenAt":1788566400000,"revocable":false}]`
	if s := jsonx.MarshalString(out); s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
	// A timestamp this port does not parse as Date.parse would: Node's.
	seed(t, db, "tokF", nil, "Old", "Sep 1 2026")
	if _, err := PairedPhones(context.Background(), db); err == nil {
		t.Fatal("an unparsed updatedAt answered in Go")
	}
}

func strp(s string) *string { return &s }
