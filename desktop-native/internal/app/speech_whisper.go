package app

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Transcription. Electron runs Whisper in its main process
// (whisper-service.ts + workers/whisper.worker.ts, through IPC, not
// through the server), with @fugood/whisper.node. The native app has no
// Node of its own, so it runs the same module in a small Node helper: one
// long-lived process that keeps the model loaded between recordings, as
// the worker does. Requests and answers are JSON lines; answers carry a
// marker, since whisper.cpp may write to stdout as well.

// spTranscriber loads a model and transcribes a 16 kHz mono WAV. Tests
// replace spNewTranscriber.
type spTranscriber interface {
	// Init loads the model at path, unless it is already the one loaded.
	Init(path string) error
	// Transcribe returns the text in wav, trimmed; language is a code or
	// "auto".
	Transcribe(wav []byte, language string) (string, error)
	Close()
}

var spNewTranscriber = func(ctx context.Context) spTranscriber { return &spNodeWhisper{ctx: ctx} }

// spErrUnavailable is SpeechInputAction's message when there is no
// window.whisper.
var spErrUnavailable = errors.New("Whisper not available")

const spMarker = "@@alma-whisper "

// spHelperJS is the helper: whisper.worker.ts's init/transcribe/release
// over stdin and stdout.
const spHelperJS = `
const readline = require('readline');
const out = o => process.stdout.write('@@alma-whisper ' + JSON.stringify(o) + '\n');
let mod = null, ctx = null, loaded = '';
async function handle(r) {
	if (r.type === 'init') {
		if (!mod) mod = require(process.env.ALMA_WHISPER_MODULE);
		const initWhisper = mod.initWhisper || (mod.default && mod.default.initWhisper);
		if (!initWhisper) throw new Error('initWhisper function not found in whisper module');
		if (ctx && loaded === r.filePath) return null;
		if (ctx) await ctx.release().catch(() => {});
		ctx = null; loaded = '';
		ctx = await initWhisper({ filePath: r.filePath, useGpu: true });
		loaded = r.filePath;
		return null;
	}
	if (r.type === 'transcribe') {
		if (!ctx) throw new Error('Whisper not initialized. Call initialize() first.');
		const wav = Buffer.from(r.wav, 'base64');
		const pcm = wav.subarray(44);
		const ab = pcm.buffer.slice(pcm.byteOffset, pcm.byteOffset + pcm.byteLength);
		const { promise } = ctx.transcribeData(ab, { language: r.language === 'auto' ? undefined : r.language, maxThreads: 4 });
		const res = await promise;
		return res.isAborted ? '' : ((res.result || '').trim());
	}
	return null;
}
let chain = Promise.resolve();
readline.createInterface({ input: process.stdin }).on('line', line => {
	let r;
	try { r = JSON.parse(line); } catch { return; }
	chain = chain.then(() => handle(r)).then(
		value => out({ id: r.id, ok: true, value }),
		err => out({ id: r.id, ok: false, error: String((err && err.message) || err) }));
}).on('close', () => {
	chain.then(async () => { if (ctx) await ctx.release().catch(() => {}); process.exit(0); });
});
`

// spNodeWhisper is the helper process, started on the first Init and
// killed with the app's context.
type spNodeWhisper struct {
	ctx context.Context

	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	nextID int
}

func (w *spNodeWhisper) start() error {
	if w.cmd != nil {
		return nil
	}
	node, module := spFindWhisper()
	if node == "" || module == "" {
		return spErrUnavailable
	}
	cmd := exec.CommandContext(w.ctx, node, "-e", spHelperJS)
	cmd.Env = append(os.Environ(), "ALMA_WHISPER_MODULE="+module)
	gd1HideConsole(cmd) // the bundled Node is a console program: no window for it
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("Whisper not available: %w", err)
	}
	w.cmd, w.stdin, w.stdout = cmd, in, bufio.NewReaderSize(out, 64<<10)
	return nil
}

