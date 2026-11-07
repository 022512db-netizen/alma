package app

// sonner's per-toast style width: TtsDownloadNotifications passes
// style: { width: '320px' } (kept when the same id later turns into the
// ready or failed toast), and the li keeps left: 0 inside the 356px
// toaster. Every other toast is the toaster's width.

const z2TtsToastWidth = 320

func z2ToastW(it *toastItem) float32 {
	if it != nil && it.z2W > 0 {
		return it.z2W
	}
	return toastWidth
}
