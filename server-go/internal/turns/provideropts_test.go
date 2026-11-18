package turns

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// TestProviderOptionsGolden replays electron/turn-provider-options.golden.test.ts:
// every request Node answered must get Node's answer byte for byte, and the
// cases marked fallback must go back to Node.
func TestProviderOptionsGolden(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "provider_options_golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Name     string          `json:"name"`
		Fallback bool            `json:"fallback"`
		Req      json.RawMessage `json:"req"`
		Result   json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 500 {
		t.Fatalf("only %d golden rows", len(rows))
	}
	fallbacks := 0
	for _, row := range rows {
		var req TurnProviderOptionsRequest
		if err := json.Unmarshal(row.Req, &req); err != nil {
			t.Fatalf("%s: %v", row.Name, err)
		}
		got, err := ComputeProviderOptions(&req)
		if row.Fallback {
			fallbacks++
			if !errors.Is(err, errProviderOptionsNode) {
				t.Errorf("%s: Go answered instead of handing it to Node", row.Name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: Go handed it to Node", row.Name)
			continue
		}
		want, err := jsjson.Normalize(row.Result)
		if err != nil {
			t.Fatal(err)
		}
		if b := jsjson.MustMarshal(got); !bytes.Equal(b, want) {
			t.Errorf("%s\n got %s\nwant %s", row.Name, b, want)
		}
	}
	if fallbacks == 0 {
		t.Error("no fallback rows")
	}

	// The bridge answers {"result"} and {"fallback"}.
	for _, row := range []int{0, len(rows) - 1} {
		rec := httptest.NewRecorder()
		ServeProviderOptions(rec, httptest.NewRequest("POST", ProviderOptionsPath, bytes.NewReader(rows[row].Req)))
		body := rec.Body.String()
		if want := `{"fallback":`; rows[row].Fallback != strings.HasPrefix(body, want) || (!rows[row].Fallback && !strings.HasPrefix(body, `{"result":`)) {
			t.Errorf("bridge %s: %s", rows[row].Name, body)
		}
	}
}

func TestProviderOptionsChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_TURN_PROVIDER_OPTIONS", "")
	env := ProviderOptionsChildEnv([]string{"A=1", ProviderOptionsEnv + "=old"}, "http://x")
	if strings.Join(env, ",") != "A=1,"+ProviderOptionsEnv+"=http://x" {
		t.Errorf("env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_PROVIDER_OPTIONS", "1")
	if env := ProviderOptionsChildEnv([]string{"A=1"}, "http://x"); strings.Join(env, ",") != "A=1" {
		t.Errorf("kill switch env %v", env)
	}
}
