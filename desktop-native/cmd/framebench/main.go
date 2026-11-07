// Command framebench drives the native Alma UI in a real window: it opens
// a 120-message chat, streams a reply one word a frame, then scrolls the
// whole chat a message a frame. Run it with MYGO_FRAME_STATS=all and read
// the frame times it logs.
package main

import (
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/app"
)

func main() {
	a := app.New()
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Alma frame bench", Width: 1440, Height: 900,
			TitleBarStyle: mygo.TitleBarHidden,
			Content:       ui.View(a.View),
		})
		a.Attach(win)
		go drive(win, a)
	})
	if err := mygo.App.Run(); err != nil {
		log.Println(err)
		os.Exit(1)
	}
}

func drive(win *mygo.Window, a *app.App) {
	tick := time.NewTicker(time.Second / 120)
	defer tick.Stop()
	step := func(fn func()) {
		<-tick.C
		done := make(chan struct{})
		win.Update(func() { fn(); close(done) })
		<-done
	}
	step(func() { a.BenchLoad(60) })
	time.Sleep(1500 * time.Millisecond)
	log.Print("framebench: stream start")
	for i, w := range app.BenchWords() {
		seq, w := i+1, w
		step(func() { a.BenchStream(seq, w) })
	}
	step(a.BenchEndStream)
	time.Sleep(500 * time.Millisecond)
	log.Print("framebench: scroll start")
	var n int
	step(func() { n = a.BenchRows() })
	for r := n - 1; r >= 0; r-- {
		r := r
		step(func() { a.BenchScrollTo(r) })
	}
	time.Sleep(300 * time.Millisecond)
	log.Print("framebench: done")
	mygo.App.Quit()
}
