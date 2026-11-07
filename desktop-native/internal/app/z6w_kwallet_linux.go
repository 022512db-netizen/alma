//go:build linux

package app

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Electron's safeStorage on KDE (Chromium's os_crypt KeyStorageKWallet):
// the desktop picks the backend (kwallet for KDE 4, kwallet5 for Plasma 5,
// kwallet6 for Plasma 6), and the "v11" password lives in the network
// wallet, folder "Chromium Keys", entry "Chromium Safe Storage", read over
// the session bus as the app (Electron passes its name, "Alma").

const (
	z6wKWFolder = "Chromium Keys"
	z6wKWEntry  = "Chromium Safe Storage"
	z6wKWApp    = "Alma"
)

var z6wGetenv = os.Getenv

// z6wDBusCall calls one org.kde.KWallet method and gives dbus-send's
// literal reply ("   boolean true\n", "   int32 3\n", "   text"). A var
// so tests can stand in for the bus.
var z6wDBusCall = func(dest, path, method string, timeoutMs int, args ...string) (string, error) {
	a := []string{"--session", "--print-reply=literal", "--reply-timeout=" + strconv.Itoa(timeoutMs),
		"--dest=" + dest, path, "org.kde.KWallet." + method}
	out, err := exec.Command("dbus-send", append(a, args...)...).Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// z6wKWalletService is the daemon Chromium would pick for this desktop
// (base::nix::GetDesktopEnvironment + os_crypt's SelectBackend), or ok
// false off KDE, where Electron never uses a wallet.
func z6wKWalletService() (dest, path string, ok bool) {
	kde := false
	if cur := z6wGetenv("XDG_CURRENT_DESKTOP"); cur != "" {
		for _, v := range strings.Split(cur, ":") {
			switch v {
			case "Unity", "Deepin", "GNOME", "X-Cinnamon", "Pantheon", "XFCE", "UKUI", "LXQt":
				return "", "", false
			case "KDE":
				kde = true
			}
			if kde {
				break
			}
		}
	} else {
		switch z6wGetenv("DESKTOP_SESSION") {
		case "kde4", "kde-plasma", "kde":
			kde = true
		default:
			kde = z6wGetenv("KDE_FULL_SESSION") != ""
		}
	}
	if !kde {
		return "", "", false
	}
	switch z6wGetenv("KDE_SESSION_VERSION") {
	case "6":
		return "org.kde.kwalletd6", "/modules/kwalletd6", true
	case "5":
		return "org.kde.kwalletd5", "/modules/kwalletd5", true
	}
	return "org.kde.kwalletd", "/modules/kwalletd", true
}

var z6wKWNoKey = errors.New("no safe storage password in the wallet")

// z6wKWalletPassword reads Electron's password the way KeyStorageKWallet
// does (isEnabled, networkWallet, open, hasFolder, readPassword, close),
// except that it never creates anything: a wallet without the folder is
// left unopened, so no wallet-creation prompt appears.
func z6wKWalletPassword() (string, error) {
	dest, path, ok := z6wKWalletService()
	if !ok {
		return "", z6wKWNoKey
	}
	call := func(timeoutMs int, method string, args ...string) (string, error) {
		return z6wDBusCall(dest, path, method, timeoutMs, args...)
	}
	if out, err := call(5000, "isEnabled"); err != nil || z6wDBusValue(out, "boolean") != "true" {
		return "", z6wKWNoKey
	}
	out, err := call(5000, "networkWallet")
	wallet := z6wDBusString(out)
	if err != nil || wallet == "" {
		return "", z6wKWNoKey
	}
	if out, err := call(5000, "folderDoesNotExist", "string:"+wallet, "string:"+z6wKWFolder); err != nil || z6wDBusValue(out, "boolean") != "false" {
		return "", z6wKWNoKey
	}
	// A locked wallet asks for its password: give the person time.
	out, err = call(120000, "open", "string:"+wallet, "int64:0", "string:"+z6wKWApp)
	handle, cerr := strconv.Atoi(z6wDBusValue(out, "int32"))
	if err != nil || cerr != nil || handle < 0 {
		return "", z6wKWNoKey
	}
	h := "int32:" + strconv.Itoa(handle)
	defer call(5000, "close", h, "boolean:false", "string:"+z6wKWApp)
	if out, err := call(5000, "hasFolder", h, "string:"+z6wKWFolder, "string:"+z6wKWApp); err != nil || z6wDBusValue(out, "boolean") != "true" {
		return "", z6wKWNoKey
	}
	out, err = call(5000, "readPassword", h, "string:"+z6wKWFolder, "string:"+z6wKWEntry, "string:"+z6wKWApp)
	pw := z6wDBusString(out)
	if err != nil || pw == "" {
		return "", z6wKWNoKey
	}
	return pw, nil
}

// z6wKWalletKey is the v11 key of the wallet's password, or nil.
func z6wKWalletKey() []byte {
	pw, err := z6wKWalletPassword()
	if err != nil {
		return nil
	}
	return x3SSKey(pw, 1)
}

// z6wDBusValue is the value of a literal "<type> <value>" reply line.
func z6wDBusValue(out, typ string) string {
	v, ok := strings.CutPrefix(strings.TrimSpace(out), typ+" ")
	if !ok {
		return ""
	}
	return v
}

// z6wDBusString is a literal string reply: dbus-send indents it by three
// spaces and adds nothing after it.
func z6wDBusString(out string) string {
	return strings.TrimSuffix(strings.TrimPrefix(out, "   "), "\n")
}
