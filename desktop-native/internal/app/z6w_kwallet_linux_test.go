//go:build linux

package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

// z6wFakeWallet answers org.kde.KWallet the way dbus-send prints a
// kwalletd reply, and records the calls.
type z6wFakeWallet struct {
	dest, path string
	enabled    bool
	folder     bool // the wallet has "Chromium Keys"
	password   string
	calls      []string
	closed     bool
}

func (f *z6wFakeWallet) call(dest, path, method string, _ int, args ...string) (string, error) {
	if dest != f.dest || path != f.path {
		return "", fmt.Errorf("org.freedesktop.DBus.Error.ServiceUnknown: %s", dest)
	}
	f.calls = append(f.calls, method+"("+strings.Join(args, ",")+")")
	b := func(v bool) string { return fmt.Sprintf("   boolean %v\n", v) }
	switch method {
	case "isEnabled":
		return b(f.enabled), nil
	case "networkWallet":
		return "   kdewallet", nil
	case "folderDoesNotExist":
		return b(!f.folder), nil
	case "open":
		return "   int32 7\n", nil
	case "hasFolder":
		return b(f.folder && args[0] == "int32:7"), nil
	case "readPassword":
		if args[0] != "int32:7" || args[1] != "string:Chromium Keys" || args[2] != "string:Chromium Safe Storage" {
			return "   ", nil
		}
		return "   " + f.password, nil
	case "close":
		f.closed = true
		return "   int32 0\n", nil
	}
	return "", fmt.Errorf("org.freedesktop.DBus.Error.UnknownMethod: %s", method)
}

func z6wFakeEnv(t *testing.T, env map[string]string) {
	old := z6wGetenv
	z6wGetenv = func(k string) string { return env[k] }
	t.Cleanup(func() { z6wGetenv = old })
}

func z6wUseWallet(t *testing.T, f *z6wFakeWallet) {
	old := z6wDBusCall
	z6wDBusCall = f.call
	t.Cleanup(func() { z6wDBusCall = old })
}

// z6wSealV11 is safeStorage.encryptString on Linux with a wallet password.
func z6wSealV11(pw, text string) string {
	blk, _ := aes.NewCipher(x3SSKey(pw, 1))
	pad := aes.BlockSize - len(text)%aes.BlockSize
	in := append([]byte(text), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(in))
	cipher.NewCBCEncrypter(blk, bytes.Repeat([]byte{' '}, 16)).CryptBlocks(out, in)
	return base64.StdEncoding.EncodeToString(append([]byte("v11"), out...))
}

func TestZ6WKWalletService(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		dest string
	}{
		{map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "KDE_SESSION_VERSION": "6"}, "org.kde.kwalletd6"},
		{map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "KDE_SESSION_VERSION": "5"}, "org.kde.kwalletd5"},
		{map[string]string{"XDG_CURRENT_DESKTOP": "KDE"}, "org.kde.kwalletd"},
		{map[string]string{"XDG_CURRENT_DESKTOP": "ubuntu:KDE", "KDE_SESSION_VERSION": "6"}, "org.kde.kwalletd6"},
		{map[string]string{"XDG_CURRENT_DESKTOP": "ubuntu:GNOME", "KDE_SESSION_VERSION": "6"}, ""},
		{map[string]string{"XDG_CURRENT_DESKTOP": "XFCE"}, ""},
		{map[string]string{"DESKTOP_SESSION": "kde-plasma"}, "org.kde.kwalletd"},
		{map[string]string{"KDE_FULL_SESSION": "true", "KDE_SESSION_VERSION": "5"}, "org.kde.kwalletd5"},
		{map[string]string{}, ""},
	} {
		z6wFakeEnv(t, c.env)
		dest, path, ok := z6wKWalletService()
		if dest != c.dest || ok != (c.dest != "") || (ok && path != "/modules/"+strings.TrimPrefix(dest, "org.kde.")) {
			t.Errorf("%v: %q %q %v, want %q", c.env, dest, path, ok, c.dest)
		}
	}
}

