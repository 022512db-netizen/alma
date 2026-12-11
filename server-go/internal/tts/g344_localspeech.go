package tts

// G344: Read Aloud's on-device voice in Go. On the native app (no
// sherpa-onnx-node in the bundle, so sherpa can't read) the only
// on-device voice is an MLX engine (CosyVoice 2/3, Qwen3) on Apple
// Silicon, and reading with it woke a lazy Node just to drive one Python
// worker. Go drives that worker now: mirrors electron/tts/mlx/runtime.ts
// (workers per engine, the preferred engine and voice), worker-client.ts
// (the worker protocol and its timeouts), speech-router.ts
// (activeMlxEngine, the failure cooldown), audio.ts (concatClips) and
// sherpa/wav.ts (normalizePeak, applyEdgeFades, encodeWAV).
//
// Go reads when the engine Node's router would use is installed and not
// cooling down, and no cloud voice is set up (or the one set up failed in
// Go). Everything else stays Node's, as before: sherpa where it can run,
// an engine that is not installed yet (autoInstall), and every fallback —
// a sentence an engine fails on goes to Node with the cloud failure, if
// any, and the engine cools down in Go for two minutes.
//
// Unlike Node's router, a sentence waits for a loading engine (up to the
// load timeout) instead of 15 s: here sherpa can't read, so Node's
// fallback after the wait could only fail.
//
// Kill switch ALMA_NODE_SPEECH_RUNTIME=1.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/speechtext"
)

func speechRuntimeInGo() bool { return os.Getenv("ALMA_NODE_SPEECH_RUNTIME") != "1" }

// WorkerProc is a started speech worker.
type WorkerProc struct {
	In  io.WriteCloser
	Out io.Reader
	// Err is its stderr (nil: none).
	Err io.Reader
	// Wait waits for the exit: the code, or ok false for a signal
	// (Node's code null).
	Wait func() (code int, ok bool)
	Kill func()
}

// SpawnFunc starts a worker.
type SpawnFunc func(name string, args, env []string) (*WorkerProc, error)

func spawnWorker(name string, args, env []string) (*WorkerProc, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = env
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	errp, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &WorkerProc{In: in, Out: out, Err: errp,
		Wait: func() (int, bool) {
			_ = cmd.Wait()
			if cmd.ProcessState == nil {
				return 0, false
			}
			code := cmd.ProcessState.ExitCode()
			return code, code >= 0
		},
		Kill: func() { _ = cmd.Process.Kill() }}, nil
}

// --- worker client (worker-client.ts) --------------------------------------

type mlxReply struct {
	rate    int
	samples []float32
	err     error
}

// mlxProc is one worker process.
type mlxProc struct {
	p       *WorkerProc
	ready   chan struct{} // closed once the load settled
	loadErr error
	settled bool
	pending map[int]chan mlxReply // under the worker's mu
	inMu    sync.Mutex
	stopped sync.Once
}

// mlxWorker is MlxWorkerClient: one long-lived worker, started on first
// use, stopped after a quiet spell.
type mlxWorker struct {
	launch       func(ctx context.Context) (string, []string, []string, error)
	spawn        SpawnFunc
	loadTimeout  time.Duration
	synthTimeout time.Duration
	idleAfter    time.Duration
	// onLoadFail is the router's load catch (a cooldown).
	onLoadFail func(error)

	mu     sync.Mutex
	cur    *mlxProc
	nextID int
	idle   *time.Timer
}

func (w *mlxWorker) running() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cur != nil
}

// loaded: started and its model loaded (no load wait ahead).
func (w *mlxWorker) loaded() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cur != nil && w.cur.settled && w.cur.loadErr == nil
}

// loadError is a failed load (the router's load catch already ran).
type loadError struct{ error }

// start starts the worker if needed.
func (w *mlxWorker) start(ctx context.Context) (*mlxProc, error) {
	w.mu.Lock()
	if c := w.cur; c != nil {
		w.mu.Unlock()
		return c, nil
	}
	w.mu.Unlock()
	name, args, env, err := w.launch(context.WithoutCancel(ctx))
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if c := w.cur; c != nil {
		return c, nil
	}
	p, err := w.spawn(name, args, env)
	if err != nil {
		return nil, err
	}
	c := &mlxProc{p: p, ready: make(chan struct{}), pending: map[int]chan mlxReply{}}
	w.cur = c
	go w.read(c)
	t := time.AfterFunc(w.loadTimeout, func() {
		if w.settle(c, errors.New("speech model took too long to load")) {
			w.stopProc(c)
		}
	})
	go func() {
		<-c.ready
		t.Stop()
	}()
	return c, nil
}

