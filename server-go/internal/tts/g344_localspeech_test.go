package tts

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/speechtext"
)

// g344Worker is a fake MLX speech worker: pipes and a goroutine, never a
// real python.
type g344Worker struct {
	mu     sync.Mutex
	spawns [][]string
	envs   [][]string
	texts  []string
	kills  int
	procs  []*g344Proc
	// fatal: the load fails with it; silent: the model never loads.
	fatal  string
	silent bool
	// fail: every sentence fails with it; hang: no sentence is answered.
	fail string
	hang bool
	// exit: the worker exits with this code on the next sentence.
	exit int
}

type g344Proc struct {
	inR    *io.PipeReader
	outW   *io.PipeWriter
	errW   *io.PipeWriter
	done   chan struct{}
	code   int
	killed bool
	once   sync.Once
}

func (p *g344Proc) end(code int, killed bool) {
	p.once.Do(func() {
		p.code, p.killed = code, killed
		_ = p.inR.Close()
		_ = p.errW.Close()
		_ = p.outW.Close()
		close(p.done)
	})
}

func (f *g344Worker) spawn(name string, args, env []string) (*WorkerProc, error) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	p := &g344Proc{inR: inR, outW: outW, errW: errW, done: make(chan struct{})}
	f.mu.Lock()
	f.spawns = append(f.spawns, append([]string{name}, args...))
	f.envs = append(f.envs, env)
	f.procs = append(f.procs, p)
	fatal, silent := f.fatal, f.silent
	f.mu.Unlock()
	go func() {
		send := func(v any) {
			b, _ := json.Marshal(v)
			_, _ = outW.Write(append(b, '\n'))
		}
		_, _ = outW.Write([]byte("not json\n\n"))
		switch {
		case fatal != "":
			send(map[string]any{"event": "fatal", "error": fatal})
			p.end(1, false)
			return
		case !silent:
			send(map[string]any{"event": "ready", "sampleRate": 1000})
		}
		sc := bufio.NewScanner(inR)
		for sc.Scan() {
			var req struct {
				ID   int    `json:"id"`
				Text string `json:"text"`
			}
			_ = json.Unmarshal(sc.Bytes(), &req)
			f.mu.Lock()
			f.texts = append(f.texts, req.Text)
			failMsg, hang, exit := f.fail, f.hang, f.exit
			f.mu.Unlock()
			switch {
			case exit != 0:
				_, _ = errW.Write([]byte("a\nb\nc\nTraceback: boom\n"))
				p.end(exit, false)
				return
			case hang:
			case failMsg != "":
				send(map[string]any{"id": req.ID, "ok": false, "error": failMsg})
			default:
				send(map[string]any{"id": req.ID, "ok": true, "sampleRate": 1000, "pcm": g344PCM(100, 0.5)})
			}
		}
		p.end(0, false) // stdin closed: the worker's loop ends
	}()
	return &WorkerProc{In: inW, Out: outR, Err: errR,
		Wait: func() (int, bool) {
			<-p.done
			return p.code, !p.killed
		},
		Kill: func() {
			f.mu.Lock()
			f.kills++
			f.mu.Unlock()
			p.end(0, true)
		}}, nil
}

func (f *g344Worker) count() (spawns, kills int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.spawns), f.kills
}

func g344PCM(n int, v float32) string {
	b := make([]byte, n*4)
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(v))
	}
	return base64.StdEncoding.EncodeToString(b)
}

type g344Env struct {
	*env
	w     *g344Worker
	now   time.Time
	cloud bool
	res   string
}

// g344Setup: Apple Silicon, the native bundle (no sherpa), CosyVoice 2
// installed and chosen, no cloud voice; everything in a temp home.
func g344Setup(t *testing.T) *g344Env {
	t.Helper()
	t.Setenv("ALMA_NODE_SPEECH_RUNTIME", "")
	e := &g344Env{env: newEnv(t), w: &g344Worker{}, now: time.Unix(1_800_000_000, 0)}
	e.res = filepath.Join(e.node.resource, "tts", "mlx")
	write(t, filepath.Join(e.res, "mlx_tts_worker.py"), "")
	write(t, filepath.Join(e.res, "voices", "zh-female.wav"), "RIFF")
	write(t, filepath.Join(e.res, "voices", "zh-female.txt"), " 你好 \n")
	mlx := e.tts("mlx")
	write(t, filepath.Join(mlx, ".venv", "bin", "python3"), "")
	write(t, filepath.Join(mlx, ".venv", ".deps-installed"), "")
	for _, id := range []string{"cosyvoice2", "cosyvoice3"} {
		en, _ := mlxEngine(id)
		write(t, filepath.Join(mlx, "."+id+"-installed"), "")
		write(t, filepath.Join(hfRepoDir(e.s.mlxHf(), en.Repos[0]), "snapshots", "rev", "w"), "")
	}
	e.settings = `{"tts":{"engine":"cosyvoice2"}}`
	e.s.Local, e.s.Spawn = true, e.w.spawn
	e.s.Now = func() time.Time { return e.now }
	e.s.CloudReady = func(context.Context) (bool, bool) { return e.cloud, true }
	t.Cleanup(func() {
		if l := e.s.speech; l != nil {
			for _, id := range []string{"cosyvoice2", "cosyvoice3", "qwen3"} {
				l.stop(id)
			}
		}
	})
	return e
}

