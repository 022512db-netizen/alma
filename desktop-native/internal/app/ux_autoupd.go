package app

// ux_autoupd: updates download on their own unless turned off (as T3Code's
// updater does). Settings → About's "Download updates automatically" was
// off until someone switched it on, so a Mac that was never told otherwise
// only showed the badge and stayed on the version it was installed with,
// and every fix after it waited for a click nobody made. Unset now reads as
// on; an explicit false still keeps the download waiting for the button.
// The download is installed when Alma quits (ge1_update_onquit.go).

func uxAutoDownload(v any) bool {
	if v == nil {
		return true
	}
	return truthy(v)
}
