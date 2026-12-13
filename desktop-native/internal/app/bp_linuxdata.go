package app

// The Linux side of "Reuse a browser login" that doesn't need Linux to
// run, so it is tested on every platform: where the profiles are, and the
// keys Chrome encrypts cookies with there (os_crypt_linux.cc).

import (
	"bufio"
	"crypto/pbkdf2"
	"crypto/sha1"
	"strings"
)

// bpLinuxCatalog: ~/.config first, then Flatpak's and Snap's sandboxes.
var bpLinuxCatalog = []bpBrowser{
	{Source: "chrome", App: "Google Chrome", Dirs: []string{".config/google-chrome", ".var/app/com.google.Chrome/config/google-chrome"},
		Bins: []string{"google-chrome", "google-chrome-stable"}},
	{Source: "chrome-beta", App: "Google Chrome Beta", Dirs: []string{".config/google-chrome-beta"}, Bins: []string{"google-chrome-beta"}},
	{Source: "chrome-dev", App: "Google Chrome Dev", Dirs: []string{".config/google-chrome-unstable"}, Bins: []string{"google-chrome-unstable"}},
	{Source: "chromium", App: "Chromium", Dirs: []string{".config/chromium", "snap/chromium/common/chromium", ".var/app/org.chromium.Chromium/config/chromium"},
		Bins: []string{"chromium", "chromium-browser"}},
	{Source: "edge", App: "Microsoft Edge", Dirs: []string{".config/microsoft-edge", ".var/app/com.microsoft.Edge/config/microsoft-edge"},
		Bins: []string{"microsoft-edge", "microsoft-edge-stable"}},
	{Source: "brave", App: "Brave", Dirs: []string{".config/BraveSoftware/Brave-Browser", ".var/app/com.brave.Browser/config/BraveSoftware/Brave-Browser",
		"snap/brave/current/.config/BraveSoftware/Brave-Browser"}, Bins: []string{"brave-browser", "brave"}},
	{Source: "vivaldi", App: "Vivaldi", Dirs: []string{".config/vivaldi", ".var/app/com.vivaldi.Vivaldi/config/vivaldi"},
		Bins: []string{"vivaldi", "vivaldi-stable"}},
}

// bpLinuxKey is a cookie key on Linux: the keyring's password (or
// "peanuts", when Chrome had no keyring), one PBKDF2 round.
func bpLinuxKey(pw string) []byte {
	k, _ := pbkdf2.Key(sha1.New, pw, []byte("saltysalt"), 1, 16)
	return k
}

// bpSecretToolSecrets picks the "secret = …" lines out of `secret-tool
// search --all`, for the items labelled "<Browser> Safe Storage"; the
// one labelled want comes first.
func bpSecretToolSecrets(out, want string) []string {
	var first, rest []string
	label := ""
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "[") {
			label = ""
			continue
		}
		k, v, ok := strings.Cut(line, " = ")
		if !ok {
			continue
		}
		switch k {
		case "label":
			label = v
		case "secret":
			if v == "" || (label != "" && !strings.HasSuffix(label, "Safe Storage")) {
				continue
			}
			if label == want {
				first = append(first, v)
			} else {
				rest = append(rest, v)
			}
		}
	}
	return append(first, rest...)
}

// bpLinuxLabel is the keyring item's label for the browser (KWallet keeps
// it in the folder "<Name> Keys").
func bpLinuxLabel(source string) (label, folder string) {
	switch source {
	case "chrome", "chrome-beta", "chrome-dev":
		return "Chrome Safe Storage", "Chrome Keys"
	case "edge":
		return "Microsoft Edge Safe Storage", "Microsoft Edge Keys"
	case "brave":
		return "Brave Safe Storage", "Brave Keys"
	case "vivaldi":
		return "Vivaldi Safe Storage", "Vivaldi Keys"
	}
	return "Chromium Safe Storage", "Chromium Keys"
}
