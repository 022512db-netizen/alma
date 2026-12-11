package secrets

import (
	"reflect"
	"testing"
)

func TestG340EnvAndRedact(t *testing.T) {
	vals := []Value{{Name: "GH_TOKEN", Value: "s3cr3t-value", Env: true}, {Name: "SHORT", Value: "abc", Env: true}, {Name: "HIDDEN", Value: "hidden-value"}}
	if got := EnvValues(vals); !reflect.DeepEqual(got, map[string]string{"GH_TOKEN": "s3cr3t-value", "SHORT": "abc"}) {
		t.Fatalf("env %v", got)
	}
	if got := RedactValues(vals, "a s3cr3t-value abc hidden-value s3cr3t-value"); got != "a [REDACTED:GH_TOKEN] abc [REDACTED:HIDDEN] [REDACTED:GH_TOKEN]" {
		t.Fatalf("redact %q", got)
	}
	if RedactValues(vals, "") != "" || RedactValues(nil, "x") != "x" {
		t.Fatal("edge")
	}
}
