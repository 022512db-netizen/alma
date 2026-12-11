package sysproxy

import "golang.org/x/sys/windows/registry"

func init() { winInet = readWinInet }

// readWinInet reads HKCU's Internet Settings, read-only.
func readWinInet() (WinInet, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return WinInet{}, err
	}
	defer k.Close()
	var w WinInet
	if n, _, err := k.GetIntegerValue("ProxyEnable"); err == nil {
		w.Enable = n != 0
	}
	w.Server, _, _ = k.GetStringValue("ProxyServer")
	w.Override, _, _ = k.GetStringValue("ProxyOverride")
	w.AutoConfig, _, _ = k.GetStringValue("AutoConfigURL")
	return w, nil
}
