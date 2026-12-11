package tts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/people"
	"github.com/yetone/alma/server-go/internal/router"
)

// Engine is one MLX_ENGINES entry (electron/tts/mlx/engines.ts).
type Engine struct {
	ID          string
	Repos       []string
	ApproxBytes float64
	Installable bool
}

const gib = 1024 * 1024 * 1024

// Engines is MLX_ENGINES in MLX_ENGINE_IDS order.
var Engines = []Engine{
	{"cosyvoice2", []string{"mlx-community/CosyVoice2-0.5B-8bit", "mlx-community/S3TokenizerV2"}, math.Round(1.45 * gib), true},
	{"cosyvoice3", []string{"mlx-community/Fun-CosyVoice3-0.5B-2512-8bit", "mlx-community/S3TokenizerV3"}, math.Round(2.3 * gib), true},
	{"qwen3", nil, math.Round(2.9 * gib), false},
}

func mlxEngine(id string) (Engine, bool) {
	for _, e := range Engines {
		if e.ID == id {
			return e, true
		}
	}
	return Engine{}, false
}

func isSpeechEngineID(v string) bool {
	_, ok := mlxEngine(v)
	return ok || v == "sherpa"
}

func (s *Service) mlxRoot() string         { return filepath.Join(s.ttsRoot(), "mlx") }
func (s *Service) mlxVenv() string         { return filepath.Join(s.mlxRoot(), ".venv") }
func (s *Service) mlxHf() string           { return filepath.Join(s.mlxRoot(), "hf") }
func (s *Service) marker(id string) string { return filepath.Join(s.mlxRoot(), "."+id+"-installed") }

// hfRepoDir is models--org--name (the first "/" only, as repo.replace does).
func hfRepoDir(hf, repo string) string {
	return filepath.Join(hf, "hub", "models--"+strings.Replace(repo, "/", "--", 1))
}

