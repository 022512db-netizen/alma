package threadshttp

// Turn begin S3 (PLAN.md "Turn begin in Go"): the auto worktree of a
// thread's first turn (server.ts prepareTurn, "Auto-create a worktree for
// this thread"). Node decides that the turn gets one, then POSTs
// {threadId, workspaceId, userText} to WorktreePath; Go makes the worktree
// and its workspaces row (workspaces.CreateAutoWorktree), points the thread
// at it, broadcasts workspace_created and thread_updated, and in the
// background asks the tool model for a branch name
// (generateBranchNameFromUserMessage) and renames the branch
// (workspace_updated). It answers {"workspacePath": string|null}: the
// worktree's path, or — not a git repository, or a failure, which Go logs
// as Node's catch does — the project's own path. {"fallback": reason}
// means nothing was done and Node runs its own code: a bad body, no such
// thread or workspace, or a tool model Go does not build (a `plugin:`
// provider, a provider type toolgen leaves to Node) for a turn whose text
// would be sent to it.
//
// Kill switch ALMA_NODE_GEN_WORKTREE=1 (or the lifecycle endgame's
// ALMA_NODE_GEN_OWNER=1, ALMA_NODE_GEN_REGISTRY=1): Go does not hand Node
// WorktreeEnv, and Node makes the worktree itself.

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/toolgen"
	"github.com/yetone/alma/server-go/internal/toolmodel"
)

const (
	// GroupWorktree is turn begin S3's route-group name (go-proxy leaves it
	// in Node).
	GroupWorktree = "turn-worktree"
	// WorktreePath is where Node's prepareTurn asks for an auto worktree.
	WorktreePath = "/__alma_go/turn/worktree"
	// WorktreeEnv tells the Node child Go makes auto worktrees.
	WorktreeEnv = "ALMA_GO_WORKTREE_URL"
)

// AutoWorktree is a worktree made for a thread (workspaces.AutoWorktree;
// threadshttp cannot import workspaces, which imports refs).
type AutoWorktree struct {
	Workspace  any // the new workspaces row
	ID         string
	Path       string
	Branch     string
	ParentName string
}

// ErrNoWorkspace: Create's parent row is gone.
var ErrNoWorkspace = errors.New("threadshttp: no such workspace")

// Worktrees makes auto worktrees (server.go wires workspaces' git in).
type Worktrees struct {
	Gen *toolgen.Service
	// Create is workspaces.CreateAutoWorktree: nil, nil = not a git
	// repository.
	Create func(ctx context.Context, db *sql.DB, workspaceID string) (*AutoWorktree, error)
	// Rename is workspaces.RenameAutoWorktree.
	Rename func(ctx context.Context, db *sql.DB, id, dir, oldBranch, newBranch, parentName string) (any, error)
}

