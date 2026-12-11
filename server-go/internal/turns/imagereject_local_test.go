package turns

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/visionmem"
)

func g282Reset(t *testing.T) {
	t.Helper()
	old := visionmem.Default
	visionmem.Default = &visionmem.Memory{}
	t.Cleanup(func() { visionmem.Default = old })
}

func TestG282ProviderErrorText(t *testing.T) {
	e := &nodebridge.TurnError{Message: "Bad Request", ResponseBody: `{"code":1210}`, LastError: &nodebridge.TurnError{Message: "inner", StatusCode: 400}}
	if got := providerErrorText(e); got != "Bad Request\n{\"code\":1210}\ninner" {
		t.Fatalf("%q", got)
	}
	if providerStatusCode(e) != 400 || providerStatusCode(&nodebridge.TurnError{Message: "x"}) != 0 {
		t.Fatal("status")
	}
	if providerErrorText(&nodebridge.TurnError{Value: json.RawMessage(`"image refused"`)}) != "image refused" ||
		providerErrorText(&nodebridge.TurnError{Value: json.RawMessage(`{"image":1}`)}) != "" {
		t.Fatal("plain values")
	}
}

// TestG282Retries: a refused attempt that sent images is remembered and
// handed to the retry shell; the next prepare reads the model blind.
func TestG282Retries(t *testing.T) {
	g282Reset(t)
	rig := localRetryTurn(t)
	rig.tr.sentImages = true
	buf := captureLog(t)
	resp := rig.finish(&nodebridge.TurnError{Name: "Error", Message: "Bad Request", StatusCode: 400, ResponseBody: `{"error":{"code":"1210"}}`})
	if resp.EndState != "" || len(resp.GenerationError) > 0 {
		t.Fatal("a retry ends nothing", resp)
	}
	if p := rig.tr.localRetry; p == nil || p.next.Attempt != 1 || p.next.Failures != 1 {
		t.Fatalf("plan %+v", p)
	}
	if !visionmem.Default.Has("p:m") {
		t.Fatal("remembered")
	}
	for _, want := range []string{"[Vision] p:m rejected image input; retrying with images withheld for the rest of this session",
		"[RETRY] retryable error (IMAGE_INPUT_REJECTED), retry attempt 1/6"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatal(want, buf.String())
		}
	}

	// Already remembered: no second retry for the same model.
	rig2 := localRetryTurn(t)
	rig2.tr.sentImages = true
	resp = rig2.finish(&nodebridge.TurnError{Name: "Error", Message: "image input is not supported", StatusCode: 400})
	if rig2.tr.localRetry != nil || resp.EndState != "local:tu" {
		t.Fatal("ends", resp)
	}
}

// TestG282NotImages: no images sent, an unrelated error from a model whose
// vision is known, and the kill switch end the turn as before.
func TestG282NotImages(t *testing.T) {
	g282Reset(t)
	rig := localRetryTurn(t)
	resp := rig.finish(&nodebridge.TurnError{Name: "Error", Message: "image input is not supported", StatusCode: 400})
	if rig.tr.localRetry != nil || resp.EndState != "local:tu" || visionmem.Default.Has("p:m") {
		t.Fatal("no images sent", resp)
	}
	rig2 := localRetryTurn(t)
	rig2.tr.sentImages = true
	yes := true
	rig2.tr.p.TurnVisionInput = &yes
	resp = rig2.finish(&nodebridge.TurnError{Name: "Error", Message: "Bad Request", StatusCode: 400})
	if rig2.tr.localRetry != nil || visionmem.Default.Has("p:m") {
		t.Fatal("a known-vision model's bare 400 is not the images", resp)
	}
	t.Setenv("ALMA_NODE_LOCAL_IMAGE_REJECT", "1")
	rig3 := localRetryTurn(t)
	rig3.tr.sentImages = true
	resp = rig3.finish(&nodebridge.TurnError{Name: "Error", Message: "image input is not supported", StatusCode: 400})
	if rig3.tr.localRetry != nil || visionmem.Default.Has("p:m") {
		t.Fatal("kill switch", resp)
	}
}

// TestG282Suspicion: a refusal on a status alone (vision unknown) is
// cleared when the image-free attempt fails the same way, kept when one
// goes through.
func TestG282Suspicion(t *testing.T) {
	g282Reset(t)
	rig := localRetryTurn(t)
	rig.tr.sentImages = true
	rig.finish(&nodebridge.TurnError{Name: "Error", Message: "Bad Request", StatusCode: 400})
	if !visionmem.Default.Has("p:m") {
		t.Fatal("suspected")
	}
	buf := captureLog(t)
	rig2 := localRetryTurn(t)
	rig2.finish(&nodebridge.TurnError{Name: "Error", Message: "Bad Request", StatusCode: 400})
	if visionmem.Default.Has("p:m") || !strings.Contains(buf.String(), "failed the same way without images") {
		t.Fatal("cleared", buf.String())
	}

	m := &visionmem.Memory{}
	m.Reject("a:b", false)
	m.AttemptSucceeded("a:b")
	if m.AttemptFailed("a:b", false, 400) || !m.Has("a:b") {
		t.Fatal("a success keeps it")
	}
	m.Forget("a:b")
	if m.Has("a:b") {
		t.Fatal("forgotten")
	}
	if !visionmem.IsImageInputRejection("code 1210") || !visionmem.IsImageInputRejection("不支持图片") || visionmem.IsImageInputRejection("code 12100") {
		t.Fatal("rejection text")
	}
}
