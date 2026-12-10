package acpsession

import (
	"reflect"
	"runtime"
	"testing"
)

// TestG279c2bRecordLinkedProviderModels: a turn's linked provider models,
// recorded before any session of the turn's starts.
func TestG279c2bRecordLinkedProviderModels(t *testing.T) {
	m := NewManager(ManagerDeps{Host: Host{GOOS: runtime.GOOS, Home: t.TempDir(), Getenv: func(string) string { return "" }}, TurnDir: t.TempDir()})
	m.RecordLinkedProviderModels("", "x", []string{"y"})
	m.RecordLinkedProviderModels("lp", "m-def", []string{"m-def", "m-h"})
	if m.TargetModelForLinkedProvider("lp") != "m-def" || !reflect.DeepEqual(m.PassthroughModelsForLinkedProvider("lp"), []string{"m-def", "m-h"}) {
		t.Fatal("recorded")
	}
	m.RecordLinkedProviderModels("lp", "", nil)
	if m.TargetModelForLinkedProvider("lp") != "m-def" || len(m.PassthroughModelsForLinkedProvider("lp")) != 0 {
		t.Fatal("no target keeps the last; the passthrough list is replaced")
	}
	if m.TargetModelForLinkedProvider("") != "" {
		t.Fatal("no linked id")
	}
}
