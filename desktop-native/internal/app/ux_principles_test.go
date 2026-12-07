package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestCoyoteSubmenuSafeTriangleAndGrace(t *testing.T) {
	sub := ui.Rect{X: 200, Y: 100, W: 140, H: 120}
	// Moving diagonally down-right from trigger (180, 110) toward submenu bottom (200, 220).
	if !subMenuSafeTriangle(180, 110, 190, 150, sub) {
		t.Fatal("diagonal travel into right-side submenu should stay inside safe triangle")
	}
	// Moving straight down outside the triangle toward a far sibling item.
	if subMenuSafeTriangle(180, 110, 120, 210, sub) {
		t.Fatal("pointer moving away from submenu should not be inside safe triangle")
	}
	// Left-flipped submenu.
	leftSub := ui.Rect{X: 20, Y: 100, W: 140, H: 120}
	if !subMenuSafeTriangle(180, 110, 170, 150, leftSub) {
		t.Fatal("diagonal travel into left-flipped submenu should stay inside safe triangle")
	}

	var st subCoyoteState
	st.subRect = sub
	st.noteTrigger("move", 180, 110, true)
	now := time.Unix(1000, 0)
	// First hover on a sibling item gets coyote grace.
	if !st.shouldHold(now, 120, 210, true) {
		t.Fatal("expected initial coyote grace before closing submenu")
	}
	// Past subCoyoteGrace while still outside triangle -> closes cleanly.
	if st.shouldHold(now.Add(subCoyoteGrace+time.Millisecond), 120, 210, true) {
		t.Fatal("submenu should close after coyote grace expires outside safe triangle")
	}
	// Inside safe triangle keeps holding indefinitely as pointer glides across.
	if !st.shouldHold(now.Add(500*time.Millisecond), 192, 160, true) {
		t.Fatal("pointer inside safe triangle must hold submenu open")
	}
}

func TestCoyoteNaturalTurnEndPointerGuard(t *testing.T) {
	now := time.Unix(5000, 0)
	old := ux1Now
	ux1Now = func() time.Time { return now }
	defer func() { ux1Now = old }()

	a := &App{generating: map[string]bool{"T": true}, post: func(func()) {}}
	// Turn finishes naturally (without explicit Stop).
	delete(a.generating, "T")
	a.ux1TurnEnded("T")
	if !a.ux1PointerGuard("T") {
		t.Fatal("expected pointer coyote guard immediately after natural turn end")
	}
	now = now.Add(ux1NaturalGuard - 10*time.Millisecond)
	if !a.ux1PointerGuard("T") {
		t.Fatal("expected guard to remain active within ux1NaturalGuard")
	}
	now = now.Add(20 * time.Millisecond)
	if a.ux1PointerGuard("T") {
		t.Fatal("guard should expire cleanly past ux1NaturalGuard")
	}
}

func TestImpactFrameCurveMonochromeAndBounded(t *testing.T) {
	rim, fill, active := uxImpactCurve(0)
	if !active || rim <= 0 || fill <= 0 {
		t.Fatalf("expected active peak impact frame at t=0, got rim=%v fill=%v active=%v", rim, fill, active)
	}
	rimMid, fillMid, activeMid := uxImpactCurve(uxImpactPeakDur + 100*time.Millisecond)
	if !activeMid || rimMid >= rim || fillMid >= fill {
		t.Fatalf("expected decaying impact frame after peak, got rim=%v fill=%v", rimMid, fillMid)
	}
	rimEnd, fillEnd, activeEnd := uxImpactCurve(uxImpactTotalDur)
	if activeEnd || rimEnd != 0 || fillEnd != 0 {
		t.Fatalf("expected inactive impact frame at total duration, got rim=%v fill=%v active=%v", rimEnd, fillEnd, activeEnd)
	}
}

func TestProgressiveDisclosureErrorSplit(t *testing.T) {
	// Concise plain error: no redundant Details toggle.
	h, d := uxSplitError("Model not found")
	if h != "Model not found" || d != "" {
		t.Fatalf("concise error should not disclose details: h=%q d=%q", h, d)
	}

	// Raw Anthropic/OpenAI JSON error: calm headline + raw payload in details.
	raw := `HTTP 429: {"error":{"type":"rate_limit_error","message":"Number of request tokens has exceeded your per-minute rate limit"}}`
	h, d = uxSplitError(raw)
	if !strings.Contains(h, "Rate limit") || d != raw {
		t.Fatalf("expected calm rate limit headline + raw detail, got h=%q d=%q", h, d)
	}

	// Multi-line stack error: first line headline + full trace in details.
	multi := "Something failed\n  at handler (server.ts:42)\n  at processTicks"
	h, d = uxSplitError(multi)
	if h != "Something failed" || d != multi {
		t.Fatalf("multi-line error mismatch: h=%q d=%q", h, d)
	}

	// Very long single-line error: truncated headline + full text in details.
	long := strings.Repeat("x", 200)
	h, d = uxSplitError(long)
	if len([]rune(h)) > uxErrorHeadlineCap || !strings.HasSuffix(h, "…") || d != long {
		t.Fatalf("long error truncation mismatch: len=%d h=%q", len([]rune(h)), h)
	}
}