// settle ends the load once; false when it already ended.
func (w *mlxWorker) settle(c *mlxProc, err error) bool {
	w.mu.Lock()
	if c.settled {
		w.mu.Unlock()
		return false
	}
	c.settled = true
	c.loadErr = err
	close(c.ready)
	if err == nil && w.cur == c {
		w.touchLocked() // a worker started only to warm up still goes away
	}
	w.mu.Unlock()
	if err != nil && w.onLoadFail != nil {
		w.onLoadFail(err)
	}
	return true
}

// load starts the worker and waits for its model.
func (w *mlxWorker) load(ctx context.Context) (*mlxProc, error) {
	c, err := w.start(ctx)
	if err != nil {
		if w.onLoadFail != nil {
			w.onLoadFail(err)
		}
		return nil, loadError{err}
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.ready:
	}
	if c.loadErr != nil {
		w.stopProc(c) // a failed load leaves nothing cached
		return nil, loadError{c.loadErr}
	}
	return c, nil
}

func (w *mlxWorker) read(c *mlxProc) {
	var tail strings.Builder
	var tailMu sync.Mutex
	errDone := make(chan struct{})
	if c.p.Err == nil {
		close(errDone)
	} else {
		go func() {
			defer close(errDone)
			buf := make([]byte, 4096)
			for {
				n, err := c.p.Err.Read(buf)
				if n > 0 {
					tailMu.Lock()
					s := tail.String() + string(buf[:n])
					if len(s) > 2000 {
						s = s[len(s)-2000:]
					}
					tail.Reset()
					tail.WriteString(s)
					tailMu.Unlock()
				}
				if err != nil {
					return
				}
			}
		}()
	}
	sc := bufio.NewScanner(c.p.Out)
	sc.Buffer(make([]byte, 64*1024), 256<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var msg map[string]any
		if json.Unmarshal([]byte(line), &msg) != nil || msg == nil {
			continue
		}
		switch msg["event"] {
		case "ready":
			w.settle(c, nil)
		case "fatal":
			e, _ := msg["error"].(string)
			if e == "" {
				e = "speech worker failed to load"
			}
			w.settle(c, errors.New(e))
		default:
			w.reply(c, msg)
		}
	}
	<-errDone // Wait closes the pipes
	code, ok := c.p.Wait()
	shown := "null"
	if ok {
		shown = fmt.Sprint(code)
	}
	err := fmt.Errorf("speech worker exited (code %s)", shown)
	w.settle(c, err)
	w.mu.Lock()
	if w.cur == c {
		w.cur = nil
	}
	for id, ch := range c.pending {
		ch <- mlxReply{err: err}
		delete(c.pending, id)
	}
	w.mu.Unlock()
	if ok && code != 0 {
		tailMu.Lock()
		lines := strings.Split(strings.TrimSpace(tail.String()), "\n")
		tailMu.Unlock()
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		log.Printf("[tts-mlx] worker exited %d: %s", code, strings.Join(lines, " | "))
	}
}

func (w *mlxWorker) reply(c *mlxProc, msg map[string]any) {
	idf, _ := msg["id"].(float64)
	w.mu.Lock()
	ch, ok := c.pending[int(idf)]
	if !ok || idf != math.Trunc(idf) {
		w.mu.Unlock()
		return
	}
	delete(c.pending, int(idf))
	if w.cur == c {
		w.touchLocked()
	}
	w.mu.Unlock()
	pcm, isStr := msg["pcm"].(string)
	rate, isNum := msg["sampleRate"].(float64)
	if msg["ok"] != true || !isStr || !isNum {
		e, _ := msg["error"].(string)
		if e == "" {
			e = "speech worker error"
		}
		ch <- mlxReply{err: errors.New(e)}
		return
	}
	raw, err := base64.StdEncoding.DecodeString(pcm)
	if err != nil || len(raw)%4 != 0 {
		ch <- mlxReply{err: errors.New("speech worker sent unreadable audio")}
		return
	}
	samples := make([]float32, len(raw)/4)
	for i := range samples {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	ch <- mlxReply{rate: int(rate), samples: samples}
}

// synth reads one sentence.
func (w *mlxWorker) synth(ctx context.Context, text string) (mlxReply, error) {
	c, err := w.load(ctx)
	if err != nil {
		return mlxReply{}, err
	}
	w.mu.Lock()
	if w.cur != c {
		w.mu.Unlock()
		return mlxReply{}, errors.New("speech worker is not running")
	}
	w.touchLocked()
	w.nextID++
	id := w.nextID
	ch := make(chan mlxReply, 1)
	c.pending[id] = ch
	w.mu.Unlock()
	var line bytes.Buffer
	enc := json.NewEncoder(&line)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{"id": id, "text": text})
	c.inMu.Lock()
	_, werr := c.p.In.Write(line.Bytes())
	c.inMu.Unlock()
	drop := func() {
		w.mu.Lock()
		delete(c.pending, id)
		w.mu.Unlock()
	}
	if werr != nil {
		drop()
		return mlxReply{}, errors.New("speech worker is not running")
	}
	t := time.NewTimer(w.synthTimeout)
	defer t.Stop()
	select {
	case r := <-ch:
		return r, r.err
	case <-ctx.Done():
		drop()
		return mlxReply{}, ctx.Err()
	case <-t.C:
		drop()
		w.stopProc(c) // a worker stuck on one sentence is stuck for the next too
		return mlxReply{}, errors.New("speech synthesis timed out")
	}
}

