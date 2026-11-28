// Command fakecu stands in for the Alma Computer Use helper in the
// contract tests (ALMA_TEST_COMPUTER_USE_HELPER): `fakecu daemon --socket P
// --idle-seconds N` serves the daemon's NDJSON protocol on P without
// touching the desktop. Each request is answered with {cmd, args}, after an
// event line, unless args.fake asks for something else:
//
//	"nodata"       {"ok":true} with no data
//	"error:<json>" {"ok":false<json>}, e.g. `error:,"error":{"code":"x"}`
//	"close"        the connection is dropped unanswered
//
// "shutdown" answers and exits, as the helper does.
//
// With ALMA_TEST_FAKECU_FRAMES set to a folder, the daemon also stands in
// for the display: "shot_display" copies <folder>/current.jpg to args.out
// and answers {path, width, height}; "permissions" holds both grants; and
// each daemon start, connection and command is appended to <folder>/log
// ("start <pid>", "conn <pid>", "cmd <name> <pid>").
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image/jpeg"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	frames = os.Getenv("ALMA_TEST_FAKECU_FRAMES")
	logMu  sync.Mutex
)

func note(line string) {
	if frames == "" {
		return
	}
	logMu.Lock()
	defer logMu.Unlock()
	f, err := os.OpenFile(filepath.Join(frames, "log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, line+" "+strconv.Itoa(os.Getpid()))
}

// shot copies the current frame to out.
func shot(args json.RawMessage) (string, bool) {
	var a struct {
		Out string `json:"out"`
	}
	_ = json.Unmarshal(args, &a)
	b, err := os.ReadFile(filepath.Join(frames, "current.jpg"))
	if err != nil {
		return `,"error":{"code":"capture_failed","message":"no frame"}`, false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || a.Out == "" || os.WriteFile(a.Out, b, 0o644) != nil {
		return `,"error":{"code":"capture_failed","message":"bad frame"}`, false
	}
	p, _ := json.Marshal(a.Out)
	return `{"path":` + string(p) + `,"width":` + strconv.Itoa(cfg.Width) + `,"height":` + strconv.Itoa(cfg.Height) + `}`, true
}

func main() {
	if len(os.Args) < 2 || os.Args[1] != "daemon" {
		fmt.Fprintln(os.Stderr, "usage: fakecu daemon --socket P [--idle-seconds N]")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("daemon", flag.ExitOnError)
	sock := fs.String("socket", "", "socket path")
	idle := fs.Int("idle-seconds", 600, "idle timeout")
	_ = fs.Parse(os.Args[2:])
	_ = os.Remove(*sock)
	note("start")
	ln, err := net.Listen("unix", *sock)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakecu:", err)
		os.Exit(1)
	}
	var last atomic.Int64
	last.Store(time.Now().Unix())
	go func() {
		for range time.Tick(time.Second) {
			if time.Now().Unix()-last.Load() > int64(*idle) {
				os.Exit(0)
			}
		}
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			os.Exit(1)
		}
		go serve(c, &last)
	}
}

func serve(c net.Conn, last *atomic.Int64) {
	defer c.Close()
	note("conn")
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		last.Store(time.Now().Unix())
		var req struct {
			ID   json.RawMessage `json:"id"`
			Cmd  json.RawMessage `json:"cmd"`
			Args json.RawMessage `json:"args"`
		}
		if json.Unmarshal(line, &req) != nil {
			continue
		}
		var cmd string
		_ = json.Unmarshal(req.Cmd, &cmd)
		var opts struct {
			Fake string `json:"fake"`
		}
		_ = json.Unmarshal(req.Args, &opts)
		id := string(req.ID)
		note("cmd " + cmd)
		var out string
		switch {
		case frames != "" && cmd == "shot_display":
			if data, ok := shot(req.Args); ok {
				out = `{"id":` + id + `,"ok":true,"data":` + data + `}`
			} else {
				out = `{"id":` + id + `,"ok":false` + data + `}`
			}
		case frames != "" && cmd == "permissions":
			out = `{"id":` + id + `,"ok":true,"data":{"accessibility":true,"screen_recording":true}}`
		case cmd == "shutdown":
			c.Write([]byte(`{"id":` + id + `,"ok":true,"data":{}}` + "\n"))
			os.Exit(0)
		case opts.Fake == "nodata":
			out = `{"id":` + id + `,"ok":true}`
		case opts.Fake == "close":
			return
		case strings.HasPrefix(opts.Fake, "error:"):
			out = `{"id":` + id + `,"ok":false` + strings.TrimPrefix(opts.Fake, "error:") + `}`
		default:
			args := string(req.Args)
			if args == "" {
				args = "null"
			}
			out = `{"evt":true,"topic":"appshot.monitor","payload":{}}` + "\n" +
				`{"id":` + id + `,"ok":true,"data":{"cmd":` + string(req.Cmd) + `,"args":` + args + `}}`
		}
		c.Write([]byte(out + "\n"))
	}
}