func (e *g344Env) nodeOps() string {
	e.node.mu.Lock()
	defer e.node.mu.Unlock()
	var out []string
	for _, c := range e.node.calls {
		if c != "paths" {
			out = append(out, c)
		}
	}
	e.node.calls = nil
	return strings.Join(out, "|")
}

func g344Wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// g344Samples decodes a WAV this port made.
func g344Samples(t *testing.T, wav []byte) (int, []int16) {
	t.Helper()
	if len(wav) < 44 || string(wav[0:4]) != "RIFF" || string(wav[8:16]) != "WAVEfmt " || string(wav[36:40]) != "data" ||
		binary.LittleEndian.Uint32(wav[4:]) != uint32(len(wav)-8) || binary.LittleEndian.Uint32(wav[40:]) != uint32(len(wav)-44) ||
		binary.LittleEndian.Uint16(wav[20:]) != 1 || binary.LittleEndian.Uint16(wav[22:]) != 1 || binary.LittleEndian.Uint16(wav[34:]) != 16 {
		t.Fatalf("bad WAV header % x", wav[:min(len(wav), 44)])
	}
	rate := int(binary.LittleEndian.Uint32(wav[24:]))
	if binary.LittleEndian.Uint32(wav[28:]) != uint32(rate*2) {
		t.Fatal("byte rate")
	}
	out := make([]int16, (len(wav)-44)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(wav[44+i*2:]))
	}
	return rate, out
}