// TestZ6WKWalletUnseal: on Plasma 6 the import opens a link Electron
// sealed with the kwallet6 password, through the same calls Chromium's
// KeyStorageKWallet makes, and closes the wallet again.
func TestZ6WKWalletUnseal(t *testing.T) {
	z6wFakeEnv(t, map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "KDE_SESSION_VERSION": "6"})
	f := &z6wFakeWallet{dest: "org.kde.kwalletd6", path: "/modules/kwalletd6", enabled: true, folder: true, password: "c2VjcmV0LXdhbGxldC1wdw=="}
	z6wUseWallet(t, f)
	open, err := x3SafeStorageUnsealer("")
	if err != nil {
		t.Fatal(err)
	}
	link := "alma://pair?host=desk&token=abc"
	if got, err := open(z6wSealV11(f.password, link)); err != nil || got != link {
		t.Fatalf("got %q, %v", got, err)
	}
	want := []string{
		"isEnabled()",
		"networkWallet()",
		"folderDoesNotExist(string:kdewallet,string:Chromium Keys)",
		"open(string:kdewallet,int64:0,string:Alma)",
		"hasFolder(int32:7,string:Chromium Keys,string:Alma)",
		"readPassword(int32:7,string:Chromium Keys,string:Chromium Safe Storage,string:Alma)",
		"close(int32:7,boolean:false,string:Alma)",
	}
	if strings.Join(f.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s\nwant:\n%s", strings.Join(f.calls, "\n"), strings.Join(want, "\n"))
	}
	// v10 ("peanuts") still opens alongside.
	blk, _ := aes.NewCipher(x3SSKey("peanuts", 1))
	in := append([]byte("x"), bytes.Repeat([]byte{15}, 15)...)
	out := make([]byte, 16)
	cipher.NewCBCEncrypter(blk, bytes.Repeat([]byte{' '}, 16)).CryptBlocks(out, in)
	if got, err := open(base64.StdEncoding.EncodeToString(append([]byte("v10"), out...))); err != nil || got != "x" {
		t.Errorf("v10: %q, %v", got, err)
	}
}

// TestZ6WKWalletNothing: a disabled wallet, a wallet without Electron's
// folder, another desktop or a missing daemon give no key, and nothing is
// opened that could prompt.
func TestZ6WKWalletNothing(t *testing.T) {
	for name, c := range map[string]struct {
		env map[string]string
		f   z6wFakeWallet
	}{
		"disabled":  {map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "KDE_SESSION_VERSION": "6"}, z6wFakeWallet{dest: "org.kde.kwalletd6", path: "/modules/kwalletd6", folder: true, password: "p"}},
		"no folder": {map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "KDE_SESSION_VERSION": "5"}, z6wFakeWallet{dest: "org.kde.kwalletd5", path: "/modules/kwalletd5", enabled: true, password: "p"}},
		"gnome":     {map[string]string{"XDG_CURRENT_DESKTOP": "GNOME"}, z6wFakeWallet{dest: "org.kde.kwalletd6", path: "/modules/kwalletd6", enabled: true, folder: true, password: "p"}},
		"no daemon": {map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "KDE_SESSION_VERSION": "6"}, z6wFakeWallet{dest: "org.kde.kwalletd5", path: "/modules/kwalletd5", enabled: true, folder: true, password: "p"}},
		"empty pw":  {map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "KDE_SESSION_VERSION": "6"}, z6wFakeWallet{dest: "org.kde.kwalletd6", path: "/modules/kwalletd6", enabled: true, folder: true}},
	} {
		z6wFakeEnv(t, c.env)
		f := c.f
		z6wUseWallet(t, &f)
		if k := z6wKWalletKey(); k != nil {
			t.Errorf("%s: got a key", name)
		}
		for _, call := range f.calls {
			if strings.HasPrefix(call, "open(") && name != "empty pw" {
				t.Errorf("%s: opened the wallet", name)
			}
		}
		if name == "empty pw" && !f.closed {
			t.Errorf("%s: wallet left open", name)
		}
	}
}

func TestZ6WDBusReplies(t *testing.T) {
	if v := z6wDBusValue("   boolean true\n", "boolean"); v != "true" {
		t.Error(v)
	}
	if v := z6wDBusValue("   int32 -1\n", "int32"); v != "-1" {
		t.Error(v)
	}
	if v := z6wDBusString("   kdewallet"); v != "kdewallet" {
		t.Error(v)
	}
	if v := z6wDBusString("   "); v != "" {
		t.Error(v)
	}
}
