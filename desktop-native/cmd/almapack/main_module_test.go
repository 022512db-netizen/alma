package main

import "testing"

func TestIsAlmaModule(t *testing.T) {
	for in, want := range map[string]bool{
		"module github.com/yetone/alma/desktop-native\n\ngo 1.27.3\n":       true,
		"module github.com/yetone/alma/desktop-native\r\n\r\ngo 1.27.3\r\n": true,
		"module github.com/yetone/alma/desktop-native/x\n":                  false,
		"module github.com/egoist/mygo\n":                                   false,
	} {
		if got := isAlmaModule(in); got != want {
			t.Errorf("isAlmaModule(%q) = %v, want %v", in, got, want)
		}
	}
}
