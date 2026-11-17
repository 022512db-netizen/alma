//go:build windows && (amd64 || arm64)

package text

import (
	"slices"
	"strings"
	"testing"
	"unsafe"
)

func TestMultiSZ(t *testing.T) {
	buf := []uint16{'e', 'n', '-', 'U', 'S', 0, 'z', 'h', '-', 'C', 'N', 0, 0}
	if got := multiSZ(buf); !slices.Equal(got, []string{"en-US", "zh-CN"}) {
		t.Fatalf("multiSZ = %q", got)
	}
	if got := multiSZ([]uint16{0, 0}); got != nil {
		t.Fatalf("multiSZ of an empty list = %q", got)
	}
}

// userLocale picks a locale writing Han whenever one of the user's does.
func TestUserLocale(t *testing.T) {
	formats := localeName(procUserLocaleName)
	ui, profile, system := preferredUILanguages(), profileLanguages(), localeName(procSystemLocaleName)
	got := userLocale()
	t.Logf("formats %q, display %q, profile %q, system %q -> %q", formats, ui, profile, system, got)
	if got == "" {
		t.Fatal("no locale")
	}
	all := append(append([]string{formats}, ui...), profile...)
	if hanLocale(append(all, system)...) != "" && !writesHan(got) {
		t.Fatalf("userLocale = %q, though the user has a language writing Han", got)
	}
	if !writesHan(formats) && hanLocale(append(all, system)...) == "" && got != formats {
		t.Fatalf("userLocale = %q, want the formats' %q", got, formats)
	}
}

// faceFamily returns the English family name of a font face of the
// system collection.
func faceFamily(e *dwrite, face uintptr) string {
	var font, fam, strs uintptr
	name := ""
	if !failed(call(e.system, collectionGetFontFromFace, face, uintptr(unsafe.Pointer(&font)))) {
		if !failed(call(font, fontGetFontFamily, uintptr(unsafe.Pointer(&fam)))) {
			if !failed(call(fam, familyGetFamilyNames, uintptr(unsafe.Pointer(&strs)))) {
				name = englishName(strs)
				release(strs)
			}
			release(fam)
		}
		release(font)
	}
	return name
}

// Han characters in an English UI text are drawn in the font of the
// user's Han locale: with a Chinese one, a Chinese font, where the
// formats' en-US gave DirectWrite's Japanese fallback.
func TestHanFallbackFont(t *testing.T) {
	e, err := newDWrite()
	if err != nil {
		t.Skip(err)
	}
	han := func(locale string) string {
		e.locale = utf16z(locale)
		clear(e.formats)
		for _, line := range e.shape([]rune("Hi 直骨关"), Style{Size: 14, Lang: "en"}, nil, 1000, false, false) {
			for _, r := range line.runs {
				if r.start >= 3 {
					return faceFamily(e, r.font.native)
				}
			}
		}
		return ""
	}
	before, after := han("en-US"), han(userLocale())
	t.Logf("Han in en-US: %q; in the user's locale %q: %q", before, userLocale(), after)
	if hanLocale(userLocale()) != "" && strings.HasPrefix(strings.ToLower(userLocale()), "zh") && !strings.HasPrefix(after, "Microsoft YaHei") && !strings.HasPrefix(after, "Microsoft JhengHei") {
		t.Fatalf("Han falls back to %q, want a Chinese font", after)
	}
}
