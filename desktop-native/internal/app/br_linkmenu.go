package app

// Link items of the context menu: setupContextMenu (electron/main.ts)
// puts "Open Link" (shell.openExternal) and "Copy Link" (the clipboard),
// then a separator, before the text items when the click is on a link.
// mygo's ui.LinkMenu (third_party/mygo/ui/link_menu.go) gives them to the
// menu of any ui.Link, and of markdown links, which set their target.

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// brLinkOpen and brLinkCopy act on the link; tests replace them.
var (
	brLinkOpen = openExternal
	brLinkCopy = func(url string) {
		if !mygo.App.IsReady() {
			return
		}
		if err := mygo.Clipboard.Write(transfer.TextData(url)); err != nil {
			log.Printf("copy link: %v", err)
		}
	}
)

// brLinkMenu sets ui.LinkMenu (menusContextMenu calls it).
func brLinkMenu() {
	ui.LinkMenu = func(url string) []ui.LinkMenuItem {
		return []ui.LinkMenuItem{
			{Label: "Open Link", Run: func() { brLinkOpen(url) }},
			{Label: "Copy Link", Run: func() { brLinkCopy(url) }},
		}
	}
}