// stop kills the helper; the next request starts another.
func (w *spNodeWhisper) stop() {
	if w.cmd == nil {
		return
	}
	w.stdin.Close()
	if w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
	_ = w.cmd.Wait()
	w.cmd, w.stdin, w.stdout = nil, nil, nil
}

func (w *spNodeWhisper) call(req map[string]any) (json.RawMessage, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.start(); err != nil {
		return nil, err
	}
	w.nextID++
	req["id"] = w.nextID
	b, _ := json.Marshal(req)
	if _, err := w.stdin.Write(append(b, '\n')); err != nil {
		w.stop()
		return nil, fmt.Errorf("whisper worker exited")
	}
	for {
		line, err := w.stdout.ReadString('\n')
		if err != nil {
			w.stop()
			return nil, fmt.Errorf("whisper worker exited")
		}
		s, ok := strings.CutPrefix(line, spMarker)
		if !ok {
			continue // whisper.cpp's own output
		}
		var r struct {
			ID    int             `json:"id"`
			OK    bool            `json:"ok"`
			Value json.RawMessage `json:"value"`
			Error string          `json:"error"`
		}
		if json.Unmarshal([]byte(s), &r) != nil || r.ID != w.nextID {
			continue
		}
		if !r.OK {
			if r.Error == "" {
				r.Error = "whisper worker request failed"
			}
			return nil, errors.New(r.Error)
		}
		return r.Value, nil
	}
}

func (w *spNodeWhisper) Init(path string) error {
	_, err := w.call(map[string]any{"type": "init", "filePath": path})
	return err
}

func (w *spNodeWhisper) Transcribe(wav []byte, language string) (string, error) {
	v, err := w.call(map[string]any{"type": "transcribe", "wav": base64.StdEncoding.EncodeToString(wav), "language": language})
	if err != nil {
		return "", err
	}
	var s string
	_ = json.Unmarshal(v, &s)
	return s, nil
}

func (w *spNodeWhisper) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stop()
}

// spFindWhisper finds Node and @fugood/whisper.node:
//   - ALMA_WHISPER_NODE and ALMA_WHISPER_MODULE;
//   - the bundled alma-server's runtime/node and lib/node_modules, next to
//     the executable (Contents/Resources/alma-server on macOS);
//   - node on PATH, with node_modules found walking up from the working
//     directory or the executable (a development checkout).
func spFindWhisper() (node, module string) {
	node, module = os.Getenv("ALMA_WHISPER_NODE"), os.Getenv("ALMA_WHISPER_MODULE")
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	pkg := filepath.Join("@fugood", "whisper.node")
	nodeName := "node"
	if runtime.GOOS == "windows" {
		nodeName = "node.exe"
	}
	for _, root := range []string{
		filepath.Join(dir, "..", "Resources", "alma-server"),
		filepath.Join(dir, "alma-server"),
	} {
		m := filepath.Join(root, "lib", "node_modules", pkg)
		if _, err := os.Stat(filepath.Join(m, "package.json")); err != nil {
			continue
		}
		if module == "" {
			module = m
		}
		if n := filepath.Join(root, "runtime", nodeName); node == "" && spIsFile(n) {
			node = n
		}
	}
	if module == "" {
		wd, _ := os.Getwd()
		for _, start := range []string{wd, dir} {
			for d := start; d != "" && module == ""; d = filepath.Dir(d) {
				m := filepath.Join(d, "node_modules", pkg)
				if spIsFile(filepath.Join(m, "package.json")) {
					module = m
				}
				if filepath.Dir(d) == d {
					break
				}
			}
		}
	}
	if node == "" {
		node, _ = exec.LookPath("node")
	}
	return node, module
}

func spIsFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// spModelPath is getModelPath: <modelsDir>/ggml-<id>.bin.
func spModelPath(dir, id string) string { return filepath.Join(dir, "ggml-"+id+".bin") }
