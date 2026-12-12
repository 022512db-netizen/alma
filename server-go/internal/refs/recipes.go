package refs

// go-bridge(recipes): 合成配方表, electron/references/recipes.ts. The
// turn-end evaluation (Node's thread_generating:false gate posts
// {op:'turn-end', threadId} to RecipesNodePath), GET /api/refs/recipes and
// POST /api/refs/recipes/state are Go's. The gate itself stays in Node's
// broadcastThreadSync, the one ordered choke point every broadcast (a Go
// turn's included) goes through.
//
// Wherever Go cannot reproduce Node's read or write exactly (a read that
// would repair, a value Node would String() or throw on, a cut through a
// surrogate pair), the turn-end evaluation runs in Node (threads-rt
// "recipes-eval") and the routes defer. ALMA_NODE_RECIPES=1 keeps all of it
// in Node.

import (
	"context"
	"database/sql"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

const (
	// RecipesNodePath is where Node's turn-end gate hands a thread over.
	RecipesNodePath = "/__alma_go/recipes-node"
	// RecipesEnv tells the Node child Go evaluates recipes.
	RecipesEnv = "ALMA_GO_RECIPES_URL"
	// recipeDelay is scheduleRecipeEvaluation's setTimeout.
	recipeDelay = 250 * time.Millisecond
	// maxReferenceLabel is core.ts MAX_REFERENCE_LABEL_LENGTH.
	maxReferenceLabel = 80
)

// RecipesEnabled is false under ALMA_NODE_RECIPES=1.
func RecipesEnabled() bool { return os.Getenv("ALMA_NODE_RECIPES") != "1" }

// recipeSignals is ThreadSignals. The sets keep insertion order, as a JS
// Set does.
type recipeSignals struct {
	threadID     string
	userTurns    int
	toolNames    []string
	mcpToolNames []string
	filesWritten []string
	attachments  []string
	refKinds     map[string]bool // a NULL to_kind is refKindNull
	hasRulesRef  bool
	corrections  int
	userAnchors  []recipeAnchor
}

type recipeAnchor struct{ id, slotID, text string }

const refKindNull = "\x00null"

func addOrdered(set []string, v string) []string {
	for _, x := range set {
		if x == v {
			return set
		}
	}
	return append(set, v)
}

// correctionHints is CORRECTION_HINTS. The regexp has no u flag, so /i
// folds ASCII letters only (a non-ASCII letter never canonicalizes to an
// ASCII one), and the CJK alternatives have no case.
var correctionHints = []string{"不对", "不是", "重新", "再改", "改成", "应该是", "换成", "按照", "注意", "修正", "错了",
	"not right", "instead", "actually", "redo", "change it", "should be"}

func hasCorrectionHint(text string) bool {
	lower := strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, text)
	for _, h := range correctionHints {
		if strings.Contains(lower, h) {
			return true
		}
	}
	return false
}

func completedToolPart(part *jsonx.Object) bool {
	st, _ := part.Val("state").(string)
	return st == "done" || st == "output-available"
}

// recipeParts is `m.message.parts || []` as for…of walks it: a string's
// characters have no type, so they count for nothing; any other truthy
// non-array throws in Node.
func recipeParts(msg *jsonx.Object) ([]any, error) {
	v := msg.Val("parts")
	if !jsonx.Truthy(v) {
		return nil, nil
	}
	switch x := v.(type) {
	case []any:
		return x, nil
	case string:
		return nil, nil
	}
	return nil, httpx.DeferBecause("recipes: parts not an array")
}

// partObject is a part as `part.type` reads it: null throws, a primitive
// or an array has no type.
func partObject(p any) (*jsonx.Object, error) {
	if p == nil {
		return nil, httpx.DeferBecause("recipes: null part")
	}
	o, _ := jsonx.AsObject(p)
	return o, nil
}

