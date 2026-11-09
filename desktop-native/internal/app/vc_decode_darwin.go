package app

import "github.com/egoist/mygo/audio"

// On macOS AudioToolbox decodes every voice format (AAC in .m4a, WAV,
// MP3), streamed as it plays.
func vcOpen(path string) (*audio.Player, error) {
	d, err := cvOpenAudio(path)
	if err != nil {
		return nil, err
	}
	return audio.NewPlayer(d), nil
}

func vcCanPlay(ext string) bool { return true }