// firstChild is the first non-dot entry of dir, by name.
func firstChild(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// hasWeights: a .safetensors or .npz file at most four levels down,
// through directories and links that do not start with ".".
func hasWeights(dir string, depth int) bool {
	if depth > 4 {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		n := e.Name()
		if e.Type().IsRegular() && (strings.HasSuffix(n, ".safetensors") || strings.HasSuffix(n, ".npz")) {
			return true
		}
		if (e.IsDir() || e.Type()&fs.ModeSymlink != 0) && !strings.HasPrefix(n, ".") && hasWeights(filepath.Join(dir, n), depth+1) {
			return true
		}
	}
	return false
}

func (s *Service) engineModelDir(id string) string {
	if id == "qwen3" {
		md := filepath.Join(s.ttsRoot(), "models", "CustomVoice-1.7B")
		dir := md
		if snaps := filepath.Join(md, "snapshots"); exists(snaps) {
			if c := firstChild(snaps); c != "" {
				dir = c
			}
		}
		if hasWeights(dir, 0) {
			return dir
		}
		return ""
	}
	e, _ := mlxEngine(id)
	return firstChild(filepath.Join(hfRepoDir(s.mlxHf(), e.Repos[0]), "snapshots"))
}

// engineInstalled: Node's venvPython is bin/python3 on every platform.
func (s *Service) engineInstalled(id string) bool {
	if id == "qwen3" {
		venv := filepath.Join(s.ttsRoot(), ".venv")
		return exists(filepath.Join(venv, "bin", "python3")) && exists(filepath.Join(venv, ".deps-installed")) && s.engineModelDir("qwen3") != ""
	}
	return exists(filepath.Join(s.mlxVenv(), "bin", "python3")) && exists(filepath.Join(s.mlxVenv(), ".deps-installed")) &&
		exists(s.marker(id)) && s.engineModelDir(id) != ""
}

// engineOverride is ALMA_TTS_ENGINE: "", "auto" or a speech engine id.
func (s *Service) engineOverride() string {
	v := strings.ToLower(jsTrim(s.getenv("ALMA_TTS_ENGINE")))
	if v == "auto" || isSpeechEngineID(v) {
		return v
	}
	return ""
}

func jsTrim(v string) string { return jsonx.TrimJS(v) }

// configuredEngine is preferredEngine(effectiveEngineSetting(tts.engine)).
func (s *Service) configuredEngine(settings *jsonx.Object) string {
	if !s.appleSilicon() {
		return "sherpa"
	}
	var setting any
	switch o := s.engineOverride(); o {
	case "auto":
	case "":
		if settings != nil {
			setting = field(settings.Val("tts"), "engine")
		}
	default:
		setting = o
	}
	if v, ok := setting.(string); ok && isSpeechEngineID(v) {
		return v
	}
	return "cosyvoice2"
}

// GET /api/tts/speech/engines
func (s *Service) engines(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	rt, err := s.runtime(r.Context())
	if err != nil {
		return httpx.ErrDefer
	}
	running, _ := jsonx.AsObject(rt.Val("running"))
	installing, _ := jsonx.AsObject(rt.Val("installing"))
	if running == nil || installing == nil {
		return httpx.ErrDefer
	}
	// configuredEngine treats a settings row it cannot read as no setting.
	settings, err := s.Settings(r.Context())
	if err != nil {
		settings = nil
	}
	o := jsonx.NewObject()
	o.Set("supported", s.appleSilicon())
	o.Set("engine", s.configuredEngine(settings))
	if ov := s.engineOverride(); ov != "" {
		o.Set("override", ov)
	} else {
		o.Set("override", nil)
	}
	active := rt.Val("active")
	if active == nil {
		active = "sherpa"
	}
	o.Set("active", active)
	list := make([]any, 0, len(Engines))
	for _, e := range Engines {
		eo := jsonx.NewObject()
		eo.Set("id", e.ID)
		eo.Set("installable", e.Installable)
		eo.Set("installed", s.engineInstalled(e.ID))
		eo.Set("installing", installing.Val(e.ID))
		eo.Set("approxBytes", e.ApproxBytes)
		eo.Set("running", running.Val(e.ID) == true)
		list = append(list, eo)
	}
	o.Set("engines", list)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// engineParam is req.params.id (the router sends one that does not decode
// to Node).
func engineParam(r *http.Request) (string, bool) { return router.Param(r, "id"), true }

func (s *Service) engineOp(op string, w http.ResponseWriter, r *http.Request, needInstallable bool) error {
	id, ok := engineParam(r)
	if !ok {
		return httpx.ErrDefer
	}
	e, known := mlxEngine(id)
	if needInstallable && (!known || !e.Installable) {
		httpx.Error(w, r, http.StatusBadRequest, "unknown engine")
		return nil
	}
	if known {
		args := jsonx.NewObject()
		args.Set("engine", id)
		if _, err := s.Node(r.Context(), op, args); err != nil {
			return httpx.ErrDefer
		}
	}
	okJSON(w, r)
	return nil
}

// POST /api/tts/speech/engines/:id/install: the install runs in Node's
// runtime (its progress is Node's /speech/events).
func (s *Service) installEngine(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if id, ok := engineParam(r); ok {
		if l := s.local(); l != nil {
			l.reset(id) // G344: Node's install clears the engine's cooldown (its router.reset)
		}
	}
	return s.engineOp("install", w, r, true)
}

// POST /api/tts/speech/engines/:id/cancel
func (s *Service) cancelEngine(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	return s.engineOp("cancel", w, r, false)
}

// POST /api/tts/speech/engines/:id/remove: Node stops the engine's worker
// and its install, then Go deletes its files (removeEngine).
func (s *Service) removeEngine(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	id, ok := engineParam(r)
	if !ok {
		return httpx.ErrDefer
	}
	e, known := mlxEngine(id)
	if !known || !e.Installable {
		httpx.Error(w, r, http.StatusBadRequest, "unknown engine")
		return nil
	}
	args := jsonx.NewObject()
	args.Set("engine", id)
	rel, err := s.Node(r.Context(), "release", args)
	if err != nil {
		return httpx.ErrDefer
	}
	installing, ok := rel.Val("installing").(bool)
	if !ok {
		return httpx.ErrDefer
	}
	if l := s.local(); l != nil {
		l.stop(id) // G344: Go's worker too
	}
	if err := s.removeEngineFiles(e, installing); err != nil {
		httpx.Error(w, r, http.StatusInternalServerError, err.Error())
		return nil
	}
	okJSON(w, r)
	return nil
}

// removeEngineFiles: the marker and the engine's models; the shared runtime
// too when nothing else uses it.
func (s *Service) removeEngineFiles(e Engine, installing bool) error {
	if err := rmForce(s.marker(e.ID)); err != nil {
		return err
	}
	for _, repo := range e.Repos {
		if err := rmForce(hfRepoDir(s.mlxHf(), repo)); err != nil {
			return err
		}
	}
	anyLeft := installing
	for _, o := range Engines {
		if o.Installable && exists(s.marker(o.ID)) {
			anyLeft = true
		}
	}
	if !anyLeft {
		return rmForce(s.mlxRoot())
	}
	return nil
}

// rmForce is fs.rmSync(p, { recursive: true, force: true }).
func rmForce(p string) error {
	if err := os.RemoveAll(p); err != nil {
		return nodeFsErr("rm", p, err)
	}
	return nil
}

// --- sherpa models ----------------------------------------------------------

func (s *Service) sherpaRoot() string { return filepath.Join(s.ttsRoot(), "sherpa") }

// sherpaModel is the model dir and files for a language (sherpa/models.ts).
func (s *Service) sherpaModel(lang string) (string, []string) {
	if lang == "en" {
		return filepath.Join(s.sherpaRoot(), "kokoro-en-v0_19"), []string{"model.onnx", "voices.bin", "tokens.txt"}
	}
	return filepath.Join(s.sherpaRoot(), "vits-melo-tts-zh_en"), []string{"model.onnx", "lexicon.txt", "tokens.txt"}
}

func (s *Service) sherpaPresent(lang string) bool {
	dir, files := s.sherpaModel(lang)
	for _, f := range files {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Size() <= 0 {
			return false
		}
	}
	return true
}

// GET /api/tts/speech/model-status
func (s *Service) modelStatus(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	var p appPaths
	ok := false
	if s.idle() && s.IdleSherpa != nil { // G22: the idle child's paths
		p.sherpa, ok = s.IdleSherpa()
	}
	if !ok {
		if p, ok = s.appPaths(r.Context()); !ok {
			return httpx.ErrDefer
		}
	}
	active, ok := s.activeEngine(r.Context())
	if !ok {
		return httpx.ErrDefer
	}
	// sherpaTts.getSpeechStatus (speech-router.ts speechStatus): every MLX
	// engine reads Chinese and English, so while one is active both voices
	// are usable and speech is available even where sherpa can't run.
	mlx := active != ""
	o := jsonx.NewObject()
	o.Set("zh", mlx || s.sherpaPresent("zh"))
	o.Set("en", mlx || s.sherpaPresent("en"))
	o.Set("available", mlx || p.sherpa)
	if mlx {
		o.Set("engine", active)
	} else {
		o.Set("engine", "sherpa")
	}
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// activeEngine is speechRuntime().activeEngine() (the runtime op's
// active): the MLX engine that reads now, "" for sherpa.
func (s *Service) activeEngine(ctx context.Context) (string, bool) {
	rt, err := s.runtime(ctx)
	if err != nil {
		return "", false
	}
	switch a := rt.Val("active").(type) {
	case nil:
		return "", true
	case string:
		if _, ok := mlxEngine(a); ok {
			return a, true
		}
	}
	return "", false
}

// langOf is `req.body?.lang === 'en' ? 'en' : 'zh'`; ok=false defers a body
// express.json reads differently. No body (or one that is not JSON) is
// req.body = {} in Node: zh.
func langOf(r *http.Request, raw []byte, over bool) (string, bool) {
	if len(raw) == 0 && !over && r.Header.Get("Content-Encoding") == "" {
		return "zh", true
	}
	b, ok := body(r, raw, over)
	if !ok {
		return "", false
	}
	if b.Val("lang") == "en" {
		return "en", true
	}
	return "zh", true
}

// POST /api/tts/speech/delete-model
func (s *Service) deleteModel(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	lang, ok := langOf(r, raw, over)
	if !ok {
		return httpx.ErrDefer
	}
	dir, _ := s.sherpaModel(lang)
	if err := rmForce(dir); err != nil {
		httpx.Error(w, r, http.StatusInternalServerError, err.Error())
		return nil
	}
	okJSON(w, r)
	return nil
}

// --- reference voice --------------------------------------------------------

var referenceExts = []string{"wav", "mp3", "flac", "ogg"}

const maxReferenceBytes = 30 * 1024 * 1024

// posixExtname is Node's path.posix.extname, step for step.
func posixExtname(p string) string {
	startDot, startPart, end := -1, 0, -1
	matchedSlash := true
	preDotState := 0
	for i := len(p) - 1; i >= 0; i-- {
		c := p[i]
		if c == '/' {
			if !matchedSlash {
				startPart = i + 1
				break
			}
			continue
		}
		if end == -1 {
			matchedSlash = false
			end = i + 1
		}
		if c == '.' {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = -1
		}
	}
	if startDot == -1 || end == -1 || preDotState == 0 ||
		(preDotState == 1 && startDot == end-1 && startDot == startPart+1) {
		return ""
	}
	return p[startDot:end]
}

// saveReferenceAudio is voice.ts's: the clip under its content hash, and
// no other custom clip left beside it.
func saveReferenceAudio(name string, data []byte, dir string) (string, error) {
	ext := strings.ToLower(strings.TrimPrefix(posixExtname(name), "."))
	okExt := false
	for _, e := range referenceExts {
		okExt = okExt || e == ext
	}
	if !okExt {
		shown := ext
		if shown == "" {
			shown = "?"
		}
		return "", errors.New("unsupported audio type: ." + shown + " (use " + strings.Join(referenceExts, ", ") + ")")
	}
	if len(data) == 0 {
		return "", errors.New("the audio file is empty")
	}
	if len(data) > maxReferenceBytes {
		return "", errors.New("the audio file is too large (max 30 MB)")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", nodeFsErr("mkdir", dir, err)
	}
	sum := sha256.Sum256(data)
	file := "custom-" + hex.EncodeToString(sum[:])[:12] + "." + ext
	dest := filepath.Join(dir, file)
	if !exists(dest) {
		tmp := dest + ".part"
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			return "", nodeFsErr("open", tmp, err)
		}
		if err := os.Rename(tmp, dest); err != nil {
			return "", nodeFsErr("rename", tmp+"' -> '"+dest, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nodeFsErr("scandir", dir, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "custom-") && e.Name() != file {
			if err := rmForce(filepath.Join(dir, e.Name())); err != nil {
				return "", err
			}
		}
	}
	return dest, nil
}

// POST /api/tts/speech/reference-voice
func (s *Service) referenceVoice(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	var name, data any
	if !(len(raw) == 0 && !over && r.Header.Get("Content-Encoding") == "") {
		b, ok := body(r, raw, over)
		if !ok {
			return httpx.ErrDefer
		}
		name, data = b.Val("name"), b.Val("data")
	}
	ns, ok1 := name.(string)
	ds, ok2 := data.(string)
	if !ok1 || !ok2 {
		httpx.Error(w, r, http.StatusBadRequest, "name and data (base64) are required")
		return nil
	}
	if s.isWin() && strings.ContainsAny(ns, `\:`) {
		return httpx.ErrDefer // win32 path.extname reads these differently
	}
	var buf []byte
	if ds != "" {
		var ok bool
		if buf, ok = people.DecodeBase64(ds); !ok {
			return httpx.ErrDefer // Buffer.from's lenient decoding
		}
	}
	dest, err := saveReferenceAudio(ns, buf, filepath.Join(s.ttsRoot(), "voices"))
	if err != nil {
		httpx.Error(w, r, http.StatusBadRequest, err.Error())
		return nil
	}
	o := jsonx.NewObject()
	o.Set("path", dest)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}