func (w *mlxWorker) touchLocked() {
	if w.idle != nil {
		w.idle.Stop()
	}
	var t *time.Timer
	t = time.AfterFunc(w.idleAfter, func() {
		w.mu.Lock()
		c := w.cur
		if w.idle != t || c == nil {
			w.mu.Unlock()
			return
		}
		if len(c.pending) > 0 {
			w.touchLocked()
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		w.stopProc(c)
	})
	w.idle = t
}

func (w *mlxWorker) stop() {
	w.mu.Lock()
	c := w.cur
	w.mu.Unlock()
	if c != nil {
		w.stopProc(c)
	}
}

// stopProc stops c (the current worker or one already replaced).
func (w *mlxWorker) stopProc(c *mlxProc) {
	w.mu.Lock()
	if w.cur == c {
		w.cur = nil
		if w.idle != nil {
			w.idle.Stop()
			w.idle = nil
		}
	}
	w.mu.Unlock()
	c.stopped.Do(func() {
		c.inMu.Lock()
		_ = c.p.In.Close()
		c.inMu.Unlock()
		c.p.Kill()
	})
}

// --- runtime (runtime.ts, speech-router.ts) ----------------------------------

// localSpeech is Go's speech runtime: one worker per engine, the engine
// cooldowns, the engine and voice the workers were started with.
type localSpeech struct {
	s *Service

	mu          sync.Mutex
	workers     map[string]*mlxWorker
	failedUntil map[string]time.Time
	lastEngine  string
	lastVoice   *string
}

// Worker timings (worker-client.ts) and the cooldown (speech-router.ts);
// tests shorten them.
var (
	mlxLoadTimeout   = 180 * time.Second
	mlxSynthTimeout  = 60 * time.Second
	mlxIdleAfter     = 10 * time.Minute
	speechCooldown   = 120 * time.Second
	speechClipGapMs  = 150
	speechPeakTarget = 0.95
)

// local is the runtime, made on first use; nil when the service does not
// run one.
func (s *Service) local() *localSpeech {
	if !s.Local || !speechRuntimeInGo() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.speech == nil {
		s.speech = &localSpeech{s: s, workers: map[string]*mlxWorker{}, failedUntil: map[string]time.Time{}}
	}
	return s.speech
}

func (s *Service) clock() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// cooling: the engine failed in Go within the cooldown.
func (l *localSpeech) cooling(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.failedUntil[id].After(l.s.clock())
}

// fail is the router's catch: the engine cools down.
func (l *localSpeech) fail(id string, err error) {
	l.mu.Lock()
	l.failedUntil[id] = l.s.clock().Add(speechCooldown)
	l.mu.Unlock()
	log.Printf("[tts] %s unavailable in Go, Node reads instead: %v", id, err)
}

// reset clears a cooldown (an engine installed again, or removed).
func (l *localSpeech) reset(id string) {
	l.mu.Lock()
	delete(l.failedUntil, id)
	l.mu.Unlock()
}

func (l *localSpeech) worker(id string) *mlxWorker {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.workers[id]
	if w == nil {
		spawn := l.s.Spawn
		if spawn == nil {
			spawn = spawnWorker
		}
		w = &mlxWorker{spawn: spawn, loadTimeout: mlxLoadTimeout, synthTimeout: mlxSynthTimeout, idleAfter: mlxIdleAfter,
			launch:     func(ctx context.Context) (string, []string, []string, error) { return l.s.workerLaunch(ctx, id) },
			onLoadFail: func(err error) { l.fail(id, err) }}
		l.workers[id] = w
	}
	return w
}

func (l *localSpeech) stop(id string) {
	l.mu.Lock()
	w := l.workers[id]
	l.mu.Unlock()
	if w != nil {
		w.stop()
	}
	l.reset(id)
}

// running is the engine list's running: a Go worker started.
func (l *localSpeech) running(id string) bool {
	l.mu.Lock()
	w := l.workers[id]
	l.mu.Unlock()
	return w != nil && w.running()
}

// prefer is runtime.ts preferred(): only the chosen engine keeps a model
// in memory, and a CosyVoice worker started with another reference clip
// starts again.
func (l *localSpeech) prefer(id string, voice *ReferenceVoice) {
	key := (*string)(nil)
	if voice != nil {
		k := voice.AudioPath + "\n" + voice.Text
		key = &k
	}
	l.mu.Lock()
	var stop []*mlxWorker
	if id != l.lastEngine {
		for wid, w := range l.workers {
			if wid != id {
				stop = append(stop, w)
			}
		}
		l.lastEngine = id
	}
	if (key == nil) != (l.lastVoice == nil) || (key != nil && *key != *l.lastVoice) {
		if l.lastVoice != nil {
			for wid, w := range l.workers {
				if wid != "qwen3" {
					stop = append(stop, w)
				}
			}
		}
		l.lastVoice = key
	}
	l.mu.Unlock()
	for _, w := range stop {
		w.stop()
	}
}

// ReferenceVoice is voice.ts ReferenceVoice (Text "" is null: cross-lingual).
type ReferenceVoice struct {
	AudioPath string
	Text      string
}

// mlxResourceDir is resources.ts': the folder holding mlx_tts_worker.py.
func (s *Service) mlxResourceDir(ctx context.Context) string {
	p, ok := s.setupPaths(ctx)
	if !ok {
		return ""
	}
	var cands []string
	if p.resources != "" {
		cands = append(cands, filepath.Join(p.resources, "tts", "mlx"))
	}
	cands = append(cands, filepath.Join(p.appPath, "electron", "tts", "mlx"), filepath.Join(p.appPath, "..", "electron", "tts", "mlx"))
	for _, c := range cands {
		if exists(filepath.Join(c, "mlx_tts_worker.py")) {
			return c
		}
	}
	return ""
}

// configuredVoice is runtime.ts': the user's clip when still on disk, else
// the bundled one. ok false: no resource dir, or a bundled transcript that
// cannot be read (Node throws).
func (s *Service) configuredVoice(res string, settings *jsonx.Object) (*ReferenceVoice, error) {
	var cv any
	if settings != nil {
		cv = field(settings.Val("tts"), "cosyvoice")
	}
	if custom, _ := field(cv, "refAudioPath").(string); custom != "" && exists(custom) {
		text, _ := field(cv, "refText").(string)
		return &ReferenceVoice{AudioPath: custom, Text: jsTrim(text)}, nil
	}
	b, err := os.ReadFile(filepath.Join(res, "voices", "zh-female.txt"))
	if err != nil {
		return nil, err
	}
	return &ReferenceVoice{AudioPath: filepath.Join(res, "voices", "zh-female.wav"), Text: jsTrim(string(b))}, nil
}

// workerLaunch is runtime.ts': the engine's python, the worker script, its
// model and voice.
func (s *Service) workerLaunch(ctx context.Context, id string) (string, []string, []string, error) {
	res := s.mlxResourceDir(ctx)
	if res == "" {
		return "", nil, nil, errors.New("speech worker script is missing from the app bundle")
	}
	modelDir := s.engineModelDir(id)
	if modelDir == "" {
		return "", nil, nil, fmt.Errorf("%s model is not installed", id)
	}
	python := filepath.Join(s.mlxVenv(), "bin", "python3")
	if id == "qwen3" {
		python = filepath.Join(s.ttsRoot(), ".venv", "bin", "python3")
	}
	args := []string{filepath.Join(res, "mlx_tts_worker.py"), "--engine", id, "--model-dir", modelDir}
	if id != "qwen3" {
		settings, err := s.Settings(ctx)
		if err != nil {
			settings = nil
		}
		v, err := s.configuredVoice(res, settings)
		if err != nil {
			return "", nil, nil, errors.New("speech worker script is missing from the app bundle")
		}
		args = append(args, "--ref-audio", v.AudioPath)
		if v.Text != "" {
			args = append(args, "--ref-text", v.Text)
		}
	}
	env := withEnv(os.Environ(), map[string]string{
		"HF_HOME": s.mlxHf(),
		// Everything is downloaded at install time; never reach the network mid-sentence.
		"HF_HUB_OFFLINE": "1", "PYTHONUNBUFFERED": "1", "PYTHONNOUSERSITE": "1",
	})
	return python, args, env, nil
}

// withEnv is env with set's keys replaced.
func withEnv(env []string, set map[string]string) []string {
	out := make([]string, 0, len(env)+len(set))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if _, ok := set[k]; !ok {
			out = append(out, kv)
		}
	}
	for k, v := range set {
		out = append(out, k+"="+v)
	}
	return out
}

