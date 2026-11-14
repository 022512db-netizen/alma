package ai

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

// A chat-completions tool message is JSON.stringify of the mapped output, so
// the key order of each file item is the JS object's: mapToolResultOutput
// builds a "file" item as {type, mediaType, filename, data}, a legacy
// "file-data" one as {type, data, filename, mediaType}, and an "image-data"
// one as {type, data, mediaType}.
func TestToolResultFileKeyOrder(t *testing.T) {
	out := &provider.ToolResultOutput{Type: "content", Content: []provider.ToolResultContent{
		{Type: "file", Data: provider.DataFromBase64("QUJD"), MediaType: "application/pdf", Filename: "a.pdf"},
		{Type: "file-data", Data: provider.DataFromBase64("QUJD"), MediaType: "application/pdf", Filename: "b.pdf"},
		{Type: "image-data", Data: provider.DataFromBase64("QUJD"), MediaType: "image/png"},
	}}
	mapped, err := mapToolResultOutput(out, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(mapped.Content)
	want := `[{"type":"file","mediaType":"application/pdf","filename":"a.pdf","data":{"type":"data","data":"QUJD"}},` +
		`{"type":"file","data":{"type":"data","data":"QUJD"},"filename":"b.pdf","mediaType":"application/pdf"},` +
		`{"type":"file","data":{"type":"data","data":"QUJD"},"mediaType":"image/png"}]`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
