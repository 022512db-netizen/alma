package threads

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Lifecycle endgame F6/F7: a pushed frame carries a *jsonx.Object body as
// the JSON it is; encoding/json alone would write it as {}.
func TestPushFramesEncodeJSONXObjects(t *testing.T) {
	data := jsonx.NewObject()
	data.Set("threadId", "t1")
	data.Set("op", "notice-added")

	inv := "t1"
	if got, want := string(refsEffectFrame(&inv, "plan_update", data)), `{"type":"__alma_go","op":"refs_effect","invalidate":"t1","broadcast":{"type":"plan_update","data":{"threadId":"t1","op":"notice-added"}}}`; got != want {
		t.Fatalf("refs_effect frame:\n got %s\nwant %s", got, want)
	}
	if got, want := string(refsEffectFrame(nil, "", nil)), `{"type":"__alma_go","op":"refs_effect"}`; got != want {
		t.Fatalf("invalidate-less frame: got %s want %s", got, want)
	}
	f := turnCallFrame{Type: "__alma_go", Op: "turn_call", ReqID: "c1", Call: "threads-rt", Body: pushBody(data)}
	if got, want := string(jsonx.Marshal(f)), `{"type":"__alma_go","op":"turn_call","reqId":"c1","call":"threads-rt","body":{"threadId":"t1","op":"notice-added"}}`; got != want {
		t.Fatalf("turn_call frame:\n got %s\nwant %s", got, want)
	}
}