func TestOptimisticApprovalCommitAndRollback(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "upstream offline", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cl := api.NewClient(srv.URL)
	doneCh := make(chan struct{}, 4)
	a := &App{
		ctx:    ctx,
		client: cl,
		post: func(fn func()) {
			fn()
			select {
			case doneCh <- struct{}{}:
			default:
			}
		},
	}
	s := a.msgPending()
	s.client = cl
	req := api.ApprovalRequest{
		RequestID: "req-1",
		ThreadID:  "t-1",
		Metadata:  map[string]any{"toolCallId": "tc-1"},
	}
	s.approvals = []api.ApprovalRequest{req}

	// 1. Failing RPC commits optimistically immediately, then rolls back cleanly
	// so the agent is never deadlocked waiting on a vanished approval card.
	a.msgRespondApproval(&req, api.ApprovalResponse{Action: "allow_once"})
	if len(s.approvals) != 0 {
		t.Fatalf("expected optimistic removal before RPC settled, got %d approvals", len(s.approvals))
	}
	if _, ok := s.optimistic["tc-1"]; !ok {
		t.Fatal("expected optimistic decision recorded immediately")
	}
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for rollback")
	}
	if len(s.approvals) != 1 || s.approvals[0].RequestID != "req-1" {
		t.Fatalf("expected approval restored on failure, got %+v", s.approvals)
	}
	if _, ok := s.optimistic["tc-1"]; ok {
		t.Fatal("expected optimistic decision cleared on rollback")
	}

	// 2. Succeeding RPC keeps optimistic decision and drops card cleanly.
	fail.Store(false)
	a.msgRespondApproval(&req, api.ApprovalResponse{Action: "allow_once"})
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for success")
	}
	if len(s.approvals) != 0 {
		t.Fatalf("expected card removed on success, got %d", len(s.approvals))
	}
	if got := s.optimistic["tc-1"].Action; got != "allow_once" {
		t.Fatalf("expected allow_once decision retained, got %q", got)
	}
}

func TestLinearizabilityStaleThreadsFetchDropped(t *testing.T) {
	firstBlock := make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			<-firstBlock
			_ = json.NewEncoder(w).Encode([]api.Thread{{ID: "old", Title: "Stale"}})
			return
		}
		_ = json.NewEncoder(w).Encode([]api.Thread{{ID: "new", Title: "Fresh"}})
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cl := api.NewClient(srv.URL)
	updates := make(chan func(), 8)
	a := &App{
		ctx:         ctx,
		client:      cl,
		generating:  map[string]bool{},
		goneThreads: map[string]bool{},
		post:        func(fn func()) { updates <- fn },
	}

	// Start slow fetch #1, then fast fetch #2.
	a.fetchThreads()
	for hits.Load() < 1 {
		time.Sleep(5 * time.Millisecond)
	}
	a.fetchThreads()

	// Wait for fast fetch #2 to deliver its UI update.
	select {
	case fn := <-updates:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fresh fetch")
	}
	if len(a.threads) != 1 || a.threads[0].ID != "new" {
		t.Fatalf("expected fresh threads, got %+v", a.threads)
	}

	// Now unblock slow fetch #1 — it MUST NOT overwrite fresh state.
	close(firstBlock)
	select {
	case fn := <-updates:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stale fetch completion")
	}
	if len(a.threads) != 1 || a.threads[0].ID != "new" {
		t.Fatalf("stale fetch clobbered fresh threads: %+v", a.threads)
	}
}

func TestLivenessSilentStreamWatchdog(t *testing.T) {
	var fetched atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched.Add(1)
		_ = json.NewEncoder(w).Encode(api.ThreadWithMessages{Thread: api.Thread{ID: "t1"}})
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &App{
		ctx:        ctx,
		client:     api.NewClient(srv.URL),
		connected:  true,
		generating: map[string]bool{"t1": true},
		states:     map[string]*threadState{},
		post:       func(fn func()) { fn() },
	}
	ts := a.state("t1")
	now := time.Unix(10000, 0)
	ts.lastStreamAt = now.Add(-(uxStreamStallAfter + time.Second))

	a.uxCheckStreamLiveness(ts, now)
	deadline := time.Now().Add(2 * time.Second)
	for fetched.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if fetched.Load() != 1 {
		t.Fatalf("expected 1 liveness reconciliation fetch, got %d", fetched.Load())
	}
	// Second check immediately inside probe gap must not storm fetches.
	a.uxCheckStreamLiveness(ts, now.Add(time.Second))
	time.Sleep(30 * time.Millisecond)
	if fetched.Load() != 1 {
		t.Fatalf("probe gap violated: expected 1 fetch, got %d", fetched.Load())
	}
}