func (e *g344Env) synth(t *testing.T, text string) []byte {
	t.Helper()
	o := routetest.Obj(t, e.r, "POST", "/api/tts/speech/synthesize", `{"text":`+string(must(json.Marshal(text)))+`}`, 200)
	b, err := base64.StdEncoding.DecodeString(o.Val("audio").(string))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func TestG344ReadsInGo(t *testing.T) {
	e := g344Setup(t)
	e.node.answers = map[string]string{"synthesize": `{"audio":"bm9kZQ=="}`}
	text := "**Hello** there. How are you today?"
	parts := speechtext.Split(text)
	if len(parts) < 2 {
		t.Fatalf("want a multi-sentence fixture, got %q", parts)
	}
	wav := e.synth(t, text)
	if ops := e.nodeOps(); ops != "" {
		t.Fatalf("Node asked: %s", ops)
	}
	rate, s := g344Samples(t, wav)
	// 100 samples a sentence, 150 ms between at 1000 Hz.
	if want := len(parts)*100 + (len(parts)-1)*150; rate != 1000 || len(s) != want {
		t.Fatalf("rate %d, %d samples, want %d", rate, len(s), want)
	}
	// Peak 0.5 → 0.95, 12 ms fades, silence between.
	if s[0] != 0 || s[12] != 31128 || s[50] != s[12] || s[100] != 0 || s[len(s)-1] != 0 {
		t.Fatalf("samples %v … %v", s[:14], s[len(s)-3:])
	}
	if g := s[6]; g < 15000 || g > 16000 {
		t.Fatalf("fade-in midpoint %d", g)
	}
	e.w.mu.Lock()
	spawn, envs, texts := e.w.spawns[0], e.w.envs[0], e.w.texts
	e.w.mu.Unlock()
	en, _ := mlxEngine("cosyvoice2")
	want := []string{e.tts("mlx", ".venv", "bin", "python3"), filepath.Join(e.res, "mlx_tts_worker.py"), "--engine", "cosyvoice2",
		"--model-dir", filepath.Join(hfRepoDir(e.s.mlxHf(), en.Repos[0]), "snapshots", "rev"),
		"--ref-audio", filepath.Join(e.res, "voices", "zh-female.wav"), "--ref-text", "你好"}
	if strings.Join(spawn, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("spawn %q\nwant  %q", spawn, want)
	}
	env := "\x00" + strings.Join(envs, "\x00") + "\x00"
	for _, kv := range []string{"HF_HOME=" + e.s.mlxHf(), "HF_HUB_OFFLINE=1", "PYTHONUNBUFFERED=1", "PYTHONNOUSERSITE=1"} {
		if !strings.Contains(env, "\x00"+kv+"\x00") {
			t.Fatalf("env lacks %s", kv)
		}
	}
	if strings.Join(texts, "|") != strings.Join(parts, "|") {
		t.Fatalf("texts %q, want %q", texts, parts)
	}
	// One worker serves the next message too.
	e.synth(t, "Again.")
	if n, k := e.w.count(); n != 1 || k != 0 {
		t.Fatalf("spawns %d kills %d", n, k)
	}
	// The engine list shows it running.
	e.node.answers["runtime"] = `{"active":"cosyvoice2","running":{"cosyvoice2":false,"cosyvoice3":false,"qwen3":false},"installing":{}}`
	if got := get(t, e.env, "GET", "/api/tts/speech/engines", "", 200); !strings.Contains(got, `{"id":"cosyvoice2","installable":true,"installed":true,"installing":null,"approxBytes":1556925645,"running":true}`) {
		t.Fatal(got)
	}
	// Removing the engine stops it.
	get(t, e.env, "POST", "/api/tts/speech/engines/cosyvoice2/remove", "", 200)
	if _, k := e.w.count(); k != 1 || e.s.speech.running("cosyvoice2") {
		t.Fatal("worker not stopped on remove")
	}
}

// What is not Go's stays Node's: a cloud voice, sherpa, another machine,
// an engine not on disk, the kill switch.
func TestG344NodeKeeps(t *testing.T) {
	e := g344Setup(t)
	e.node.answers = map[string]string{"synthesize": `{"audio":"bm9kZQ=="}`}
	node := func(what string) {
		t.Helper()
		eq(t, get(t, e.env, "POST", "/api/tts/speech/synthesize", `{"text":"hi"}`, 200), `{"audio":"bm9kZQ=="}`)
		if ops := e.nodeOps(); ops != `synthesize {"text":"hi"}` {
			t.Fatalf("%s: %s", what, ops)
		}
		if n, _ := e.w.count(); n != 0 {
			t.Fatalf("%s: a worker started", what)
		}
	}
	e.cloud = true
	node("cloud voice")
	e.cloud = false
	e.s.CloudReady = func(context.Context) (bool, bool) { return false, false }
	node("unreadable settings")
	e.s.CloudReady = func(context.Context) (bool, bool) { return e.cloud, true }
	e.node.answers["paths"] = fmt.Sprintf(`{"resources":%q,"appPath":"/x","sherpa":true}`, e.node.resource)
	node("sherpa can run")
	delete(e.node.answers, "paths")
	e.s.GOARCH = "amd64"
	node("Intel Mac")
	e.s.GOARCH = "arm64"
	e.settings = `{"tts":{"engine":"sherpa"}}`
	node("sherpa chosen")
	e.settings = `{"tts":{"engine":"qwen3"}}`
	node("not installed")
	e.settings = `{"tts":{"engine":"cosyvoice2"}}`
	t.Setenv("ALMA_NODE_SPEECH_RUNTIME", "1")
	node("kill switch")
	t.Setenv("ALMA_NODE_SPEECH_RUNTIME", "")
	// Idle Node: its paths and sherpa from Go, no op.
	e.s.Idle = func() bool { return true }
	e.s.IdleSherpa = func() (bool, bool) { return false, true }
	e.s.IdlePaths = func() (string, string, bool) { return e.node.resource, "/x", true }
	e.synth(t, "hi")
	e.node.mu.Lock()
	calls := strings.Join(e.node.calls, "|")
	e.node.mu.Unlock()
	if calls != "" {
		t.Fatalf("idle Node asked: %s", calls)
	}
}

// A cloud voice that failed in Go: the engine reads, as Node would.
func TestG344CloudFailed(t *testing.T) {
	e := g344Setup(t)
	e.cloud = true
	c := &fakeCloud{err: "Murf: HTTP 401"}
	e.s.Cloud = c.speak
	e.synth(t, "hi")
	if ops := e.nodeOps(); ops != "" {
		t.Fatalf("Node asked: %s", ops)
	}
	// Generate and the bots' Generate too.
	w, err := routetest.Do(t, e.r, "POST", "/api/tts/generate", `{"text":"# Hi"}`)
	if err != nil || w.Code != 200 || w.Header().Get("Content-Type") != "audio/wav" || !strings.HasPrefix(w.Body.String(), "RIFF") {
		t.Fatal(err, w.Code)
	}
	if b, err := e.s.Generate(context.Background(), "hi"); err != nil || len(b) <= 44 {
		t.Fatal(err, len(b))
	}
	if ops := e.nodeOps(); ops != "" {
		t.Fatalf("Node asked: %s", ops)
	}
}

// A failing engine cools down for two minutes; Node reads meanwhile.
func TestG344Cooldown(t *testing.T) {
	e := g344Setup(t)
	e.node.answers = map[string]string{"synthesize": `{"audio":"bm9kZQ=="}`, "generate": `{"audio":"bm9kZQ=="}`}
	e.w.fail = "metal: out of memory"
	eq(t, get(t, e.env, "POST", "/api/tts/speech/synthesize", `{"text":"hi"}`, 200), `{"audio":"bm9kZQ=="}`)
	if ops := e.nodeOps(); ops != `synthesize {"text":"hi"}` {
		t.Fatal(ops)
	}
	e.w.mu.Lock()
	e.w.fail = ""
	asked := len(e.w.texts)
	e.w.mu.Unlock()
	if b, err := e.s.Generate(context.Background(), "hi"); err != nil || string(b) != "node" {
		t.Fatal(err, string(b))
	}
	e.node.answers["runtime"] = `{"active":"cosyvoice2","running":{},"installing":{}}`
	if got := get(t, e.env, "GET", "/api/tts/speech/engines", "", 200); !strings.Contains(got, `"active":"sherpa"`) {
		t.Fatal(got)
	}
	e.nodeOps()
	e.w.mu.Lock()
	again := len(e.w.texts)
	e.w.mu.Unlock()
	if again != asked {
		t.Fatal("a cooling engine was asked")
	}
	e.now = e.now.Add(121 * time.Second)
	e.synth(t, "hi")
	if ops := e.nodeOps(); ops != "" {
		t.Fatal(ops)
	}
	// A failed load cools down too; an install finishing clears it.
	e.s.speech.stop("cosyvoice2")
	e.w.mu.Lock()
	e.w.fatal = "no Metal device"
	e.w.mu.Unlock()
	eq(t, get(t, e.env, "POST", "/api/tts/speech/synthesize", `{"text":"hi"}`, 200), `{"audio":"bm9kZQ=="}`)
	e.nodeOps()
	if !e.s.speech.cooling("cosyvoice2") {
		t.Fatal("no cooldown after a failed load")
	}
	e.w.mu.Lock()
	e.w.fatal = ""
	e.w.mu.Unlock()
	e.s.publish(`data: {"type":"engine-ready","engine":"cosyvoice2"}`)
	e.synth(t, "hi")
	if ops := e.nodeOps(); ops != "" {
		t.Fatal(ops)
	}
}

func TestG344Timeouts(t *testing.T) {
	defer func(a, b, c time.Duration) { mlxLoadTimeout, mlxSynthTimeout, mlxIdleAfter = a, b, c }(mlxLoadTimeout, mlxSynthTimeout, mlxIdleAfter)
	mlxLoadTimeout, mlxSynthTimeout = 50*time.Millisecond, 50*time.Millisecond
	e := g344Setup(t)
	e.node.answers = map[string]string{"synthesize": `{"audio":"bm9kZQ=="}`}
	// A model that never loads.
	e.w.silent = true
	eq(t, get(t, e.env, "POST", "/api/tts/speech/synthesize", `{"text":"hi"}`, 200), `{"audio":"bm9kZQ=="}`)
	if _, k := e.w.count(); k != 1 || !e.s.speech.cooling("cosyvoice2") {
		t.Fatalf("kills %d", k)
	}
	// A sentence that never comes back: the worker goes.
	e.now = e.now.Add(time.Hour)
	e.w.mu.Lock()
	e.w.silent, e.w.hang = false, true
	e.w.mu.Unlock()
	e.nodeOps()
	eq(t, get(t, e.env, "POST", "/api/tts/speech/synthesize", `{"text":"hi"}`, 200), `{"audio":"bm9kZQ=="}`)
	if _, k := e.w.count(); k != 2 || e.s.speech.running("cosyvoice2") {
		t.Fatalf("kills %d", k)
	}
	// A worker that dies mid-sentence.
	e.now = e.now.Add(time.Hour)
	e.w.mu.Lock()
	e.w.hang, e.w.exit = false, 3
	e.w.mu.Unlock()
	eq(t, get(t, e.env, "POST", "/api/tts/speech/synthesize", `{"text":"hi"}`, 200), `{"audio":"bm9kZQ=="}`)
	g344Wait(t, "exit", func() bool { return !e.s.speech.running("cosyvoice2") })
	// A quiet worker goes after the idle spell.
	e.now = e.now.Add(time.Hour)
	e.w.mu.Lock()
	e.w.exit = 0
	e.w.mu.Unlock()
	mlxIdleAfter = 30 * time.Millisecond
	e.s.speech.workers = map[string]*mlxWorker{}
	e.synth(t, "hi")
	g344Wait(t, "idle stop", func() bool { return !e.s.speech.running("cosyvoice2") })
}

// Prewarm loads the engine in Go; the engine and voice in use restart
// the workers that no longer match (runtime.ts preferred()).
func TestG344PrewarmAndSwitch(t *testing.T) {
	e := g344Setup(t)
	eq(t, get(t, e.env, "POST", "/api/tts/speech/prewarm", `{"text":"hi"}`, 200), `{"ok":true}`)
	g344Wait(t, "prewarm spawn", func() bool { n, _ := e.w.count(); return n == 1 })
	g344Wait(t, "loaded", func() bool { return e.s.speech.workers["cosyvoice2"].loaded() })
	if ops := e.nodeOps(); ops != "" {
		t.Fatal(ops)
	}
	e.synth(t, "hi")
	if n, _ := e.w.count(); n != 1 {
		t.Fatal("prewarmed worker not reused")
	}
	// Another engine: the first one's worker stops.
	e.settings = `{"tts":{"engine":"cosyvoice3"}}`
	e.synth(t, "hi")
	if n, k := e.w.count(); n != 2 || k != 1 || e.s.speech.running("cosyvoice2") {
		t.Fatalf("spawns %d kills %d", n, k)
	}
	// Another reference clip: CosyVoice starts again with it.
	clip := filepath.Join(e.home, "my.wav")
	write(t, clip, "RIFF")
	e.settings = `{"tts":{"engine":"cosyvoice3","cosyvoice":{"refAudioPath":` + string(must(json.Marshal(clip))) + `,"refText":"  "}}}`
	e.synth(t, "hi")
	e.w.mu.Lock()
	last := e.w.spawns[len(e.w.spawns)-1]
	e.w.mu.Unlock()
	if n, k := e.w.count(); n != 3 || k != 2 || strings.Join(last[len(last)-2:], " ") != "--ref-audio "+clip {
		t.Fatalf("spawns %d kills %d %q", n, k, last)
	}
	// Not installed: Node installs it (autoInstall).
	e.settings = `{"tts":{"engine":"cosyvoice2"}}`
	if err := os.Remove(e.tts("mlx", ".cosyvoice2-installed")); err != nil {
		t.Fatal(err)
	}
	eq(t, get(t, e.env, "POST", "/api/tts/speech/prewarm", `{"text":"hi"}`, 200), `{"ok":true}`)
	if ops := e.nodeOps(); ops != `prewarm {"text":"hi"}` {
		t.Fatal(ops)
	}
	// Nothing to load or install: Node would do nothing either.
	for _, id := range []string{"sherpa", "qwen3"} {
		e.settings = `{"tts":{"engine":"` + id + `"}}`
		eq(t, get(t, e.env, "POST", "/api/tts/speech/prewarm", `{"text":"hi"}`, 200), `{"ok":true}`)
		if ops := e.nodeOps(); ops != "" {
			t.Fatal(id, ops)
		}
	}
}

func TestG344Audio(t *testing.T) {
	if got := resampleLinear([]float32{0, 1}, 1000, 2000); len(got) != 4 || got[1] != 0.5 || got[3] != 1 {
		t.Fatal(got)
	}
	if got := resampleLinear([]float32{1, 2, 3, 4}, 2000, 1000); len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Fatal(got)
	}
	c := concatClips([]mlxReply{{rate: 1000, samples: []float32{1}}, {rate: 2000, samples: []float32{1, 1}}})
	if c.rate != 1000 || len(c.samples) != 1+150+1 {
		t.Fatal(c.rate, len(c.samples))
	}
	if got := normalizePeak([]float32{0.01, -0.05}, 0.95); got[1] != -0.4 { // gain capped at 8
		t.Fatal(got)
	}
	if got := normalizePeak([]float32{0.95}, 0.95); got[0] != 0.95 {
		t.Fatal(got)
	}
	if got := applyEdgeFades([]float32{1, 1, 1}, 1000); got[0] != 0 || got[1] != 1 || got[2] != 0 {
		t.Fatal(got) // the fade is at most half the clip
	}
	_, s := g344Samples(t, encodeWAV([]float32{2, -2, 0.5}, 24000))
	if s[0] != 32767 || s[1] != -32767 || s[2] != 16383 {
		t.Fatal(s)
	}
}
