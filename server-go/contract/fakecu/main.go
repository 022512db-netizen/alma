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
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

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
		var out string
		switch {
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