func TestVacuouslyTrueGuards(t *testing.T) {
	// Empty slice must NEVER be vacuously true.
	if uxNonEmptyAll([]int{}, func(int) bool { return true }) {
		t.Fatal("empty slice must return false")
	}
	if !uxNonEmptyAll([]int{2, 4}, func(x int) bool { return x%2 == 0 }) {
		t.Fatal("non-empty all-matching slice should return true")
	}
	if uxNonEmptyAll([]int{2, 3}, func(x int) bool { return x%2 == 0 }) {
		t.Fatal("slice with failing element should return false")
	}

	// Herdr content search: while in-flight (want == key && got != key),
	// hdsContentSearching must be true so the sidebar shows Searching… rather
	// than vacuously claiming "No matching chats".
	a := &App{}
	sel := hdsSel{
		Host:  &herdr.Host{ID: "mac1"},
		Store: &herdr.Store{},
	}
	a.hds.hits.want = "mac1\x00hello"
	a.hds.hits.got = ""
	if !a.hdsContentSearching(sel, "hello") {
		t.Fatal("expected hdsContentSearching=true while remote search is in flight")
	}
	a.hds.hits.got = "mac1\x00hello"
	if a.hdsContentSearching(sel, "hello") {
		t.Fatal("expected hdsContentSearching=false once computer answered")
	}
}

func TestWave2DesktopUXPrinciples(t *testing.T) {
	// 1. Impact frame target resolution for Herdr keyboard turn jump keeps index.
	ys := []float32{50, 110, 300}
	to, idx, end, ok := hdcTurnTargetIdx(ys, 100, 500, 10, -1)
	if !ok || end || to != 440 || idx != 0 {
		t.Fatalf("unexpected backward target: to=%v idx=%d end=%v ok=%v", to, idx, end, ok)
	}
	to, idx, end, ok = hdcTurnTargetIdx(ys, 100, 500, 10, 1)
	if !ok || end || to != 690 || idx != 2 {
		t.Fatalf("unexpected forward target: to=%v idx=%d end=%v ok=%v", to, idx, end, ok)
	}

	// 2. Optimistic checkbox override for Herdr prompt answers.
	unchecked := false
	opt := herdr.PromptOption{Number: "1", Checked: &unchecked}
	var pr hdcPromptSt
	if pr.effectiveChecked(opt) {
		t.Fatal("expected false before optimistic toggle")
	}
	pr.pendingChecks = map[string]bool{"1": true}
	if !pr.effectiveChecked(opt) {
		t.Fatal("expected true while optimistic toggle is in flight")
	}
	delete(pr.pendingChecks, "1")
	if pr.effectiveChecked(opt) {
		t.Fatal("expected rollback to server value once cleared")
	}

	// 3. Cached Herdr draft scent reflects in-memory drafts without disk spam.
	st := &hdcState{drafts: map[string]*hdcDraft{}}
	if st.hasDraft("mac1:p1") {
		t.Fatal("expected no draft initially")
	}
	st.drafts["mac1:p1"] = &hdcDraft{text: "  hello  "}
	if !st.hasDraft("mac1:p1") {
		t.Fatal("expected draft scent for non-blank draft")
	}
	st.drafts["mac1:p1"].text = "   "
	if st.hasDraft("mac1:p1") {
		t.Fatal("whitespace-only draft must not show draft scent")
	}

	// 4. Context image exclusion rollback on RPC failure + client identity fence.
	var putHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		putHits.Add(1)
		http.Error(w, `{"error":{"message":"upstream gateway timeout"}}`, http.StatusBadGateway)
	}))
	defer srv.Close()
	cl := api.NewClient(srv.URL)
	updates := make(chan func(), 4)
	a := &App{
		ctx:    context.Background(),
		client: cl,
		post:   func(fn func()) { updates <- fn },
	}
	a.cv.imgsThread = "t1"
	a.cv.imgs = &api.ContextImages{
		Images: []api.ContextImage{
			{Key: "img-a", Excluded: false},
			{Key: "img-b", Excluded: true},
		},
	}
	a.cvImgsToggle("img-a")
	if !a.cv.imgs.Images[0].Excluded {
		t.Fatal("expected img-a excluded optimistically before RPC returns")
	}
	select {
	case fn := <-updates:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for cvImgsToggle rollback")
	}
	if a.cv.imgs.Images[0].Excluded || !a.cv.imgs.Images[1].Excluded {
		t.Fatalf("expected exact rollback on failure, got %+v", a.cv.imgs.Images)
	}
	if a.cv.gaugeErr == "" || strings.Contains(a.cv.gaugeErr, "{") {
		t.Fatalf("expected calm split error headline, got %q", a.cv.gaugeErr)
	}
	if putHits.Load() != 1 {
		t.Fatalf("expected 1 PUT call, got %d", putHits.Load())
	}
}
