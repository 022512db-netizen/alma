package app

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mzBgAgentsCount is runningBackgroundAgents: the subagent runs of m's
// Task calls still streaming after the reply finished.
func (a *App) mzBgAgentsCount(m *api.Message) int {
	calls := map[string]bool{}
	for i := range m.Message.Parts {
		if pt := &m.Message.Parts[i]; pt.IsTool() && msgToolName(pt) == "Task" {
			calls[pt.ToolCallID] = true
		}
	}
	if len(calls) == 0 {
		return 0
	}
	a.msgSubEnsure(m.ThreadID)
	n := 0
	for _, r := range a.msgTools().subs {
		if r.streaming && (r.parentMessageID == m.ID || calls[r.parentToolCallID]) {
			n++
		}
	}
	return n
}

// mzBgAgents is the footer's first item while background agents run, in
// place of Worked for (ChatMessageCard's toolbar row: flex shrink-0
// items-center gap-1.5 text-xs text-muted-foreground, a size-3.5
// spinning Loader2). It reports whether it drew.
func (a *App) mzBgAgents(c *ui.Context, p *theme.Palette, m *api.Message) bool {
	n := a.mzBgAgentsCount(m)
	if n == 0 {
		return false
	}
	ui.Row(c).Gap(4.875).AlignItems(ui.Center).Shrink(0).Children(func() {
		msgSpin(c, 11.375, p.MutedForeground)
		ui.Text(c, msgPlural("chat.backgroundAgentsRunning", "{{count}} agent still running in the background · continues automatically when it finishes", "{{count}} agents still running in the background · continues automatically when they finish", n)).
			FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).NoWrap()
	})
	return true
}

type mzImgEntry struct {
	n  int
	pl *msgToolImagePayload
}

// mzToolImagesOf is msgToolImages for a part, kept while its output holds.
func (a *App) mzToolImagesOf(pt *api.Part) *msgToolImagePayload {
	if len(pt.Output) == 0 || pt.Output[0] != '{' {
		return nil
	}
	s := a.mzS()
	if s.imgs == nil {
		s.imgs = map[string]*mzImgEntry{}
	}
	k := pt.ToolCallID
	if e := s.imgs[k]; e != nil && e.n == len(pt.Output) {
		return e.pl
	}
	e := &mzImgEntry{n: len(pt.Output), pl: msgToolImages(pt.Output)}
	s.imgs[k] = e
	return e.pl
}

// mzSegImages is the images of an activity segment's tool results, under
// the segment and never folded away (ChatMessageCard's segmentImages:
// max-w-full max-h-[60vh] rounded-lg border, a click opens the lightbox),
// leaving out a Read of an image the message also sent.
func (a *App) mzSegImages(c *ui.Context, p *theme.Palette, ts *threadState, m *api.Message, g *msgGroup) {
	var sent map[string]bool
	type img struct {
		key string
		u   string
	}
	var imgs []img
	for _, ph := range g.phases {
		for _, i := range ph.items {
			pt := &m.Message.Parts[i]
			if !pt.IsTool() {
				continue
			}
			pl := a.mzToolImagesOf(pt)
			if pl == nil {
				continue
			}
			if sent == nil {
				sent = map[string]bool{}
				for k := range m.Message.Parts {
					fp := &m.Message.Parts[k]
					if fp.Type == "file" && strings.HasPrefix(fp.MediaType, "image/") && fp.Filename != "" {
						sent[strings.ToLower(fp.Filename)] = true
					}
				}
			}
			var in struct {
				FilePath string `json:"file_path"`
			}
			_ = json.Unmarshal(pt.Input, &in)
			if in.FilePath != "" && sent[strings.ToLower(path.Base(in.FilePath))] {
				continue
			}
			for k, im := range pl.images {
				imgs = append(imgs, img{fmt.Sprint(pt.ToolCallID, ":", k), im.url})
			}
		}
	}
	if len(imgs) == 0 {
		return
	}
	_, wh := c.Size()
	ui.Column(c).Gap(6.5).AlignItems(ui.Start).MaxWidthPercent(100).Children(func() {
		urls := make([]string, len(imgs))
		for i, im := range imgs {
			urls[i] = im.u
		}
		tid := ""
		if ts != nil {
			tid = ts.id
		}
		for i, im := range imgs {
			ui.Column(c.Key("mzimg:" + im.key)).AlignItems(ui.Start).MaxWidthPercent(100).Children(func() {
				a.msgImage(c, p, ts, im.u, "", wh*.6, 8.125, true, msgImgSetOf(urls, i, tid))
			})
		}
	})
}

// mzToolImagesCaption is ToolOutput with suppressImages: the images are
// under the segment, so the open row keeps only the caption.
func (a *App) mzToolImagesCaption(c *ui.Context, p *theme.Palette, img *msgToolImagePayload) {
	if img.caption == "" {
		return
	}
	ui.Column(c).Padding(13).Gap(6.5).Children(func() {
		a.msgSectionTitle(c, p, "toolBlock.result", "Result")
		ui.Text(c, img.caption).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Selectable().
			Padding(9.75, 13).Radius(radiusMd).Border(1, p.Muted).Background(p.Muted.Alpha(.4))
	})
}