// computeRecipeSignals is computeThreadSignals: nil when the thread does
// not exist.
func computeRecipeSignals(tx *sql.Tx, threadID string) (*recipeSignals, error) {
	// getThreadWithMessages reads a thread whose turn is running too (its
	// stored rows): an evaluation timed after one turn's end may run while
	// the next streams.
	thread, err := threadshttp.ReadThreadLive(tx, threadID)
	if err != nil || thread == nil {
		return nil, err
	}
	sg := &recipeSignals{threadID: threadID, refKinds: map[string]bool{}}
	list, _ := thread.Val("messages").([]any)
	for _, row := range list {
		m, ok := jsonx.AsObject(row)
		if !ok {
			return nil, httpx.DeferBecause("recipes: row not an object")
		}
		msg, ok := jsonx.AsObject(m.Val("message"))
		if !ok {
			return nil, httpx.DeferBecause("recipes: message not an object")
		}
		parts, err := recipeParts(msg)
		if err != nil {
			return nil, err
		}
		switch msg.Val("role") {
		case "user":
			sg.userTurns++
			text, ok := uiMessageText(msg)
			if !ok {
				return nil, httpx.DeferBecause("recipes: text not a string") // String() of it
			}
			id, _ := m.Val("id").(string)
			slot := id
			if v := m.Val("slotId"); jsonx.Truthy(v) {
				if slot, ok = v.(string); !ok {
					return nil, httpx.DeferBecause("recipes: slot id not a string")
				}
			}
			anchor, ok := clip(text, 60)
			if !ok {
				return nil, httpx.DeferBecause("recipes: anchor cuts a surrogate pair")
			}
			sg.userAnchors = append(sg.userAnchors, recipeAnchor{id, slot, anchor})
			if sg.userTurns > 1 && hasCorrectionHint(text) {
				sg.corrections++
			}
			for _, p := range parts {
				part, err := partObject(p)
				if err != nil {
					return nil, err
				}
				if part == nil || part.Val("type") != "file" {
					continue
				}
				if name, isStr := part.Val("filename").(string); isStr {
					sg.attachments = append(sg.attachments, name)
				}
			}
		case "assistant":
			for _, p := range parts {
				part, err := partObject(p)
				if err != nil {
					return nil, err
				}
				if part == nil {
					continue
				}
				typ, _ := part.Val("type").(string)
				if typ == "dynamic-tool" && completedToolPart(part) {
					var name string
					switch x := part.Val("toolName").(type) {
					case nil:
						name = "tool"
					case string:
						name = x
					case bool:
						name = map[bool]string{true: "true", false: "false"}[x]
					default:
						return nil, httpx.DeferBecause("recipes: tool name not a string") // String() of it
					}
					sg.mcpToolNames = addOrdered(sg.mcpToolNames, name)
					continue
				}
				if !strings.HasPrefix(typ, "tool-") || !completedToolPart(part) {
					continue
				}
				name := typ[len("tool-"):]
				if strings.Contains(name, "__") {
					sg.mcpToolNames = addOrdered(sg.mcpToolNames, name)
				} else {
					sg.toolNames = addOrdered(sg.toolNames, name)
				}
				if name == "Write" || name == "Edit" {
					if in, ok := jsonx.AsObject(part.Val("input")); ok {
						if fp, isStr := in.Val("file_path").(string); isStr {
							sg.filesWritten = append(sg.filesWritten, fp)
						}
					}
				}
			}
		}
	}
	var files []string
	for _, f := range sg.filesWritten {
		files = addOrdered(files, f)
	}
	sg.filesWritten = files
	rows, err := tx.Query(`SELECT "to_kind" FROM "reference_links" WHERE "thread_id" = ? ORDER BY "id" ASC`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind any
		if err := rows.Scan(&kind); err != nil {
			return nil, err
		}
		switch k := kind.(type) {
		case nil:
			sg.refKinds[refKindNull] = true
		case string:
			sg.refKinds[k] = true
			if k == "prompt" || k == "snippet" {
				sg.hasRulesRef = true
			}
		case []byte:
			sg.refKinds[string(k)] = true
			if s := string(k); s == "prompt" || s == "snippet" {
				sg.hasRulesRef = true
			}
		default:
			return nil, httpx.DeferBecause("recipes: ref kind a number") // a Set keeps 1 and "1" apart
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return sg, nil
}

type recipeSlot struct {
	key, label string
	filled     func(s *recipeSignals) bool
}

type recipe struct {
	id, title, description string
	slots                  []recipeSlot
}

// recipes is RECIPES.
var recipes = []recipe{
	{
		id:          "repeatable-doc-task",
		title:       "可重复的文档/报表任务",
		description: "输入材料 + 多轮口径修正 + 成功产出 —— 可以提取成一个下次直接运行的任务。",
		slots: []recipeSlot{
			{"input", "输入材料（附件或文件引用）", func(s *recipeSignals) bool { return len(s.attachments) > 0 || s.refKinds["file"] }},
			{"rules", "统计/格式口径（修正轮次或规则引用）", func(s *recipeSignals) bool { return s.corrections >= 2 || s.hasRulesRef }},
			{"toolchain", "成功的工具链", func(s *recipeSignals) bool { return len(s.toolNames) > 0 || len(s.mcpToolNames) > 0 }},
			{"output", "最终产出（写出的文件）", func(s *recipeSignals) bool { return len(s.filesWritten) > 0 }},
		},
	},
	{
		id:          "mcp-pipeline",
		title:       "固定的 MCP 处理流程",
		description: "外部工具（MCP）+ 固定格式产出 —— 可以提取成放入新材料即可复跑的流程。",
		slots: []recipeSlot{
			{"material", "输入材料", func(s *recipeSignals) bool {
				return len(s.attachments) > 0 || s.refKinds["file"] || s.refKinds["snippet"]
			}},
			{"mcp", "成功的 MCP 工具调用", func(s *recipeSignals) bool { return len(s.mcpToolNames) > 0 }},
			{"output", "固定格式产出", func(s *recipeSignals) bool { return len(s.filesWritten) > 0 }},
		},
	},
	{
		id:          "thread-to-workflow",
		title:       "把这次对话提炼成工作流",
		description: "这条线程已经跑通了一件多步骤的事 —— 可以提炼成 Skill/工作流，下次一句话复用。",
		slots: []recipeSlot{
			{"depth", "足够的来回打磨（≥5 个用户回合）", func(s *recipeSignals) bool { return s.userTurns >= 5 }},
			{"work", "实际产出（文件或多种工具）", func(s *recipeSignals) bool {
				return len(s.filesWritten) > 0 || len(s.toolNames)+len(s.mcpToolNames) >= 3
			}},
			{"materials", "沉淀的材料（引用过的对象）", func(s *recipeSignals) bool { return len(s.refKinds) > 0 }},
		},
	},
}

// sanitizeReferenceLabel is core.ts sanitizeReferenceLabel; ok=false for
// a cut through a surrogate pair.
func sanitizeReferenceLabel(in string) (string, bool) {
	s := strings.Map(func(r rune) rune {
		switch r {
		case '[', ']', '(', ')':
			return ' '
		}
		return r
	}, in)
	// [\r\n\t]+ → ' ' is part of the \s+ collapse.
	cleaned := jsonx.TrimJS(collapseSpace(s))
	if cleaned == "" {
		return "untitled", true
	}
	if len16(cleaned) <= maxReferenceLabel {
		return cleaned, true
	}
	head, cut := slice16(cleaned, maxReferenceLabel-1)
	if cut {
		return "", false
	}
	return trimEndJS(head) + "…", true
}

func firstN(list []string, n int) []string {
	if len(list) > n {
		return list[:n]
	}
	return list
}

// buildExtractPrompt is buildExtractPrompt.
func buildExtractPrompt(rc *recipe, sg *recipeSignals, thread *jsonx.Object) (string, error) {
	title := ""
	if v := thread.Val("title"); jsonx.Truthy(v) {
		var isStr bool
		if title, isStr = v.(string); !isStr {
			return "", httpx.DeferBecause("recipes: title not a string")
		}
	}
	label, ok := sanitizeReferenceLabel(title)
	if !ok {
		return "", httpx.DeferBecause("recipes: title label")
	}
	materials := []string{"- 本次会话 @[" + label + "](" + FormatURI("thread", sg.threadID) + ")"}
	for _, a := range firstAnchors(sg.userAnchors, 4) {
		short, ok := clip(a.text, 30)
		if !ok {
			return "", httpx.DeferBecause("recipes: anchor cuts a surrogate pair")
		}
		if short == "" {
			short = "用户消息"
		}
		if label, ok = sanitizeReferenceLabel(short); !ok {
			return "", httpx.DeferBecause("recipes: anchor label")
		}
		materials = append(materials, "- 关键回合 @["+label+"]("+FormatURI("thread", sg.threadID, "message", a.slotID)+")")
	}
	if len(sg.filesWritten) > 0 {
		materials = append(materials, "- 产出文件: "+strings.Join(firstN(sg.filesWritten, 5), ", "))
	}
	if len(sg.mcpToolNames) > 0 {
		materials = append(materials, "- 用到的 MCP 工具: "+strings.Join(firstN(sg.mcpToolNames, 6), ", "))
	}
	if len(sg.toolNames) > 0 {
		materials = append(materials, "- 用到的工具: "+strings.Join(firstN(sg.toolNames, 8), ", "))
	}
	lines := []string{"请把这条线程里已经跑通的「" + rc.title + "」提取成一个可复用、可追溯的对象（用 alchemy 炼丹炉技能）。", "", "材料："}
	lines = append(lines, materials...)
	lines = append(lines, "", "要求：先读取上面引用的回合还原口径与流程；选择最合适的形态（Skill / 定时任务 / Agent / 计划模板）并直接创建；名字用中文、贴合任务；创建完成后给出对象的 alma:// 引用,并说明下次如何一句话使用。")
	return strings.Join(lines, "\n"), nil
}

func firstAnchors(list []recipeAnchor, n int) []recipeAnchor {
	if len(list) > n {
		return list[:n]
	}
	return list
}

// readyRecipe is a fresh or open ReadyRecipe, with its id for the marks.
type readyRecipe struct {
	id  string
	obj *jsonx.Object
}

// evaluateRecipes is evaluateRecipes inside tx.
func evaluateRecipes(tx *sql.Tx, threadID string) (fresh, open []readyRecipe, all []any, err error) {
	sg, err := computeRecipeSignals(tx, threadID)
	if err != nil {
		return nil, nil, nil, err
	}
	thread, err := threadshttp.ThreadRow(tx, threadID)
	if err != nil {
		return nil, nil, nil, err
	}
	all = []any{}
	if sg == nil || thread == nil {
		return nil, nil, all, nil
	}
	// (thread.metadata)?.recipeState ?? {}, then state[recipe.id]: only an
	// object has the recipes' (non-index) keys.
	var state *jsonx.Object
	if meta, ok := jsonx.AsObject(thread.Val("metadata")); ok {
		state, _ = jsonx.AsObject(meta.Val("recipeState"))
	}
	for i := range recipes {
		rc := &recipes[i]
		slots := make([]any, len(rc.slots))
		every := true
		for j, sl := range rc.slots {
			f := sl.filled(sg)
			every = every && f
			slots[j] = obj("key", sl.key, "label", sl.label, "filled", f)
		}
		all = append(all, obj("id", rc.id, "title", rc.title, "slots", slots))
		if !every {
			continue
		}
		prompt, err := buildExtractPrompt(rc, sg, thread)
		if err != nil {
			return nil, nil, nil, err
		}
		ready := readyRecipe{rc.id, obj("id", rc.id, "title", rc.title, "description", rc.description, "slots", slots, "extractPrompt", prompt)}
		var st any
		if state != nil {
			st = state.Val(rc.id)
		}
		if st == "dismissed" || st == "extracted" {
			continue
		}
		open = append(open, ready)
		if !jsonx.Truthy(st) {
			fresh = append(fresh, ready)
		}
	}
	return fresh, open, all, nil
}

// recipeRuntime is scheduleRecipeEvaluation's pendingEval set; mu keeps
// one evaluation at a time, as on Node's event loop.
type recipeRuntime struct {
	mu      sync.Mutex
	pending map[string]bool
	eval    sync.Mutex
}

var recipeRT = &recipeRuntime{pending: map[string]bool{}}

// RecipesTurnEnd is the turn-end entry of Go's hub (Node idle): what
// Node's gate posts to RecipesNodePath.
func (s *Service) RecipesTurnEnd(threadID string) { s.scheduleRecipes(threadID) }

// scheduleRecipes is scheduleRecipeEvaluation: one evaluation per thread
// 250 ms after the first turn end that asked for it.
func (s *Service) scheduleRecipes(threadID string) {
	recipeRT.mu.Lock()
	if recipeRT.pending[threadID] {
		recipeRT.mu.Unlock()
		return
	}
	recipeRT.pending[threadID] = true
	recipeRT.mu.Unlock()
	time.AfterFunc(recipeDelay, func() {
		recipeRT.mu.Lock()
		delete(recipeRT.pending, threadID)
		recipeRT.mu.Unlock()
		s.runRecipes(threadID)
	})
}

// runRecipes is the timer's body: every fresh recipe is marked notified
// and announced with recipe_ready. The evaluation and its marks share one
// transaction (Node runs them in one tick); the frames follow the commit,
// in order. Where Go cannot reproduce it, Node runs the same body.
func (s *Service) runRecipes(threadID string) {
	recipeRT.eval.Lock()
	defer recipeRT.eval.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var fresh []readyRecipe
	err := errDefer
	if db := s.db(); db != nil && threadshttp.RepairForRead(ctx, db, threadID) == nil {
		// computeThreadSignals' getThreadWithMessages writes its repairs
		// first; one Go cannot make leaves the whole run to Node.
		err = threadshttp.WriteTx(ctx, db, func(tx *sql.Tx) error {
			var err error
			if fresh, _, _, err = evaluateRecipes(tx, threadID); err != nil {
				return err
			}
			for _, rc := range fresh {
				if err := threadshttp.MarkRecipeState(tx, threadID, rc.id, "notified"); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err != nil {
		log.Printf("[recipes] thread %s: not evaluated in Go: %v", threadID, err)
		s.recipesInNode(ctx, threadID)
		return
	}
	for _, rc := range fresh {
		s.effect(nil, "recipe_ready", obj("threadId", threadID, "recipe", rc.obj)) //nolint:errcheck // logged
	}
	if len(fresh) > 0 {
		log.Printf("[recipes] thread %s: %d recipe(s) ready, evaluated in Go", threadID, len(fresh))
	}
}

// recipesInNode runs the evaluation in Node (threads-rt "recipes-eval").
func (s *Service) recipesInNode(ctx context.Context, threadID string) {
	if s.Bridge == nil {
		log.Printf("[recipes] thread %s: no Node bridge for the evaluation", threadID)
		return
	}
	if _, err := s.Bridge.ThreadsRT(ctx, obj("op", "recipes-eval", "threadId", threadID)); err != nil {
		log.Printf("[recipes] thread %s: Node evaluation: %v", threadID, err)
		return
	}
	log.Printf("[recipes] thread %s: evaluated in Node", threadID)
}

// ServeRecipesNode answers Node's POST /__alma_go/recipes-node:
// {op:'turn-end', threadId} is scheduleRecipeEvaluation.
func (s *Service) ServeRecipesNode(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v, err := jsonx.Parse(data)
	o, ok := jsonx.AsObject(v)
	if err != nil || !ok || o.Val("op") != "turn-end" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	threadID, ok := o.Val("threadId").(string)
	if !ok {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.scheduleRecipes(threadID)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// GET /api/refs/recipes
func (s *Service) getRecipes(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	v, ok := query(r)
	if !ok {
		return httpx.DeferBecause("bad query")
	}
	threadID, _ := qstr(v, "threadId")
	if threadID == "" {
		httpx.Error(w, r, 400, "threadId is required")
		return nil
	}
	if !RecipesEnabled() {
		return httpx.DeferBecause("recipes in Node")
	}
	db := s.db()
	if db == nil {
		return httpx.DeferBecause("no db")
	}
	if err := threadshttp.RepairForRead(r.Context(), db, threadID); err != nil {
		return recipeDefer(err, "repair") // a repair only Node's read makes
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		return httpx.DeferBecause("db begin")
	}
	defer tx.Rollback() //nolint:errcheck
	_, open, all, err := evaluateRecipes(tx, threadID)
	if err != nil {
		return recipeDefer(err, "read error") // Node's 500 text, or its repairing read
	}
	list := make([]any, len(open))
	for i, rc := range open {
		list[i] = rc.obj
	}
	httpx.JSON(w, r, 200, obj("threadId", threadID, "open", list, "all", all))
	return nil
}

// POST /api/refs/recipes/state
func (s *Service) recipeState(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.DeferBecause("bad body")
	}
	st, _ := b.Val("state").(string)
	if !jsonx.Truthy(b.Val("threadId")) || !jsonx.Truthy(b.Val("recipeId")) || (st != "dismissed" && st != "extracted") {
		httpx.Error(w, r, 400, "threadId, recipeId and state (dismissed|extracted) are required")
		return nil
	}
	threadID, ok1 := b.Val("threadId").(string)
	recipeID, ok2 := b.Val("recipeId").(string)
	if !RecipesEnabled() {
		return httpx.DeferBecause("recipes in Node")
	}
	if !ok1 || !ok2 {
		return httpx.DeferBecause("id not a string") // coerced in Node
	}
	db := s.db()
	if db == nil {
		return httpx.DeferBecause("no db")
	}
	recipeRT.eval.Lock()
	defer recipeRT.eval.Unlock()
	err := threadshttp.WriteTx(r.Context(), db, func(tx *sql.Tx) error {
		return threadshttp.MarkRecipeState(tx, threadID, recipeID, st)
	})
	if err != nil {
		return recipeDefer(err, "write error")
	}
	httpx.JSON(w, r, 200, obj("ok", true))
	return nil
}

// recipeDefer leaves a recipes route to Node with err's own why, else
// other (G451: "proxy GET /api/refs/recipes" woke Node saying nothing).
func recipeDefer(err error, other string) error {
	if why := httpx.DeferWhy(err); why != "" {
		return httpx.DeferBecause(why)
	}
	return httpx.DeferBecause(other)
}
