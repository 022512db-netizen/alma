package providers

import (
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestIsImageModelForPicker(t *testing.T) {
	yes := []string{
		"gpt-image-1", "ChatGPT-Image", "MAI-image-1", "dall-e-3", "DALL E", "dalle", "dall.e", "dall e", "dall　e",
		"stable-diffusion-xl", "Stable Diffusion", "stablediffusion", "sdxl", "x/sdxl-1", "flux", "black-forest/FLUX.1",
		"imagen-4", "google/imagen", "IMAGEN", "imagen3", "nano-banana-pro", "grok-2-image", "grok imag",
	}
	no := []string{
		"gpt-4o", "dall--e", "dall\u0085e", "sdxl2", "fluxer", "imagenet", "myimagen", "grok\nimage", "grok\u2028image",
		"\u017fdxl", "gemini-2.5-flash",
	}
	for _, id := range yes {
		if !isImageModelForPicker(id, nil) {
			t.Errorf("%q: want match", id)
		}
	}
	for _, id := range no {
		if isImageModelForPicker(id, nil) {
			t.Errorf("%q: want no match", id)
		}
	}
	caps := jsonx.NewObject()
	caps.Set("imageOutput", true)
	if !isImageModelForPicker("gemini-2.5-flash", caps) {
		t.Error("imageOutput: true must match")
	}
	caps.Set("imageOutput", "yes")
	if isImageModelForPicker("gemini-2.5-flash", caps) {
		t.Error("imageOutput must be === true")
	}
}

func TestPickAutoImageModel(t *testing.T) {
	if pickAutoImageModel(nil) != nil {
		t.Fatal("empty: null")
	}
	cases := []struct {
		in   []string
		want string
	}{
		{[]string{"a:flux", "b:dall-e-3"}, "a:flux"},
		{[]string{"a:flux", "gemini-2.5-flash-image", "p:GPT-IMAGE-2"}, "p:GPT-IMAGE-2"},
		{[]string{"nano-banana", "nano-banana-pro-preview"}, "nano-banana-pro-preview"},
		{[]string{"x:gpt-image-2.5-mini", "x:gpt-image-2"}, "x:gpt-image-2.5-mini"},
	}
	for _, c := range cases {
		if got := pickAutoImageModel(c.in); got != c.want {
			t.Errorf("%v: %v", c.in, got)
		}
	}
}

func TestGeminiImageIDs(t *testing.T) {
	parse := func(s string) any {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	enabled := map[string]bool{"gemini-2.5-flash-image": true, "nano-banana-pro": true, "imagen-4": true, "x-image": true}
	ok := func(body, want string) {
		t.Helper()
		ids, err := geminiImageIDs(parse(body), enabled)
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if got := strings.Join(ids, ","); got != want {
			t.Fatalf("%s: %q", body, got)
		}
	}
	skip := func(body string) {
		t.Helper()
		if _, err := geminiImageIDs(parse(body), enabled); !errors.Is(err, errGeminiSkip) {
			t.Fatalf("%s: want skip, got %v", body, err)
		}
	}
	ok(`{"models":[{"name":"models/gemini-2.5-flash-image","supportedGenerationMethods":["generateContent"]},{"name":"models/imagen-4","supportedGenerationMethods":["generateContent"]},{"name":"models/nano-banana-pro","supportedGenerationMethods":"xgenerateContentx"},{"name":"models/other-image","supportedGenerationMethods":["generateContent"]},{"name":"models/x-image"}]}`, "gemini-2.5-flash-image,nano-banana-pro")
	ok(`{}`, "")
	ok(`{"models":null}`, "")
	ok(`{"models":0}`, "")
	ok(`[]`, "")
	ok(`{"models":[1,"s",[],{"supportedGenerationMethods":null}]}`, "")
	ok(`{"models":[{"name":["imagen","image"],"supportedGenerationMethods":["generateContent"]}]}`, "")
	skip(`null`)
	skip(`{"models":"abc"}`)
	skip(`{"models":{"length":1}}`)
	skip(`{"models":[null]}`)
	skip(`{"models":[{"supportedGenerationMethods":["generateContent"]}]}`)
	skip(`{"models":[{"name":1,"supportedGenerationMethods":["generateContent"]}]}`)
	skip(`{"models":[{"name":"a","supportedGenerationMethods":1}]}`)
	skip(`{"models":[{"name":"a","supportedGenerationMethods":{}}]}`)
	skip(`{"models":[{"name":["image"],"supportedGenerationMethods":["generateContent"]}]}`)
}

func TestParseModelString(t *testing.T) {
	cases := []struct{ in, p, m string }{
		{"a:b", "a", "b"},
		{"a:b:c", "a", "b:c"},
		{"plugin:x:y:z", "plugin:x:y", "z"},
		{"plugin:x:y:z:w", "plugin:x:y", "z:w"},
		{"plugin:x:y:", "plugin:x:y", ""},
		{"plugin:x:y", "", ""},
		{":b", "", ""},
		{"a:", "", ""},
		{"ab", "", ""},
	}
	for _, c := range cases {
		p, m, ok := parseModelString(c.in)
		if c.p == "" || c.m == "" {
			if ok {
				t.Errorf("%q: want null, got %q %q", c.in, p, m)
			}
			continue
		}
		if !ok || p != c.p || m != c.m {
			t.Errorf("%q: %q %q %v", c.in, p, m, ok)
		}
	}
}
