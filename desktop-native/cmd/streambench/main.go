// Command streambench measures what replies streaming into several chats
// at once cost the native Alma UI, in a real window and without a backend:
// one chat on screen and three beside it, each reply growing by a few
// words every 50 ms (the pace of a model's chunks, StreamPerf's yieldGap),
// through the same path as the /ws/threads socket's events. Each phase
// reports the process's CPU (getrusage) and the frames drawn. Run it with
// MYGO_FRAME_STATS=all, which it reads the frames from.
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/app"
)

var frameRe = regexp.MustCompile(`mygo: frame (\d+) took ([\d.]+) ms: build ([\d.]+).*?, layout ([\d.]+), paint ([\d.]+), present ([\d.]+)`)

// frames sums the frames MYGO_FRAME_STATS logs.
type frames struct {
	mu                                   sync.Mutex
	n                                    int
	total, build, layout, paint, present float64
}

func (f *frames) Write(p []byte) (int, error) {
	for _, line := range strings.Split(string(p), "\n") {
		m := frameRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		v := func(i int) float64 { x, _ := strconv.ParseFloat(m[i], 64); return x }
		f.mu.Lock()
		f.n++
		f.total += v(2)
		f.build += v(3)
		f.layout += v(4)
		f.paint += v(5)
		f.present += v(6)
		f.mu.Unlock()
	}
	return len(p), nil
}

func (f *frames) take() (n int, total, build, layout, paint, present float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, total, build, layout, paint, present = f.n, f.total, f.build, f.layout, f.paint, f.present
	f.n, f.total, f.build, f.layout, f.paint, f.present = 0, 0, 0, 0, 0, 0
	return
}

var fr = &frames{}

func cpu() time.Duration {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

func main() {
	log.SetOutput(io.MultiWriter(os.Stderr, fr))
	if os.Getenv("MYGO_FRAME_STATS") != "all" {
		log.Print("streambench: run with MYGO_FRAME_STATS=all to count frames")
	}
	a := app.New()
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Alma stream bench", Width: 1440, Height: 900,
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

var bg = []string{"bg1", "bg2", "bg3"}

func drive(win *mygo.Window, a *app.App) {
	done := make(chan struct{})
	win.Update(func() {
		// STREAMBENCH_FPS: what a streaming reply asks for (sfStreamFPS);
		// 0 is the display's rate, as before it was capped.
		if v, err := strconv.ParseFloat(os.Getenv("STREAMBENCH_FPS"), 32); err == nil {
			a.BenchStreamFPS(float32(v))
		}
		a.BenchLoad(40)
		a.BenchEndStream()
		for _, id := range bg {
			a.BenchAddThread(id, 20)
		}
		close(done)
	})
	<-done
	time.Sleep(3 * time.Second)
	secs := 10 * time.Second
	if v, err := time.ParseDuration(os.Getenv("STREAMBENCH_PHASE")); err == nil {
		secs = v
	}
	var results []string
	run := func(name string, threads []string) {
		results = append(results, phase(a, name, threads, secs))
	}
	run("idle", nil)
	run("3 background", bg)
	run("1 on screen", []string{"bench"})
	run("on screen + 3 background", append([]string{"bench"}, bg...))
	// Again, so the chat on screen is as long as in the phase before:
	// what the background's replies add to the frames of the one on screen.
	run("1 on screen, again", []string{"bench"})
	log.Print("streambench: results\n" + strings.Join(results, "\n"))
	mygo.App.Quit()
}

var depth = 1000

// phase streams into threads for d and returns a line of what it cost.
func phase(a *app.App, name string, threads []string, d time.Duration) string {
	words := app.BenchWords()
	ids := make([]string, len(threads))
	for i, t := range threads {
		ids[i] = fmt.Sprintf("%s-%d", t, depth)
		a.BenchSocketStart(t, ids[i], depth)
		depth += 2
	}
	time.Sleep(300 * time.Millisecond)
	fr.take()
	if dir := os.Getenv("STREAMBENCH_PROFILE"); dir != "" {
		f, err := os.Create(filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".pprof"))
		if err == nil {
			_ = pprof.StartCPUProfile(f)
			defer func() { pprof.StopCPUProfile(); f.Close() }()
		}
	}
	c0, t0 := cpu(), time.Now()
	var wg sync.WaitGroup
	for i, t := range threads {
		wg.Add(1)
		go func(i int, t, id string) {
			defer wg.Done()
			// Spread the threads' chunks over the 50 ms, as models' do.
			time.Sleep(time.Duration(i) * 50 * time.Millisecond / time.Duration(len(threads)))
			tick := time.NewTicker(50 * time.Millisecond)
			defer tick.Stop()
			seq, w := 0, i*7
			for time.Since(t0) < d {
				<-tick.C
				seq++
				var sb strings.Builder
				for k := 0; k < 3; k++ {
					sb.WriteString(words[w%len(words)])
					w++
				}
				a.BenchSocketDelta(t, id, seq, sb.String())
			}
		}(i, t, ids[i])
	}
	if len(threads) == 0 {
		time.Sleep(d)
	}
	wg.Wait()
	wall := time.Since(t0)
	used := cpu() - c0
	n, total, build, layout, paint, present := fr.take()
	for _, t := range threads {
		a.BenchSocketEnd(t)
	}
	time.Sleep(1500 * time.Millisecond)
	avg := func(x float64) float64 {
		if n == 0 {
			return 0
		}
		return x / float64(n)
	}
	return fmt.Sprintf("%-26s cpu %5.1f%%  frames %4d (%5.1f/s)  frame avg %.2f ms (build %.2f, layout %.2f, paint %.2f, present %.2f)",
		name, 100*used.Seconds()/wall.Seconds(), n, float64(n)/wall.Seconds(), avg(total), avg(build), avg(layout), avg(paint), avg(present))
}