// owns: Go's runtime reads here — Apple Silicon, and sherpa can't run
// (the native bundle), so an MLX engine is the only on-device voice.
func (s *Service) owns(ctx context.Context) (*localSpeech, bool) {
	l := s.local()
	if l == nil || !s.appleSilicon() {
		return nil, false
	}
	sherpa, ok := false, false
	if s.idle() && s.IdleSherpa != nil {
		sherpa, ok = s.IdleSherpa()
	}
	if !ok {
		p, pok := s.appPaths(ctx)
		if !pok {
			return nil, false
		}
		sherpa = p.sherpa
	}
	return l, !sherpa
}

// localEngine is the engine Go reads with now: the preferred one when
// installed and not cooling down ("" none: Node's).
func (s *Service) localEngine(ctx context.Context) (*localSpeech, string, *jsonx.Object) {
	l, ok := s.owns(ctx)
	if !ok {
		return nil, "", nil
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		settings = nil
	}
	id := s.configuredEngine(settings)
	if id == "sherpa" || !s.engineInstalled(id) || l.cooling(id) {
		return l, "", settings
	}
	return l, id, settings
}

// noteChoice runs prefer for the engine and voice in the settings.
func (s *Service) noteChoice(ctx context.Context, l *localSpeech, id string, settings *jsonx.Object) {
	var voice *ReferenceVoice
	if res := s.mlxResourceDir(ctx); res != "" {
		voice, _ = s.configuredVoice(res, settings)
	}
	l.prefer(id, voice)
}

