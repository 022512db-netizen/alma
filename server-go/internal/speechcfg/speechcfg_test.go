package speechcfg

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestCloudSTT(t *testing.T) {
	cases := map[string]string{
		`null`: "",
		`{}`:   "",
		`{"whisper":{"provider":"local"},"speechProviders":{"local":{"apiKey":"k"}}}`:               "",
		`{"whisper":{"provider":"deepgram"}}`:                                                       "",
		`{"whisper":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":" "}}}`:         "",
		`{"whisper":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":"k"}}}`:         "deepgram",
		`{"whisper":{"provider":"doubao"},"speechProviders":{"doubao":{"apiKey":"t","appId":"1"}}}`: "doubao",
		`{"whisper":{"provider":"mimo"},"speechProviders":{"mimo":{"apiKey":"sk-m"}}}`:              "mimo",
		`{"whisper":{"provider":"assemblyai"},"speechProviders":{"assemblyai":{"apiKey":"a"}}}`:     "assemblyai",
		`{"whisper":{"provider":"gladia"},"speechProviders":{"gladia":{"apiKey":"g"}}}`:             "gladia",
		`{"whisper":{"provider":"murf"},"speechProviders":{"murf":{"apiKey":"m"}}}`:                 "",

		// OpenAI Compatible needs its base URL; the key is optional (X: @Oxidane1).
		`{"whisper":{"provider":"openai-compatible"},"speechProviders":{"openai-compatible":{"baseUrl":"http://h/v1"}}}`: "openai-compatible",
		`{"whisper":{"provider":"openai-compatible"},"speechProviders":{"openai-compatible":{"apiKey":"k"}}}`:            "",
	}
	for in, want := range cases {
		v, err := jsonx.Parse([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := v.(*jsonx.Object)
		if got := CloudSTT(o); got != want {
			t.Errorf("CloudSTT(%s) = %q, want %q", in, got, want)
		}
	}
}
