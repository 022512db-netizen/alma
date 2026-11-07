package app

// The Prompt Apps runner's result image menu (PromptAppRunnerContent's
// imageMenuPortal): the blurred bzMenu at the pointer, 8 below it, with
// Copy Image, Open in Preview and Save Image.

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type bzPaMenuState struct {
	menu bzMenu
	url  string // the image the open menu is for
}

var (
	bzPaMenusMu sync.Mutex
	bzPaMenus   = map[*qwPaRunner]*bzPaMenuState{}
)

func (r *qwPaRunner) bzPaMenuS() *bzPaMenuState {
	bzPaMenusMu.Lock()
	defer bzPaMenusMu.Unlock()
	s := bzPaMenus[r]
	if s == nil {
		s = &bzPaMenuState{}
		bzPaMenus[r] = s
	}
	return s
}

// bzPaImageMenu opens the menu on a right-click of img and draws it while
// it is open for this image.
func (r *qwPaRunner) bzPaImageMenu(c *ui.Context, p *theme.Palette, img ui.Element, pic *qwPaPic, u, filename string) {
	s := r.bzPaMenuS()
	if img.RightClicked() {
		bb := img.Bounds()
		x, y, _ := img.PointerPosition()
		svc := c.Services()
		open := func() {
			r.main.gwOpenLightbox([]api.GwImage{{ID: u, MediaType: "image/png", Filename: filename, URL: u}}, 0)
		}
		s.url = u
		s.menu.show(bzMenuBlur, bb.X+x, bb.Y+y, ui.Rect{}, []bzMenuItem{
			{icon: bzICopy, label: i18n.T("chat.imageMenu.copyImage", "Copy Image"), run: func() {
				if pic.data != nil {
					st := &cvTeamState{}
					st.img.svc = svc
					r.child.cvTeamLightboxCopy(st, pic.data)
				}
			}},
			{icon: bzIExternalLink, label: i18n.T("chat.imageMenu.openImage", "Open in Preview"), run: open},
			{icon: bzISave, label: i18n.T("chat.imageMenu.saveImage", "Save Image"), run: func() {
				if pic.data != nil {
					r.child.cvTeamLightboxDownload(&cvTeamLbImg{url: u, filename: filename}, pic.data)
				}
			}},
		})
	}
	if s.url == u {
		s.menu.draw(c, p, "bz-pa-img-menu")
	}
}