// cloudAbsent: no cloud voice is set up (cloudTtsReady false).
func (s *Service) cloudAbsent(ctx context.Context) bool {
	if s.CloudReady == nil {
		return false
	}
	ready, ok := s.CloudReady(ctx)
	return ok && !ready
}

// speakLocal is synthesizeSpeechWav's on-device step in Go, after the
// cloud step: the WAV, or ok false for Node to read (with step's failure).
func (s *Service) speakLocal(ctx context.Context, text string, step cloudStep) ([]byte, bool) {
	if step.wav != nil {
		return nil, false
	}
	clean := speechtext.StripMarkdown(text)
	if clean == "" || (step.failed == "" && !s.cloudAbsent(ctx)) {
		return nil, false
	}
	l, id, settings := s.localEngine(ctx)
	if id == "" {
		return nil, false
	}
	if step.failed != "" {
		log.Printf("[tts] cloud voice failed: %s", step.failed)
	}
	s.noteChoice(ctx, l, id, settings)
	w := l.worker(id)
	// runtime.ts synthesize: a sentence at a time.
	parts := speechtext.Split(clean)
	if len(parts) == 0 {
		parts = []string{clean}
	}
	clips := make([]mlxReply, 0, len(parts))
	for _, part := range parts {
		r, err := w.synth(ctx, part)
		if err == nil && len(r.samples) == 0 {
			err = errors.New("engine produced no audio")
		}
		if err != nil {
			var le loadError
			if ctx.Err() == nil && !errors.As(err, &le) {
				l.fail(id, err)
			}
			return nil, false
		}
		clips = append(clips, r)
	}
	c := concatClips(clips)
	return encodeWAV(applyEdgeFades(normalizePeak(c.samples, speechPeakTarget), c.rate), c.rate), true
}

