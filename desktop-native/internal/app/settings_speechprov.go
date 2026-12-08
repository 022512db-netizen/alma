package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Cloud speech providers (electron/speech): Deepgram, Soniox, Qwen
// (DashScope) and Doubao (Volcengine), for Speech Input (whisper.provider)
// and Read Aloud (tts.provider). Their keys and options live once in
// speechProviders.<id>, shared by both pages:
//
//	{ apiKey, appId (doubao), region (dashscope: cn | intl),
//	  sttModel, ttsModel, ttsVoice, ttsResource (doubao) }
//
// A page shows the key (and Doubao's App ID); the model, voice and region
// fold under Advanced, with the server's default as each placeholder.

type speechProvider struct {
	id, labelKey, label string
	// The Advanced fields each direction uses, with the server's defaults.
	sttModel, ttsModel, ttsVoice string
}

var speechProviders = []speechProvider{
	{id: "deepgram", label: "Deepgram", sttModel: "nova-3", ttsVoice: "aura-2-thalia-en"},
	{id: "soniox", label: "Soniox", sttModel: "stt-async-v6", ttsModel: "tts-rt-v2", ttsVoice: "Adrian"},
	{id: "dashscope", labelKey: "settings.speechProviders.dashscope", label: "Qwen (DashScope)",
		sttModel: "qwen3-asr-flash", ttsModel: "qwen3-tts-flash", ttsVoice: "Cherry"},
	{id: "doubao", labelKey: "settings.speechProviders.doubao", label: "Doubao (Volcengine)", ttsVoice: "zh_female_vv_uranus_bigtts"},
}

// speechCloudProvider reports whether id names a cloud speech provider.
func speechCloudProvider(id string) bool {
	_, ok := speechProviderByID(id)
	return ok
}

func speechProviderByID(id string) (speechProvider, bool) {
	for _, sp := range speechProviders {
		if sp.id == id {
			return sp, true
		}
	}
	return speechProvider{}, false
}

func (sp speechProvider) name() string {
	if sp.labelKey == "" {
		return sp.label
	}
	return i18n.T(sp.labelKey, sp.label)
}

// speechProviderOpts are the picker's choices: first the on-device one.
func speechProviderOpts(first selOpt) []selOpt {
	opts := []selOpt{first}
	for _, sp := range speechProviders {
		opts = append(opts, selOpt{sp.id, sp.name()})
	}
	return opts
}

// speechKeyReady reports whether provider id has its key set.
func (s *settingsWindow) speechKeyReady(id string) bool {
	return strings.TrimSpace(s.str("speechProviders."+id+".apiKey")) != ""
}

// speechField is a row whose control is an input bound to path.
func (s *settingsWindow) speechField(c *ui.Context, p *theme.Palette, title, path, placeholder string, password bool) ui.Element {
	return sRowOf(c.Key(path), p, sRowSpec{title: title, control: func() {
		ui.Column(c).Width(240).AlignItems(ui.Stretch).Children(func() {
			s.netSInput(c, p, path, placeholder, password, true)
		})
	}})
}

// speechKeyRows are the provider's key, and Doubao's App ID.
func (s *settingsWindow) speechKeyRows(c *ui.Context, p *theme.Palette, sp speechProvider, anchor string) {
	T := i18n.T
	prefix := "speechProviders." + sp.id
	key := T("settings.speechProviders.apiKey", "API Key")
	a2Mark(c, p, anchor, s.speechField(c, p, key, prefix+".apiKey", key, true))
	if sp.id == "doubao" {
		s.speechField(c, p, T("settings.speechProviders.appId", "App ID"), prefix+".appId", T("settings.speechProviders.optional", "Optional"), false)
	}
}

// speechAdvanced is the page's Advanced fold for the provider: the model
// (and voice) of this direction, and DashScope's region.
func (s *settingsWindow) speechAdvanced(c *ui.Context, p *theme.Palette, page string, sp speechProvider, tts bool) {
	T := i18n.T
	prefix := "speechProviders." + sp.id
	sAdvanced(c, p, page+"-"+sp.id, nil, func() {
		model, modelPath := sp.sttModel, prefix+".sttModel"
		if tts {
			model, modelPath = sp.ttsModel, prefix+".ttsModel"
		}
		if model != "" {
			s.speechField(c, p, T("settings.speechProviders.model", "Model"), modelPath, model, false)
		}
		if tts && sp.ttsVoice != "" {
			s.speechField(c, p, T("settings.speechProviders.voice", "Voice"), prefix+".ttsVoice", sp.ttsVoice, false)
		}
		if tts && sp.id == "doubao" {
			s.speechField(c, p, T("settings.speechProviders.resource", "Resource ID"), prefix+".ttsResource", T("settings.speechProviders.auto", "Auto"), false)
		}
		if sp.id == "dashscope" {
			region := s.str(prefix + ".region")
			if region != "intl" {
				region = "cn"
			}
			sRowOf(c.Key("region"), p, sRowSpec{title: T("settings.speechProviders.region", "Region"), control: func() {
				if v, ok := s.rowSelect(c, p, page+"-dashscope-region", region, []selOpt{
					{"cn", T("settings.speechProviders.regionCn", "China (Beijing)")},
					{"intl", T("settings.speechProviders.regionIntl", "International (Singapore)")},
				}); ok {
					s.set(prefix+".region", v)
				}
			}})
		}
	})
}

// ttsCloudProvider is the Read Aloud provider when tts.provider names a
// cloud one ("" for the on-device voice).
func (s *settingsWindow) ttsCloudProvider() string {
	if id := s.str("tts.provider"); speechCloudProvider(id) {
		return id
	}
	return ""
}

// ttsPickProvider writes tts.provider. The on-device choice puts back the
// provider that was there before a cloud one (tts.deviceProvider), so the
// on-device and legacy settings read as they did.
func ttsPickProvider(s *settingsWindow, id string) {
	cur := s.str("tts.provider")
	if id == "" {
		prev := s.str("tts.deviceProvider")
		if prev == "" {
			prev = "elevenlabs"
		}
		gc1TtsSet(s, map[string]any{"provider": prev, "deviceProvider": nil})
		return
	}
	up := map[string]any{"provider": id}
	if !speechCloudProvider(cur) && cur != "" {
		up["deviceProvider"] = cur
	}
	gc1TtsSet(s, up)
}