// WorktreeEnabled: turn begin S3 is on.
func WorktreeEnabled() bool {
	return os.Getenv("ALMA_NODE_GEN_WORKTREE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

const branchInstructions = `You are a helpful assistant that generates valid git branch names from user requests.

Analyze the user's message to understand what they want to do, then create a concise, descriptive branch name.

Rules for the branch name:
1. Use only lowercase letters (a-z), numbers (0-9), and hyphens (-)
2. No spaces, underscores, or special characters
3. Must be 3-50 characters long
4. Should be descriptive and capture the main task or topic from the user's request
5. Use hyphens to separate words (kebab-case)
6. If the message is in a non-English language (Chinese, Japanese, etc.), translate the meaning to English first, then create the branch name
7. Focus on the core intent/task, ignore conversational fluff

Examples:
- "帮我添加一个深色模式的切换按钮" → "add-dark-mode-toggle"
- "Can you fix the authentication bug where users can't login?" → "fix-auth-login-bug"
- "我想实现用户注册功能，包括邮箱验证" → "implement-user-registration"
- "データベースのクエリを最適化してください" → "optimize-database-queries"
- "Please refactor the payment module to use Stripe API" → "refactor-payment-stripe-api"

Output ONLY the branch name, nothing else.`

// branchToolModel is the tool model generateBranchNameFromUserMessage
// would use: ok=false when Node must make the call (nothing sent); pid ""
// when there is none (Node logs and returns null).
type branchToolModel struct {
	pid, mid string
	why      string // the log line for a missing model
}

func (s *Service) resolveBranchModel(ctx context.Context, db *sql.DB) (branchToolModel, bool) {
	if s.Worktrees == nil || s.Worktrees.Gen == nil {
		return branchToolModel{}, false
	}
	res, err := toolmodel.Resolve(db, false)
	if err != nil {
		return branchToolModel{}, false
	}
	var model string
	switch m := res.Val("model").(type) {
	case string:
		model = m
	case nil:
	default:
		return branchToolModel{}, false
	}
	if model == "" {
		return branchToolModel{why: "[BranchGen] No tool model available"}, true
	}
	pid, mid, ok := embeddings.ParseModelString(model)
	if !ok {
		return branchToolModel{why: "[BranchGen] Invalid tool model format"}, true
	}
	lm, err := s.Worktrees.Gen.Model(ctx, pid, mid, toolgen.Usage{})
	if err != nil {
		return branchToolModel{}, false
	}
	if lm == nil {
		return branchToolModel{why: "[BranchGen] Tool model provider not available"}, true
	}
	return branchToolModel{pid: pid, mid: mid}, true
}

// branchFromAnswer is generateBranchNameFromUserMessage's reading of the
// model's text: trim, one quote off each end, sanitize; under 3 characters
// is null.
func branchFromAnswer(text string) (string, bool) {
	s, _ := slugFromAnswer(text)
	return s, len(s) >= 3
}

// generateBranchName is generateBranchNameFromUserMessage ("" = null).
func (s *Service) generateBranchName(ctx context.Context, m branchToolModel, text string) string {
	if m.pid == "" {
		log.Print(m.why)
		return ""
	}
	answer, ok, err := s.Worktrees.Gen.Text(ctx, m.pid, m.mid, branchInstructions, text, toolgen.Usage{MinReasoning: true})
	if err != nil {
		log.Printf("[BranchGen] Failed to generate branch name: %v", err)
		return ""
	}
	if !ok {
		log.Printf("[BranchGen] Tool model provider not available")
		return ""
	}
	branch, ok := branchFromAnswer(answer)
	if !ok {
		log.Printf("[BranchGen] Generated branch name was invalid or too short")
		return ""
	}
	log.Printf("[BranchGen] Generated branch name: %q from user message", branch)
	return branch
}

// ServeWorktree answers Node's auto worktree request.
func (s *Service) ServeWorktree(w http.ResponseWriter, r *http.Request) {
	o := jsonx.NewObject()
	answer := func() { httpx.JSON(w, r, 200, o) }
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	var threadID, workspaceID, text string
	okT, okW, okX := false, false, false
	if err == nil {
		if v, err := jsonx.Parse(raw); err == nil {
			if in, ok := jsonx.AsObject(v); ok {
				threadID, okT = in.Val("threadId").(string)
				workspaceID, okW = in.Val("workspaceId").(string)
				text, okX = in.Val("userText").(string)
			}
		}
	}
	if !okT || !okW || !okX || threadID == "" || workspaceID == "" || loneSurrogate.Match(raw) {
		o.Set("fallback", "body")
		answer()
		return
	}
	path, fallback := s.AutoWorktreeTurn(r.Context(), threadID, workspaceID, text)
	if fallback != "" {
		o.Set("fallback", fallback)
	} else {
		o.Set("workspacePath", path)
	}
	answer()
}

// AutoWorktreeTurn is the auto worktree step of a thread's first turn
// (ServeWorktree's work, and G219's Node-less turn): path is the turn's
// workspace path, the worktree's or (not a git repository, a failure) the
// project's own, nil for none; fallback != "" means nothing was done and
// Node makes it (db, workspace, toolmodel).
func (s *Service) AutoWorktreeTurn(ctx context.Context, threadID, workspaceID, text string) (path any, fallback string) {
	db, err := s.writeDB()
	if err != nil || s.Worktrees == nil || s.Worktrees.Create == nil || s.Worktrees.Rename == nil {
		return nil, "db"
	}
	parent, err := workspacePath(ctx, db, workspaceID)
	if err != nil {
		return nil, "workspace"
	}
	var model branchToolModel
	if text != "" {
		m, ok := s.resolveBranchModel(ctx, db)
		if !ok {
			return nil, "toolmodel"
		}
		model = m
	}
	log.Printf("[AutoWorktree] in Go for thread %s", threadID)
	// Node's workspace?.path || null.
	own := func() (any, string) {
		if parent == "" {
			return nil, ""
		}
		return parent, ""
	}
	aw, err := s.Worktrees.Create(ctx, db, workspaceID)
	if err != nil {
		log.Printf("[AutoWorktree] Failed to create worktree: %v", err)
		return own()
	}
	if aw == nil {
		return own()
	}
	upd := jsonx.NewObject()
	upd.Set("workspaceId", aw.ID)
	var thread *jsonx.Object
	if err := writeTx(ctx, db, func(tx *sql.Tx) (err error) {
		thread, err = updateRow(tx, threadID, upd, false)
		return err
	}); err != nil {
		log.Printf("[AutoWorktree] Failed to create worktree: %v", err)
		return own()
	}
	s.broadcast(ctx, "workspace_created", aw.Workspace)
	if thread != nil {
		s.broadcast(ctx, "thread_updated", thread)
	}
	log.Printf("[AutoWorktree] Created worktree for thread %s: %s (branch: %s)", threadID, aw.Path, aw.Branch)
	if text != "" {
		go s.renameAutoWorktree(db, model, aw, text, threadID)
	}
	return aw.Path, ""
}

// renameAutoWorktree is prepareTurn's background branch rename.
func (s *Service) renameAutoWorktree(db *sql.DB, m branchToolModel, aw *AutoWorktree, text, threadID string) {
	// The branch name's model call names the chat as x-session-id.
	ctx := toolgen.WithSession(context.Background(), threadID)
	branch := s.generateBranchName(ctx, m, text)
	if branch == "" || branch == aw.Branch {
		return
	}
	log.Printf("[AutoWorktree] Renaming branch: %s -> %s", aw.Branch, branch)
	row, err := s.Worktrees.Rename(ctx, db, aw.ID, aw.Path, aw.Branch, branch, aw.ParentName)
	if err != nil {
		log.Printf("[AutoWorktree] Failed to rename worktree branch: %v", err)
		return
	}
	if row != nil {
		s.broadcast(ctx, "workspace_updated", row)
	}
	log.Printf("[AutoWorktree] Worktree branch renamed successfully: %s", branch)
}

// workspacePath is the workspace's path (Node's workspace?.path || null:
// a row always has one).
func workspacePath(ctx context.Context, db *sql.DB, id string) (string, error) {
	var p string
	err := db.QueryRowContext(ctx, `SELECT "path" FROM workspaces WHERE "id" = ?`, id).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoWorkspace
	}
	return p, err
}
