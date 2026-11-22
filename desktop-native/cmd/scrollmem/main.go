//go:build darwin

// Command scrollmem scrolls a long chat of many tool calls (the shape of
// Discord: Sloan's, 75 messages and ~3,600 parts) top to bottom and back
// in a real window, a few times, and logs the process's physical
// footprint after each pass: it should level off, not keep growing.
package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/app"
)

var procPidRusage func(pid, flavor int32, buf unsafe.Pointer) int32

// footprint is the process's physical footprint in MB (what Activity
// Monitor shows as Memory), from rusage_info_v2.ri_phys_footprint.
func footprint() float64 {
	var info [512]byte
	if procPidRusage == nil || procPidRusage(int32(os.Getpid()), 2, unsafe.Pointer(&info[0])) != 0 {
		return -1
	}
	return float64(binary.LittleEndian.Uint64(info[72:])) / (1 << 20)
}

func main() {
	if lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
		purego.RegisterLibFunc(&procPidRusage, lib, "proc_pid_rusage")
	}
	app.BenchRails = os.Getenv("RAILS") != ""
	a := app.New()
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Alma scroll memory", Width: 1440, Height: 900,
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

func mem(what string) {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	log.Printf("scrollmem: %-8s footprint=%7.1fMB heapInuse=%6.1fMB", what, footprint(), float64(ms.HeapInuse)/(1<<20))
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
	time.Sleep(time.Second)
	mem("start")
	snap := thread("big")
	step(func() { a.BenchOpen(snap) })
	time.Sleep(2 * time.Second)
	for i := 0; ; i++ {
		var off, content, view float64
		step(func() { off, content, view = a.BenchScrollBy(0) })
		if content > view && view > 0 {
			break
		}
		if i == 600 {
			log.Printf("scrollmem: the chat never laid out: offset %.0f content %.0f viewport %.0f", off, content, view)
			mygo.App.Quit()
			return
		}
	}
	mem("open")
	passes, _ := strconv.Atoi(os.Getenv("PASSES"))
	if passes <= 0 {
		passes = 6
	}
	dy, _ := strconv.ParseFloat(os.Getenv("DY"), 64)
	if dy <= 0 {
		dy = 80
	}
	for p := 0; p < passes; p++ {
		start := time.Now()
		frames := 0
		var content float64
		for _, dir := range []float64{-1, 1} {
			for {
				var off, view float64
				step(func() { off, content, view = a.BenchScrollBy(dir * dy) })
				frames++
				if dir < 0 && off <= 0 || dir > 0 && off >= content-view-1 || frames > 60000 {
					break
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
		mem(fmt.Sprintf("pass %d", p))
		if dir := os.Getenv("HEAPPROF"); dir != "" {
			if f, err := os.Create(fmt.Sprintf("%s/heap%d.pb.gz", dir, p)); err == nil {
				pprof.WriteHeapProfile(f)
				f.Close()
			}
		}
		if os.Getenv("FOOTPRINT") != "" && (p == 0 || p == passes-1) {
			out, _ := exec.Command("footprint", strconv.Itoa(os.Getpid())).CombinedOutput()
			log.Printf("scrollmem: footprint after pass %d:\n%s", p, out)
		}
		log.Printf("scrollmem: pass %d: %d frames in %v, content %.0fpt", p, frames, time.Since(start).Round(time.Millisecond), content)
	}
	time.Sleep(4 * time.Second) // the renderer trims after 2s idle
	mem("idle")
	mygo.App.Quit()
}

// thread is a chat of 37 turns whose replies make ~1,960 tool calls, up
// to 155 a reply and most in the last, with reasoning between them.
func thread(tid string) *api.ThreadWithMessages {
	s := &api.ThreadWithMessages{Thread: api.Thread{ID: tid, Title: "Big", UpdatedAt: time.Now().UTC().Format(time.RFC3339)}}
	line := "\tif err := doSomething(ctx, value); err != nil { return fmt.Errorf(\"wrap: %w\", err) }\n"
	tools := 0
	add := func(m map[string]any) {
		b, _ := json.Marshal(m)
		var d api.Message
		if err := json.Unmarshal(b, &d); err != nil {
			panic(err)
		}
		s.Messages = append(s.Messages, d)
	}
	for i := 0; i < 37; i++ {
		add(map[string]any{"id": fmt.Sprintf("u%d", i), "threadId": tid, "metadata": map[string]any{"depth": 2 * i},
			"message": map[string]any{"id": fmt.Sprintf("u%d", i), "role": "user", "parts": []any{map[string]any{"type": "text", "text": fmt.Sprintf("Question %d", i)}}}})
		n := 50
		if i == 20 {
			n = 155
		}
		if i == 36 {
			n = 1962 - tools
		}
		var parts []any
		task := fmt.Sprintf("task%d", i)
		for k := 0; k < n; k++ {
			if k%6 == 0 {
				parts = append(parts, map[string]any{"type": "reasoning", "state": "done", "text": "Let me look at the next file.",
					"reasoningDurationMs": 1200, "providerMetadata": map[string]any{"anthropic": map[string]any{"signature": strings.Repeat("Sig", 100)}}})
			}
			p := map[string]any{"type": "tool-Read", "toolCallId": fmt.Sprintf("r%d-%d", i, k), "state": "output-available",
				"input": map[string]any{"file_path": fmt.Sprintf("/src/pkg/file%d.go", k)}, "startedAt": 1.7e12, "durationMs": 40}
			lines := 36
			if k == 3 {
				lines = 400
			}
			var b strings.Builder
			for l := 0; l < lines; l++ {
				fmt.Fprintf(&b, "%6d\t%s", l+1, line)
			}
			p["output"] = b.String()
			if os.Getenv("REAL") != "" {
				realPart(p, i, k, line)
			}
			if i%5 == 0 && k > n/2 {
				p["parentToolCallId"] = task
			}
			if k == n/2 && i%5 == 0 {
				p = map[string]any{"type": "tool-Task", "toolCallId": task, "state": "output-available",
					"input": map[string]any{"description": "explore", "prompt": "look around"}, "output": "done"}
			}
			parts = append(parts, p)
			tools++
		}
		var md strings.Builder
		fmt.Fprintf(&md, "## Answer %d\n\nHere is the **plan** for step %d, with `inline code` and a [link](https://example.com/%d).\n\n", i, i, i)
		for k := 0; k < 4; k++ {
			fmt.Fprintf(&md, "%d. Item %d of turn %d: lorem ipsum dolor sit amet, consectetur adipiscing elit.\n", k+1, k, i)
		}
		md.WriteString("\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```go\nfunc main() {\n\tfmt.Println(1)\n}\n```\n")
		if os.Getenv("REAL") != "" {
			for b := 0; b < 3; b++ {
				fmt.Fprintf(&md, "\n```%s\n", []string{"go", "ts", "python"}[b])
				for l := 0; l < 60; l++ {
					fmt.Fprintf(&md, "const v%d_%d_%d = compute(%d, \"s%d\") // note %d\n", i, b, l, l, l, l*i)
				}
				md.WriteString("```\n")
			}
		}
		parts = append(parts, map[string]any{"type": "text", "state": "done", "text": md.String()})
		add(map[string]any{"id": fmt.Sprintf("a%d", i), "threadId": tid, "metadata": map[string]any{"depth": 2*i + 1},
			"message": map[string]any{"id": fmt.Sprintf("a%d", i), "role": "assistant", "parts": parts}})
	}
	return s
}

// realPart turns p into the tool a real agent turn calls at k: Edits with
// diffs of hundreds of lines, Bash with 5–50 KB of output, Writes, Greps.
func realPart(p map[string]any, i, k int, line string) {
	block := func(n, salt int) string {
		var b strings.Builder
		for l := 0; l < n; l++ {
			fmt.Fprintf(&b, "func f%d_%d_%d(x int) int { return x*%d + %d } // %s\n", i, k, l, l+salt, salt, strings.Repeat("z", (l*7+salt)%40))
		}
		return b.String()
	}
	switch k % 10 {
	case 1, 4, 8: // Edit
		n := 50 + (i*31+k*17)%300
		p["type"] = "tool-Edit"
		p["input"] = map[string]any{"file_path": fmt.Sprintf("/src/pkg/e%d_%d.go", i, k), "old_string": block(n, 1), "new_string": block(n+(k%7), 2)}
		p["output"] = "The file has been updated."
	case 2, 6, 9: // Bash
		size := 5<<10 + ((i*131+k*71)%46)<<10
		var b strings.Builder
		for l := 0; b.Len() < size; l++ {
			fmt.Fprintf(&b, "=== RUN   TestThing%d_%d_%d\n--- PASS: TestThing%d (0.%02ds)\n", i, k, l, l, l%100)
		}
		o, _ := json.Marshal(map[string]string{"stdout": b.String(), "stderr": ""})
		p["type"] = "tool-Bash"
		p["input"] = map[string]any{"command": fmt.Sprintf("go test ./pkg%d/... -run Thing%d -v", i, k)}
		p["output"] = json.RawMessage(o)
	case 5: // Write
		p["type"] = "tool-Write"
		p["input"] = map[string]any{"file_path": fmt.Sprintf("/src/pkg/w%d_%d.go", i, k), "content": block(80+(k%120), 3)}
		p["output"] = "File created successfully."
	case 7: // Grep
		p["type"] = "tool-Grep"
		p["input"] = map[string]any{"pattern": fmt.Sprintf("Thing%d", k)}
	}
}
