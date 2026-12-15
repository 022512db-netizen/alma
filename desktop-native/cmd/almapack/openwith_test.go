package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func checkMacDocumentTypes(t *testing.T, label string, docs []any) {
	t.Helper()
	if len(docs) == 0 {
		t.Fatalf("%s: CFBundleDocumentTypes is empty", label)
	}
	var utis []string
	for i, raw := range docs {
		m, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("%s: entry %d is %T, want map[string]any", label, i, raw)
		}
		if role, _ := m["CFBundleTypeRole"].(string); role != "Viewer" {
			t.Errorf("%s: entry %d CFBundleTypeRole = %q, want Viewer", label, i, role)
		}
		// CRITICAL: LSHandlerRank MUST be Alternate so Alma never takes over
		// default file associations on macOS.
		if rank, _ := m["LSHandlerRank"].(string); rank != "Alternate" {
			t.Errorf("%s: entry %d LSHandlerRank = %q, want Alternate", label, i, rank)
		}
		types, ok := m["LSItemContentTypes"].([]any)
		if !ok || len(types) == 0 {
			t.Errorf("%s: entry %d missing LSItemContentTypes", label, i)
			continue
		}
		for _, u := range types {
			if s, ok := u.(string); ok {
				utis = append(utis, s)
			}
		}
	}
	for _, want := range []string{"public.folder", "public.data"} {
		if !slices.Contains(utis, want) {
			t.Errorf("%s: LSItemContentTypes %v missing %s", label, utis, want)
		}
	}
}

func TestMacInfoPlistDocumentTypes(t *testing.T) {
	// 1) almapack stage.go macInfoPlist (round-tripped through JSON as mygo reads it).
	b, err := json.Marshal(macInfoPlist())
	if err != nil {
		t.Fatal(err)
	}
	var plist map[string]any
	if err := json.Unmarshal(b, &plist); err != nil {
		t.Fatal(err)
	}
	docs, ok := plist["CFBundleDocumentTypes"].([]any)
	if !ok {
		t.Fatalf("stage.go macInfoPlist missing CFBundleDocumentTypes: %#v", plist)
	}
	checkMacDocumentTypes(t, "stage.go", docs)

	// 2) desktop-native/mygo.json keeps the same Alternate registration.
	ownBytes, err := os.ReadFile(filepath.Join("..", "..", "mygo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var own struct {
		MacOS struct {
			InfoPlist map[string]any `json:"infoPlist"`
		} `json:"macos"`
	}
	if err := json.Unmarshal(ownBytes, &own); err != nil {
		t.Fatal(err)
	}
	ownDocs, ok := own.MacOS.InfoPlist["CFBundleDocumentTypes"].([]any)
	if !ok {
		t.Fatalf("desktop-native/mygo.json missing CFBundleDocumentTypes")
	}
	checkMacDocumentTypes(t, "desktop-native/mygo.json", ownDocs)
}