// prewarmLocal is prewarm(text) in Go: the active engine starts loading.
// Node's sherpa step only checks files that are on disk, and its
// autoInstall is Node's: an installable engine not on disk goes to Node.
func (s *Service) prewarmLocal(ctx context.Context) bool {
	l, ok := s.owns(ctx)
	if !ok {
		return false
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		settings = nil
	}
	id := s.configuredEngine(settings)
	if id == "sherpa" {
		return true
	}
	if !s.engineInstalled(id) {
		e, _ := mlxEngine(id)
		return !e.Installable
	}
	if l.cooling(id) {
		return true
	}
	s.noteChoice(ctx, l, id, settings)
	w := l.worker(id)
	go func() { _, _ = w.load(context.Background()) }()
	return true
}

// overlayRuntime puts Go's workers and cooldowns on the runtime state.
func (s *Service) overlayRuntime(o *jsonx.Object) {
	l := s.local()
	if l == nil || o == nil {
		return
	}
	if running, _ := jsonx.AsObject(o.Val("running")); running != nil {
		for _, e := range Engines {
			if l.running(e.ID) {
				running.Set(e.ID, true)
			}
		}
	}
	if a, ok := o.Val("active").(string); ok && l.cooling(a) {
		o.Set("active", nil)
	}
}

// noteEvent resets an engine's cooldown when its install finished
// (runtime.ts' engine-ready listener).
func (s *Service) noteEvent(line string) {
	if !strings.Contains(line, "engine-ready") {
		return
	}
	l := s.local()
	if l == nil {
		return
	}
	var ev struct {
		Type   string `json:"type"`
		Engine string `json:"engine"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &ev) == nil && ev.Type == "engine-ready" {
		l.reset(ev.Engine)
	}
}

// --- audio (audio.ts, sherpa/wav.ts) -----------------------------------------

// resampleLinear is audio.ts'.
func resampleLinear(samples []float32, from, to int) []float32 {
	if from == to || len(samples) == 0 {
		return samples
	}
	n := int(math.Max(1, math.Round(float64(len(samples))*float64(to)/float64(from))))
	out := make([]float32, n)
	step := float64(from) / float64(to)
	last := len(samples) - 1
	for i := range out {
		pos := float64(i) * step
		j := int(math.Floor(pos))
		frac := pos - float64(j)
		a := float64(samples[min(j, last)])
		b := float64(samples[min(j+1, last)])
		out[i] = float32(a + (b-a)*frac)
	}
	return out
}

// concatClips is audio.ts': at the first clip's rate, a pause between.
func concatClips(clips []mlxReply) mlxReply {
	if len(clips) == 0 {
		return mlxReply{rate: 24000}
	}
	if len(clips) == 1 {
		return clips[0]
	}
	rate := clips[0].rate
	gap := int(math.Round(float64(rate) * float64(speechClipGapMs) / 1000))
	out := []float32{}
	for i, c := range clips {
		out = append(out, resampleLinear(c.samples, c.rate, rate)...)
		if i < len(clips)-1 {
			out = append(out, make([]float32, gap)...)
		}
	}
	return mlxReply{rate: rate, samples: out}
}

// normalizePeak scales the peak to target (gain at most 8), in place.
func normalizePeak(samples []float32, target float64) []float32 {
	peak := 0.0
	for _, v := range samples {
		if a := math.Abs(float64(v)); a > peak {
			peak = a
		}
	}
	if peak == 0 {
		return samples
	}
	gain := math.Min(target/peak, 8)
	if gain > 0.99 && gain < 1.01 {
		return samples
	}
	for i, v := range samples {
		samples[i] = float32(float64(v) * gain)
	}
	return samples
}

// applyEdgeFades fades the first and last ~12 ms, in place.
func applyEdgeFades(samples []float32, rate int) []float32 {
	fade := rate * 12 / 1000
	if fade*2 > len(samples) {
		fade = len(samples) / 2
	}
	for i := 0; i < fade; i++ {
		g := float64(i) / float64(fade)
		samples[i] = float32(float64(samples[i]) * g)
		k := len(samples) - 1 - i
		samples[k] = float32(float64(samples[k]) * g)
	}
	return samples
}

// encodeWAV is a 16-bit mono PCM WAV.
func encodeWAV(samples []float32, rate int) []byte {
	n := len(samples) * 2
	b := make([]byte, 44+n)
	copy(b[0:], "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+n))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], uint32(rate))
	binary.LittleEndian.PutUint32(b[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(n))
	for i, v := range samples {
		x := math.Max(-1, math.Min(1, float64(v)))
		binary.LittleEndian.PutUint16(b[44+i*2:], uint16(int16(int32(x*32767))))
	}
	return b
}
