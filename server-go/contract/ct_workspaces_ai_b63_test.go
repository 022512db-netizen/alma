//go:build contract

package contract

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// b63Hash is a commit name in a conflict marker (it changes every run).
var b63Hash = regexp.MustCompile(`(>>>>>>>|<<<<<<<) [0-9a-f]{7,40}`)

// b63Prompt is the last user message and the token cap of a chat request.
func b63Prompt(t *testing.T, llm *mockllm.Server, marker string) string {
	t.Helper()
	req, ok := llm.WaitFor(5*time.Second, bodyHas(marker))
	if !ok {
		t.Fatalf("no request with %q", marker)
	}
	var user string
	if msgs, _ := req.JSON["messages"].([]any); len(msgs) > 0 {
		if m, _ := msgs[len(msgs)-1].(map[string]any); m != nil {
			user, _ = m["content"].(string)
		}
	}
	limit := "none"
	for _, k := range []string{"max_tokens", "max_completion_tokens"} {
		if v, ok := req.JSON[k]; ok {
			b, _ := json.Marshal(v)
			limit = k + "=" + string(b)
		}
	}
	return limit + " " + strconv.Quote(user)
}

// TestCtWorkspacesGitAIB63 covers the tool-model git routes (B63) word
// for word: the conflict prompt with and without a context, the
// confidence parsing, a failing model in resolve-all-ai, which results are
// written, and the commit message's diff truncation and quote stripping.
// Node, Go, go-proxy and TURNS share one golden.
func TestCtWorkspacesGitAIB63(t *testing.T) {
	// route: POST /api/workspaces/:id/git/generate-commit-message
	// route: POST /api/workspaces/:id/git/conflicts/resolve-ai
	// route: POST /api/workspaces/:id/git/conflicts/resolve-all-ai
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ctPatchSettingsUndo(t, c, map[string]any{"toolModel": map[string]any{"model": model}})

	var lines []string
	add := func(name string, r *ctResp) {
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+strings.TrimSpace(string(r.Body)))
	}

	repo := ctConflictRepo(t, "a.txt", "b.txt", "c.txt")
	id := str(ctWorkspace(t, c, repo)["id"])
	p := "/api/workspaces/" + esc(id)
	c.post(p+"/git/rebase", map[string]any{"onto": "main"}).Want(200)

	llm.On(bodyHas("Resolve this merge conflict in file: a.txt"), mockllm.Reply{Text: " a merged \n---EXPLANATION---\n Took main. confidence:  Low trailing\n"})
	llm.On(bodyHas("Resolve this merge conflict in file: b.txt"), mockllm.Reply{Status: 400, ErrorMessage: "ct-b63 refused"})
	llm.On(bodyHas("Resolve this merge conflict in file: c.txt"), mockllm.Reply{Text: "c only, no explanation\n"})
	add("resolve-ai string context", c.post(p+"/git/conflicts/resolve-ai", map[string]any{"filePath": "a.txt", "context": "not an object"}))
	lines = append(lines, "prompt a (no context): "+b63Prompt(t, llm, "file: a.txt"))
	s, _ := ctReadFile(t, repo, "a.txt")
	lines = append(lines, "a.txt after: "+strconv.Quote(s))

	add("resolve-all-ai", c.post(p+"/git/conflicts/resolve-all-ai", map[string]any{"context": map[string]any{
		"prTitle": "ct title", "prDescription": "", "targetBranch": "dev", "branchName": "ignored",
	}}))
	for _, f := range []string{"b.txt", "c.txt"} {
		lines = append(lines, "prompt "+f+": "+b63Prompt(t, llm, "file: "+f))
		s, _ := ctReadFile(t, repo, f)
		lines = append(lines, f+" after: "+strconv.Quote(s))
	}
	lines = append(lines, "conflicts after: "+strconv.Itoa(len(c.get(p + "/git/conflicts").Want(200).Obj()["conflicts"].([]any))))
	add("resolve-ai none left", c.post(p+"/git/conflicts/resolve-ai", map[string]any{"filePath": "c.txt"}))
	add("resolve-ai non-string", c.post(p+"/git/conflicts/resolve-ai", map[string]any{"filePath": 1}))
	add("resolve-all-ai bad workspace", c.post("/api/workspaces/ct-no-such-ws/git/conflicts/resolve-all-ai", map[string]any{}))

	// generate-commit-message: a diff over 8000 UTF-16 units is cut.
	c.post(p+"/git/rebase/abort", map[string]any{}).Want(200)
	ctWriteFile(t, repo, "big.txt", strings.Repeat("é", 9000)+"\n")
	c.post(p+"/git/stage-all", map[string]any{}).Want(200)
	llm.On(bodyHas("generates concise git commit messages"), mockllm.Reply{Text: "  'feat: add big file\"\n"})
	add("commit message", c.post(p+"/git/generate-commit-message", map[string]any{}))
	req, ok := llm.WaitFor(5*time.Second, bodyHas("generates concise git commit messages"))
	if !ok {
		t.Fatal("no commit message request")
	}
	msgs, _ := req.JSON["messages"].([]any)
	user, _ := msgs[len(msgs)-1].(map[string]any)["content"].(string)
	lines = append(lines, "commit prompt: units="+strconv.Itoa(len(utf16.Encode([]rune(user))))+
		" head="+strconv.Quote(user[:strings.Index(user, "\n\n")+2])+
		" tail="+strconv.Quote(user[len(user)-22:]))
	for i, l := range lines {
		lines[i] = b63Hash.ReplaceAllString(l, "$1 <hash>")
	}
	goldenCompare(t, "workspaces_git_ai_b63.golden", lines)
}
