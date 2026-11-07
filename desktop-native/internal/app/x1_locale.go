package app

// The app language from the first frame, as src/lib/i18n.ts initializes
// i18next before React mounts: LanguageDetector's order localStorage
// ('i18nextLng'), then navigator, then the htmlTag, caching what it settles
// on (and every later changeLanguage) back in localStorage. Settings then
// arrive and useSettings changes the language to settings.general.language;
// until they do, dates and labels are already in the language the user
// last ran the app in, or the system's.
//
// The local prefs file (artPrefGet / artPrefSet) is localStorage here.

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

const x1LangKey = "i18nextLng"

// x1LocaleInTests turns the start-up detection and its cache on in a test
// binary; off, tests start in en as before and never write the prefs.
var x1LocaleInTests bool

// x1StartLanguage is the detector's answer: the cached language, else the
// system's.
func x1StartLanguage() string {
	var s string
	if artPrefGet(x1LangKey, &s) && s != "" {
		return s
	}
	return fxDetectLanguage()
}

// x1InitLanguage sets the language before settings load and caches every
// later change.
func x1InitLanguage() {
	if testing.Testing() && !x1LocaleInTests {
		return
	}
	i18n.OnSet = func(language string) {
		var old string
		if language != "" && (!artPrefGet(x1LangKey, &old) || old != language) {
			artPrefSet(x1LangKey, language)
		}
	}
	i18n.SetLanguage(x1StartLanguage())
}
