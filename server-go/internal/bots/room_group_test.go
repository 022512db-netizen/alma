package bots

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestGroupRoomTitle(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{"Iris"}, "Iris"},
		{[]string{"Iris", "Bram"}, "Iris & Bram"},
		{[]string{"Iris", "Bram", "Nova"}, "Iris, Bram & Nova"},
		{[]string{"Iris", "Bram", "Nova", "Kai"}, "Iris, Bram & 2 more"},
		{[]string{" ", "Iris", "Bram"}, "Iris & Bram"},
	}
	for _, c := range cases {
		if got := GroupRoomTitle(c.in); got != c.want {
			t.Errorf("GroupRoomTitle(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseRoomTriage(t *testing.T) {
	if tr := parseRoomTriage(`sure: {"actionable": true, "reason": "asked", "promptNote": "answer the API question"}`); tr == nil || !tr.Actionable || tr.PromptNote != "answer the API question" {
		t.Fatalf("parse actionable = %+v", tr)
	}
	if tr := parseRoomTriage(`{"actionable": false, "reason": "ack"}`); tr == nil || tr.Actionable {
		t.Fatalf("parse not actionable = %+v", tr)
	}
	for _, raw := range []string{"", "yes", `{"reason":"x"}`, `{"actionable":"yes"}`} {
		if tr := parseRoomTriage(raw); tr != nil {
			t.Fatalf("parseRoomTriage(%q) = %+v, want nil", raw, tr)
		}
	}
}

type groupFixture struct {
	ctx  context.Context
	orch *Orchestrator
	host *fakeHost
	room *BotRoomSummary
	des  *BotProfile
	dev  *BotProfile
}

func newGroupFixture(t *testing.T) *groupFixture {
	t.Helper()
	ctx := context.Background()
	db, dir := openTestDB(t)
	reg := NewRegistry(func() *sql.DB { return db }, dir)
	_, _ = reg.EnsureDefaultBot(ctx, "")
	des, err := reg.CreateBotFromTemplate(ctx, "designer", CreateBotInput{})
	if err != nil {
		t.Fatal(err)
	}
	dev, err := reg.CreateBotFromTemplate(ctx, "developer", CreateBotInput{})
	if err != nil {
		t.Fatal(err)
	}
	host := &fakeHost{db: db, msgTexts: map[string]string{}}
	orch := NewOrchestrator(reg)
	orch.Attach(host)
	room, err := orch.CreateRoom(ctx, CreateRoomInput{MemberBotIDs: []string{DefaultBotID, des.ID, dev.ID}})
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	return &groupFixture{ctx: ctx, orch: orch, host: host, room: room, des: des, dev: dev}
}

func (g *groupFixture) started() []string {
	g.host.mu.Lock()
	defer g.host.mu.Unlock()
	out := make([]string, len(g.host.startedTurns))
	for i, s := range g.host.startedTurns {
		out[i] = s.BotID
	}
	return out
}

func (g *groupFixture) waitTurns(t *testing.T, n int) []string {
	t.Helper()
	waitForCondition(t, time.Second, func() bool { return len(g.started()) >= n })
	return g.started()
}

func (g *groupFixture) complete(id string) {
	frame, _ := json.Marshal(map[string]any{
		"type": "generation_completed",
		"data": map[string]any{"threadId": g.room.ThreadID, "assistantMessageId": id},
	})
	g.orch.ObserveThreadEvent(frame)
}

func (g *groupFixture) queue() []string {
	g.orch.mu.Lock()
	defer g.orch.mu.Unlock()
	if fl := g.orch.floors[g.room.ThreadID]; fl != nil {
		return append([]string{}, fl.queue...)
	}
	return nil
}

func TestCreateRoomIsGroupWithAutoTitle(t *testing.T) {
	g := newGroupFixture(t)
	if g.room.Mode != "group" {
		t.Fatalf("mode = %q, want group", g.room.Mode)
	}
	alma, _ := g.orch.Registry.GetBot(g.ctx, DefaultBotID)
	// Named in the order the members were picked.
	names := []string{alma.Name, g.des.Name, g.dev.Name}
	if want := GroupRoomTitle(names); g.room.Title != want || !strings.Contains(g.room.Title, ", ") || !strings.Contains(g.room.Title, " & ") {
		t.Fatalf("title = %q, want %q", g.room.Title, want)
	}
}

func TestRoomBroadcastWakeMentionFirst(t *testing.T) {
	g := newGroupFixture(t)
	g.host.human("@" + g.dev.Slug + " what would you build first?")
	if err := g.orch.OnUserMessage(g.ctx, g.room.ThreadID, "@"+g.dev.Slug+" what would you build first?"); err != nil {
		t.Fatal(err)
	}
	turns := g.waitTurns(t, 1)
	if turns[0] != g.dev.ID {
		t.Fatalf("first turn = %v, want the mentioned developer", turns)
	}
	// Everyone else is woken too: @ is a hint, not an exclusive call.
	q := g.queue()
	if len(q) != 2 || !containsStr(q, DefaultBotID) || !containsStr(q, g.des.ID) {
		t.Fatalf("queue = %v, want the other two members", q)
	}

	// The developer answers; the rest glance at the room in turn. The human
	// message is unread for them, so they wake without a triage call.
	g.host.say("r1", g.dev.ID, g.dev.Slug, "The sync API, then the UI on top of it.")
	g.complete("r1")
	turns = g.waitTurns(t, 2)
	if turns[1] == g.dev.ID {
		t.Fatalf("developer spoke twice in a row: %v", turns)
	}
	g.host.mu.Lock()
	calls := g.host.smallCalls
	g.host.mu.Unlock()
	if calls != 0 {
		t.Fatalf("triage called %d times for a human-led wake", calls)
	}
}

func TestRoomPassWakesNobodyAndLapStops(t *testing.T) {
	g := newGroupFixture(t)
	g.host.human("Ideas for the launch?")
	_ = g.orch.OnUserMessage(g.ctx, g.room.ThreadID, "Ideas for the launch?")
	turns := g.waitTurns(t, 1) // Alma
	// Alma passes: hidden, and nobody new is woken; the queue moves on.
	g.host.say("p1", turns[0], "alma", "(no output)")
	g.complete("p1")
	turns = g.waitTurns(t, 2)
	g.host.mu.Lock()
	if g.host.hidden["p1"] != "pass" {
		t.Fatalf("pass not hidden: %v", g.host.hidden)
	}
	g.host.mu.Unlock()

	// Designer speaks, then developer, then the room is at one lap: Alma
	// (woken by both) may answer only if triage says so; a further bot
	// message would exceed the lap and nobody wakes.
	g.host.say("d1", turns[1], g.des.Slug, "A teaser video and a waitlist.")
	g.complete("d1")
	turns = g.waitTurns(t, 3)
	g.host.say("v1", turns[2], g.dev.Slug, "I can ship the waitlist page today.")
	g.host.mu.Lock()
	g.host.smallReply = `{"actionable": true, "reason": "open question", "promptNote": "say who owns the video"}`
	g.host.mu.Unlock()
	g.complete("v1")
	turns = g.waitTurns(t, 4)
	if turns[3] != DefaultBotID {
		t.Fatalf("turns = %v, want Alma woken by triage", turns)
	}
	g.host.mu.Lock()
	eph := g.host.startedTurns[3].EphemeralContext
	g.host.mu.Unlock()
	if !strings.Contains(eph, "say who owns the video") {
		t.Fatalf("triage note missing from prompt:\n%s", eph)
	}
	// Alma's message is the 3rd bot message since the human, with 3 bots
	// talking: one lap. Triage turns down the acknowledgements…
	g.host.mu.Lock()
	g.host.smallReply = `{"actionable": false, "reason": "nothing open"}`
	g.host.mu.Unlock()
	g.host.say("a2", DefaultBotID, "alma", "I'll take the video.")
	g.complete("a2")
	time.Sleep(80 * time.Millisecond)
	if n := len(g.started()); n != 4 {
		t.Fatalf("triage 'no' still woke a bot: %v", g.started())
	}
	// …and a 4th bot message is past the lap: the @alma in it no longer
	// wakes Alma by itself, and triage is told the room has gone round.
	_, _ = g.orch.OnBotPost(g.ctx, g.room.ThreadID, g.des.ID, "Great, thanks all! @alma", nil)
	time.Sleep(80 * time.Millisecond)
	if n := len(g.started()); n != 4 {
		t.Fatalf("started %d turns past the lap: %v", n, g.started())
	}
	g.host.mu.Lock()
	defer g.host.mu.Unlock()
	if !strings.Contains(g.host.smallPrompt, "gone round once") {
		t.Fatalf("triage past the lap was not told so:\n%s", g.host.smallPrompt)
	}
}

func TestRoomGateRules(t *testing.T) {
	g := newGroupFixture(t)
	alma, _ := g.orch.Registry.GetBot(g.ctx, DefaultBotID)
	gate := func(log []RoomLine) (bool, string) {
		return g.orch.roomGate(g.ctx, g.host, g.room, alma, log, "", "")
	}
	human := RoomLine{ID: "h", Kind: "human", Text: "hi team"}
	desLine := func(id, text string) RoomLine {
		return RoomLine{ID: id, Kind: "bot", BotID: g.des.ID, Slug: g.des.Slug, Name: g.des.Name, Text: text}
	}
	mine := RoomLine{ID: "a", Kind: "bot", BotID: DefaultBotID, Slug: "alma", Text: "hello"}

	if ok, _ := gate([]RoomLine{human, mine}); ok {
		t.Fatal("woke with nothing unread")
	}
	if ok, _ := gate([]RoomLine{mine, {ID: "s", Kind: "system", Text: "paused"}}); ok {
		t.Fatal("woke for a system notice")
	}
	if ok, _ := gate([]RoomLine{mine, human}); !ok {
		t.Fatal("did not wake for the human")
	}
	// Bot-only news with no triage verdict fails closed.
	if ok, _ := gate([]RoomLine{human, mine, desLine("d", "Looks good to me.")}); ok {
		t.Fatal("bot-only wake without a verdict should stay quiet")
	}
	// The triage call names the room's chat, so a gateway files it there
	// (Discord: xinmm: Magpie showed it as "未提供会话标识").
	g.host.mu.Lock()
	if g.host.smallSession != g.room.ThreadID || g.room.ThreadID == "" {
		t.Fatalf("triage session = %q, want the room %q", g.host.smallSession, g.room.ThreadID)
	}
	g.host.mu.Unlock()
	// Named by a peer: wakes without asking the model.
	g.host.mu.Lock()
	before := g.host.smallCalls
	g.host.mu.Unlock()
	if ok, note := gate([]RoomLine{human, mine, desLine("d", "@alma can you check the copy?")}); !ok || note == "" {
		t.Fatalf("mention did not wake (note %q)", note)
	}
	g.host.mu.Lock()
	if g.host.smallCalls != before {
		t.Fatal("mention should not need triage")
	}
	g.host.smallReply = `{"actionable": false}`
	g.host.mu.Unlock()
	// Past a lap (more bot messages than bots since the human) a mention no
	// longer wakes by itself: only triage can, for a task in turns.
	lap := []RoomLine{human, mine, desLine("d1", "one"), desLine("d2", "two"), desLine("d3", "@alma three")}
	if ok, _ := gate(lap); ok {
		t.Fatal("woke past a lap")
	}
	g.host.mu.Lock()
	g.host.smallReply = `{"actionable": true}`
	g.host.mu.Unlock()
	// Hard cap holds even with goal work in flight.
	var long []RoomLine
	long = append(long, human, mine)
	for i := 0; i < roomHardLoopCap; i++ {
		long = append(long, desLine("l"+string(rune('a'+i)), "step"))
	}
	if ok, _ := gate(long); ok {
		t.Fatal("woke past the hard cap")
	}
}

func TestRoomHoldsOvertakenReplyAndDropsRepeats(t *testing.T) {
	g := newGroupFixture(t)
	g.host.human("Draft a tagline.")
	_ = g.orch.OnUserMessage(g.ctx, g.room.ThreadID, "Draft a tagline.")
	g.waitTurns(t, 1) // Alma writing

	// While Alma writes, the designer posts. Alma's reply is held and Alma
	// reads the room again before speaking.
	_, _ = g.orch.OnBotPost(g.ctx, g.room.ThreadID, g.des.ID, "Tagline: Ship calm software.", nil)
	g.host.say("r1", DefaultBotID, "alma", "Tagline: Ship calm software!")
	g.complete("r1")
	turns := g.waitTurns(t, 2)
	if turns[1] != DefaultBotID {
		t.Fatalf("turns = %v, want Alma again after the hold", turns)
	}
	g.host.mu.Lock()
	if g.host.hidden["r1"] != "held" {
		t.Fatalf("overtaken reply not held: %v", g.host.hidden)
	}
	g.host.mu.Unlock()

	// Second draft only restates the designer: dropped as a repeat.
	g.host.say("r2", DefaultBotID, "alma", "Tagline: ship calm software")
	g.complete("r2")
	waitForCondition(t, time.Second, func() bool {
		g.host.mu.Lock()
		defer g.host.mu.Unlock()
		return g.host.hidden["r2"] != ""
	})
	g.host.mu.Lock()
	if r := g.host.hidden["r2"]; r == "held" || r == "pass" {
		t.Fatalf("repeat hidden as %q, want the id it repeats", r)
	}
	g.host.mu.Unlock()
}

func TestRoomHumanPreemptsSpeakingBot(t *testing.T) {
	g := newGroupFixture(t)
	g.host.human("Plan the launch.")
	_ = g.orch.OnUserMessage(g.ctx, g.room.ThreadID, "Plan the launch.")
	g.waitTurns(t, 1)
	g.host.mu.Lock()
	g.host.generating = true
	g.host.mu.Unlock()

	g.host.human("Wait — @" + g.des.Slug + " first.")
	if err := g.orch.OnUserMessage(g.ctx, g.room.ThreadID, "Wait — @"+g.des.Slug+" first."); err != nil {
		t.Fatal(err)
	}
	g.host.mu.Lock()
	stops := g.host.stops
	g.host.mu.Unlock()
	if stops != 1 {
		t.Fatalf("stops = %d, want the speaking bot stopped", stops)
	}
	if n := len(g.started()); n != 1 {
		t.Fatalf("a turn started before the stop landed: %v", g.started())
	}
	frame, _ := json.Marshal(map[string]any{"type": "generation_stopped", "data": map[string]any{"threadId": g.room.ThreadID}})
	g.orch.ObserveThreadEvent(frame)
	turns := g.waitTurns(t, 2)
	if turns[1] != g.des.ID {
		t.Fatalf("turns = %v, want the named designer after the preempt", turns)
	}
	if q := g.queue(); len(q) != 2 {
		t.Fatalf("queue = %v, the stop must not drop the room's wake", q)
	}
}

type noModelHost struct {
	*fakeHost
	broadcasts []string
}

func (h *noModelHost) ThreadModel(context.Context, string) string { return "" }
func (h *noModelHost) DefaultModel(context.Context) string        { return "" }
func (h *noModelHost) Broadcast(_ context.Context, typ string, _ any) {
	h.mu.Lock()
	h.broadcasts = append(h.broadcasts, typ)
	h.mu.Unlock()
}

func TestRoomWithoutModelReportsError(t *testing.T) {
	g := newGroupFixture(t)
	h := &noModelHost{fakeHost: g.host}
	g.orch.Attach(h)
	g.host.human("Hello")
	if err := g.orch.OnUserMessage(g.ctx, g.room.ThreadID, "Hello"); err != nil {
		t.Fatal(err)
	}
	if n := len(g.started()); n != 0 {
		t.Fatalf("started %d turns without a model", n)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !containsStr(h.broadcasts, "thread_generating") || !containsStr(h.broadcasts, "generation_error") {
		t.Fatalf("broadcasts = %v, want thread_generating and generation_error", h.broadcasts)
	}
}

// yetone's relay (room "all", 2026-12-20): "挨个说出：别逗你爻光姐笑了 这句话的每
// 一个字，要求必须按照顺序一个个说出来". Each bot posts the next character
// and the turns go round the room past the first lap until it is done.
func TestRoomRelayGoesRoundPastTheLap(t *testing.T) {
	g := newGroupFixture(t)
	task := "大家好啊，给你们一个任务，挨个说出：别逗你爻光姐笑了 这句话的每一个字，要求必须按照顺序一个个说出来。"
	g.host.human(task)
	_ = g.orch.OnUserMessage(g.ctx, g.room.ThreadID, task)
	g.host.mu.Lock()
	g.host.smallReply = `{"actionable": true, "reason": "relay", "promptNote": "next character"}`
	g.host.mu.Unlock()

	chars := []string{"别", "逗", "你", "爻", "光"}
	var order []string
	for i, ch := range chars {
		turns := g.waitTurns(t, i+1)
		bot := turns[i]
		order = append(order, bot)
		g.host.mu.Lock()
		eph := g.host.startedTurns[i].EphemeralContext
		g.host.mu.Unlock()
		if !strings.Contains(eph, "you are one player") {
			t.Fatalf("turn %d prompt has no relay rule:\n%s", i, eph)
		}
		id := fmt.Sprintf("c%d", i)
		g.host.say(id, bot, "x", ch)
		g.complete(id)
	}
	g.waitTurns(t, len(chars)+1)
	// Round robin: nobody twice in a row, every member takes part, and the
	// 4th and 5th steps (past one lap of three bots) still happen.
	for i := 1; i < len(order); i++ {
		if order[i] == order[i-1] {
			t.Fatalf("same bot twice in a row: %v", order)
		}
	}
	if order[3] != order[0] || order[4] != order[1] {
		t.Fatalf("relay order = %v, want it to go round", order)
	}
	g.host.mu.Lock()
	defer g.host.mu.Unlock()
	if !strings.Contains(g.host.smallPrompt, task) {
		t.Fatalf("triage lost the owner's task:\n%s", g.host.smallPrompt)
	}
	for _, id := range []string{"c0", "c1", "c2", "c3", "c4"} {
		if r := g.host.hidden[id]; r != "" {
			t.Fatalf("relay step %s hidden as %q", id, r)
		}
	}
}

func TestRoomRestates(t *testing.T) {
	alma := "别 逗 你 爻 光 姐 笑 了\n\n还真按顺序来了 😄"
	for _, c := range []struct {
		peer, reply string
		want        bool
	}{
		{alma, "别、逗、你、爻、光、姐、笑、了——这样对吗？😄", true},
		{alma, "逗", false},
		{"别", "逗", false},
		{"We should ship the waitlist page first, then the teaser.", "Agreed on the waitlist. I'd add a referral bonus so people share it.", false},
		{"Tagline: Ship calm software.", "How about: Ship calm software, sleep well.", true},
	} {
		if got := roomRestates(c.peer, c.reply); got != c.want {
			t.Errorf("roomRestates(%q, %q) = %v, want %v", c.peer, c.reply, got, c.want)
		}
	}
}

// The live case: Designer's whole-sentence reply after Alma's is dropped.
func TestRoomRepeatsDropsRestatedRelay(t *testing.T) {
	log := []RoomLine{
		{ID: "h", Kind: "human", Text: "挨个说出：别逗你爻光姐笑了"},
		{ID: "a", Kind: "bot", BotID: "alma", Text: "别 逗 你 爻 光 姐 笑 了\n\n还真按顺序来了 😄"},
		{ID: "d", Kind: "bot", BotID: "designer", Text: "别、逗、你、爻、光、姐、笑、了——这样对吗？😄"},
	}
	if got := roomRepeats(log, "designer", "d", log[2].Text); got != "a" {
		t.Fatalf("roomRepeats = %q, want a", got)
	}
}

// A group chat has no lead, in new rooms and in ones 0.4.2855 made.
func TestGroupRoomHasNoLead(t *testing.T) {
	g := newGroupFixture(t)
	if g.room.LeadBotID != nil {
		t.Fatalf("lead = %v, want none", *g.room.LeadBotID)
	}
	for _, m := range g.room.Members {
		if m.Role != "member" {
			t.Fatalf("%s role = %q, want member", m.Slug, m.Role)
		}
	}
	// Asking for a lead in a group room still makes a member.
	room, err := g.orch.AddMember(g.ctx, g.room.ThreadID, g.des.ID, "lead")
	if err != nil {
		t.Fatal(err)
	}
	if room.LeadBotID != nil {
		t.Fatalf("AddMember lead set lead_bot_id %v", *room.LeadBotID)
	}
	// A room saved with a lead by 0.4.2855 loses it on the next start.
	db, _ := g.orch.Registry.db(g.ctx)
	_, _ = db.Exec(`UPDATE bot_rooms SET lead_bot_id = ? WHERE thread_id = ?`, DefaultBotID, g.room.ThreadID)
	_, _ = db.Exec(`UPDATE bot_room_members SET role = 'lead' WHERE room_thread_id = ? AND bot_id = ?`, g.room.ThreadID, DefaultBotID)
	if err := EnsureTables(g.ctx, db); err != nil {
		t.Fatal(err)
	}
	room, _ = g.orch.GetRoom(g.ctx, g.room.ThreadID)
	if room.LeadBotID != nil {
		t.Fatal("migration kept the lead")
	}
	for _, m := range room.Members {
		if m.Role == "lead" {
			t.Fatalf("migration kept %s as lead", m.Slug)
		}
	}
}

// With no tool model the triage asked the small model, got nothing, and failed
// closed, so a task in turns stopped after the first lap (yetone, room "all":
// 别, 逗, then silence). The bot's own turn model judges instead.
func TestRoomGateTriageFallsBackToTurnModel(t *testing.T) {
	g := newGroupFixture(t)
	alma, _ := g.orch.Registry.GetBot(g.ctx, DefaultBotID)
	task := RoomLine{ID: "h", Kind: "human", Text: "挨个说出：别逗你爻光姐笑了 这句话的每一个字，按顺序一个个说"}
	mine := RoomLine{ID: "a", Kind: "bot", BotID: DefaultBotID, Slug: "alma", Name: "Alma", Text: "别"}
	pm := RoomLine{ID: "p", Kind: "bot", BotID: g.des.ID, Slug: g.des.Slug, Name: g.des.Name, Text: "逗"}
	log := []RoomLine{task, mine, pm}

	g.host.mu.Lock()
	g.host.smallReply = "" // no tool model
	g.host.smallByModel = map[string]string{"p:turn": `{"actionable": true, "reason": "relay", "promptNote": "next step: 你"}`}
	g.host.smallModels = nil
	g.host.mu.Unlock()

	ok, note := g.orch.roomGate(g.ctx, g.host, g.room, alma, log, "", "p:turn")
	if !ok || note != "next step: 你" {
		t.Fatalf("fallback triage did not wake: ok=%v note=%q", ok, note)
	}
	g.host.mu.Lock()
	models := append([]string(nil), g.host.smallModels...)
	g.host.mu.Unlock()
	if len(models) != 2 || models[0] != "" || models[1] != "p:turn" {
		t.Fatalf("triage should try the tool model, then the turn model: %q", models)
	}

	// A verdict from the tool model is final: no second call.
	g.host.mu.Lock()
	g.host.smallReply = `{"actionable": false, "reason": "all steps posted"}`
	g.host.smallModels = nil
	g.host.mu.Unlock()
	if ok, _ := g.orch.roomGate(g.ctx, g.host, g.room, alma, log, "", "p:turn"); ok {
		t.Fatal("tool model's 'no' was overridden")
	}
	g.host.mu.Lock()
	defer g.host.mu.Unlock()
	if len(g.host.smallModels) != 1 {
		t.Fatalf("asked the turn model despite a verdict: %q", g.host.smallModels)
	}
}

// The whole relay runs to the end with no tool model set up: every bot-only
// wake is judged by the turn model, each bot posts the next character, and the
// room goes quiet once all eight are posted.
func TestRoomRelayCompletesWithoutToolModel(t *testing.T) {
	g := newGroupFixture(t)
	steps := []rune("别逗你爻光姐笑了")
	posted := 0
	g.host.mu.Lock()
	g.host.smallFn = func(_, model string) string {
		if model == "" {
			return "" // no tool model
		}
		if posted < len(steps) {
			return fmt.Sprintf(`{"actionable": true, "reason": "relay", "promptNote": "next step: %c"}`, steps[posted])
		}
		return `{"actionable": false, "reason": "all steps posted"}`
	}
	g.host.mu.Unlock()

	task := "挨个说出：别逗你爻光姐笑了 这句话的每一个字，要求必须按照顺序一个个说出来"
	g.host.human(task)
	if err := g.orch.OnUserMessage(g.ctx, g.room.ThreadID, task); err != nil {
		t.Fatal(err)
	}
	bySlug := map[string]string{DefaultBotID: "alma", g.des.ID: g.des.Slug, g.dev.ID: g.dev.Slug}
	var speakers []string
	for posted < len(steps) {
		turns := g.waitTurns(t, posted+1)
		bot := turns[posted]
		speakers = append(speakers, bot)
		id := fmt.Sprintf("m%d", posted)
		g.host.say(id, bot, bySlug[bot], string(steps[posted]))
		g.host.mu.Lock()
		posted++
		g.host.mu.Unlock()
		g.complete(id)
	}
	time.Sleep(80 * time.Millisecond)
	if n := len(g.started()); n != len(steps) {
		t.Fatalf("started %d turns for %d steps: %v", n, len(steps), g.started())
	}
	for i := 1; i < len(speakers); i++ {
		if speakers[i] == speakers[i-1] {
			t.Fatalf("one bot took two steps in a row: %v", speakers)
		}
	}
}

// yetone, room "all" on 0.4.2872: Alma said 别, then the designer and the
// developer each said 别 again. Both were hidden as repeats, nobody was
// woken, and the relay stopped. A bot whose reply is hidden as a repeat
// reads the room once more, told why, after the teammates already queued.
func TestRoomRepeaterReadsAgainSoTheRelayGoesOn(t *testing.T) {
	g := newGroupFixture(t)
	g.host.mu.Lock()
	g.host.smallFn = func(_, _ string) string { return `{"actionable": true, "reason": "relay"}` }
	g.host.mu.Unlock()
	task := "挨个说出「别逗你爻光姐笑了」每一个字，一人一个字"
	g.host.human(task)
	if err := g.orch.OnUserMessage(g.ctx, g.room.ThreadID, task); err != nil {
		t.Fatal(err)
	}
	turns := g.waitTurns(t, 1)
	if turns[0] != DefaultBotID {
		t.Fatalf("turns = %v, want Alma first", turns)
	}
	g.host.say("a1", DefaultBotID, "alma", "别")
	g.complete("a1")

	turns = g.waitTurns(t, 2)
	if turns[1] != g.des.ID {
		t.Fatalf("turns = %v, want the designer second", turns)
	}
	g.host.say("d1", g.des.ID, g.des.Slug, "别")
	g.complete("d1")
	waitForCondition(t, time.Second, func() bool {
		g.host.mu.Lock()
		defer g.host.mu.Unlock()
		return g.host.hidden["d1"] != ""
	})

	// The developer, already woken, goes next; the designer waits behind it.
	turns = g.waitTurns(t, 3)
	if turns[2] != g.dev.ID {
		t.Fatalf("turns = %v, want the developer after the hidden repeat", turns)
	}
	g.host.say("v1", g.dev.ID, g.dev.Slug, "逗")
	g.complete("v1")

	turns = g.waitTurns(t, 4)
	if turns[3] != g.des.ID {
		t.Fatalf("turns = %v, want the designer to read the room again", turns)
	}
	g.host.mu.Lock()
	eph := g.host.startedTurns[3].EphemeralContext
	g.host.mu.Unlock()
	if !strings.Contains(eph, "repeated what was already posted") {
		t.Fatalf("designer's second wake does not say why:\n%s", eph)
	}
}

// yetone, room "all" on 0.4.2887: the room had run the relay before (别,
// then PM's 逗), and when the owner gave it again Designer counted that
// old 逗 as posted and said 你. Every bot's room context lists what was
// posted since the owner's newest message, so an earlier round never counts.
func TestRoomContextCountsOnlyPostsSinceTheOwnersNewestMessage(t *testing.T) {
	g := newGroupFixture(t)
	g.host.mu.Lock()
	g.host.smallFn = func(_, _ string) string { return `{"actionable": true, "reason": "relay"}` }
	g.host.mu.Unlock()
	task := "挨个说出：别逗你爻光姐笑了 这句话的每一个字，要求必须按照顺序一个个说出来。"
	// An earlier round, left in the room.
	g.host.human(task)
	g.host.say("old1", DefaultBotID, "alma", "别")
	g.host.say("old2", g.dev.ID, g.dev.Slug, "逗")

	g.host.human(task)
	if err := g.orch.OnUserMessage(g.ctx, g.room.ThreadID, task); err != nil {
		t.Fatal(err)
	}
	g.waitTurns(t, 1)
	g.host.mu.Lock()
	first := g.host.startedTurns[0].EphemeralContext
	g.host.mu.Unlock()
	if !strings.Contains(first, "Posted since the owner's newest message") || !strings.Contains(first, "- nothing yet") || strings.Contains(first, "逗") {
		t.Fatalf("Alma's first turn context:\n%s", first)
	}
	g.host.say("a1", DefaultBotID, "alma", "别")
	g.complete("a1")

	turns := g.waitTurns(t, 2)
	g.host.mu.Lock()
	second := g.host.startedTurns[1].EphemeralContext
	g.host.mu.Unlock()
	if !strings.Contains(second, "1. alma (@alma): 别") || strings.Contains(second, "2. ") || strings.Contains(second, "逗") {
		t.Fatalf("%s's turn context counts an earlier round:\n%s", turns[1], second)
	}
	if !strings.Contains(second, "belong to an earlier round") {
		t.Fatalf("no earlier-round rule:\n%s", second)
	}
}

func TestRoomSinceOwnerMarksOwnPostsAndSkipsSystem(t *testing.T) {
	log := []RoomLine{
		{ID: "h0", Kind: "human", Text: "old"},
		{ID: "b0", Kind: "bot", BotID: "x", Name: "X", Slug: "x", Text: "old step"},
		{ID: "h1", Kind: "human", Text: "go"},
		{ID: "b1", Kind: "bot", BotID: "me", Name: "Me", Slug: "me", Text: "a\n b"},
		{ID: "s1", Kind: "system", Text: "Me skipped"},
		{ID: "b2", Kind: "bot", BotID: "x", Name: "X", Slug: "x", Text: "c"},
	}
	got := roomSinceOwner(log, "me")
	for _, want := range []string{"1. Me (@me) — you: a b", "2. X (@x): c"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "old step") || strings.Contains(got, "skipped") {
		t.Fatalf("lists an earlier round or a system line:\n%s", got)
	}
	if roomSinceOwner(log[1:2], "me") != "" {
		t.Fatal("a window without the owner got a block")
	}
}

// yetone: a bot could not tell it can read further back than the part of the
// room it is given. The room context names the command and the room's id,
// and keeps it for when a reply needs it, so it is not read every turn.
func TestRoomContextPointsToTheWholeHistoryForWhenItIsNeeded(t *testing.T) {
	g := newGroupFixture(t)
	g.host.mu.Lock()
	g.host.smallFn = func(_, _ string) string { return `{"actionable": true, "reason": "question"}` }
	g.host.mu.Unlock()
	g.host.human("之前谁说过预算是多少？")
	if err := g.orch.OnUserMessage(g.ctx, g.room.ThreadID, "之前谁说过预算是多少？"); err != nil {
		t.Fatal(err)
	}
	g.waitTurns(t, 1)
	g.host.mu.Lock()
	eph := g.host.startedTurns[0].EphemeralContext
	g.host.mu.Unlock()
	for _, want := range []string{
		"alma room history " + g.room.ThreadID + ` --grep "<words>"`,
		"alma room history " + g.room.ThreadID + " --limit 30 --before <messageId>",
		"Do not read the history otherwise.",
	} {
		if !strings.Contains(eph, want) {
			t.Fatalf("room context lacks %q:\n%s", want, eph)
		}
	}
}

// yetone, room "All" on 0.4.2893: after 笑 the check for Designer, whose
// step 了 was, judged the relay done, while Product Manager's check said the
// next step was Designer's; nobody spoke again. A bot a teammate's check
// names as next is woken even when its own check let it sleep.
func TestRoomWakesTheBotATeammatesCheckNamesNext(t *testing.T) {
	g := newGroupFixture(t)
	var triaged []string
	g.host.mu.Lock()
	g.host.smallFn = func(prompt, _ string) string {
		switch {
		case strings.Contains(prompt, "Teammate to triage: "+g.des.Name):
			triaged = append(triaged, "des")
			return `{"remaining": "", "next": "", "actionable": false, "reason": "all posted"}`
		case strings.Contains(prompt, "Teammate to triage: Alma"):
			triaged = append(triaged, "alma")
			if !strings.Contains(prompt, "3. "+g.dev.Slug+" (@"+g.dev.Slug+"): 你") {
				t.Errorf("triage does not count the posts since the owner's message:\n%s", prompt)
			}
			return `{"remaining": "爻", "next": "@` + g.des.Slug + `", "actionable": false, "reason": "爻 is the designer's"}`
		}
		return `{"actionable": false, "reason": "?"}`
	}
	g.host.mu.Unlock()
	task := "挨个说出「别逗你爻」每一个字，一人一个字"
	g.host.human(task)
	if err := g.orch.OnUserMessage(g.ctx, g.room.ThreadID, task); err != nil {
		t.Fatal(err)
	}
	g.waitTurns(t, 1)
	g.host.say("a1", DefaultBotID, "alma", "别")
	g.complete("a1")
	turns := g.waitTurns(t, 2)
	g.host.say("s2", turns[1], map[string]string{g.des.ID: g.des.Slug, g.dev.ID: g.dev.Slug}[turns[1]], "逗")
	g.complete("s2")
	turns = g.waitTurns(t, 3)
	g.host.say("s3", turns[2], map[string]string{g.des.ID: g.des.Slug, g.dev.ID: g.dev.Slug}[turns[2]], "你")
	g.complete("s3")
	if turns[1] != g.des.ID || turns[2] != g.dev.ID {
		t.Fatalf("turns = %v, want alma, designer, developer", turns)
	}

	turns = g.waitTurns(t, 4)
	if turns[3] != g.des.ID {
		t.Fatalf("turns = %v, want the designer woken for 爻", turns)
	}
	g.host.mu.Lock()
	eph := g.host.startedTurns[3].EphemeralContext
	got := strings.Join(triaged, ",")
	g.host.mu.Unlock()
	if !strings.Contains(eph, "Alma's check of the room says the next step of the owner's task is yours") {
		t.Fatalf("designer's wake does not say why:\n%s", eph)
	}
	if !strings.Contains(got, "des") || !strings.Contains(got, "alma") {
		t.Fatalf("triaged %s, want both checks", got)
	}
}

func TestRoomNominationIsCappedAndNeedsTheSameRoomState(t *testing.T) {
	g := newGroupFixture(t)
	fl := &floorState{}
	des := &BotProfile{ID: g.des.ID, Name: g.des.Name, Slug: g.des.Slug}
	alma := &BotProfile{ID: DefaultBotID, Name: "Alma", Slug: "alma"}
	// Named at an older state: its sleep now stands.
	g.orch.roomNominate(fl, g.room, alma, "m1", "@"+g.des.Slug, "")
	if wake, _ := g.orch.roomNominate(fl, g.room, des, "m2", "", ""); wake {
		t.Fatal("a nomination from an older room state woke the bot")
	}
	// Its own check naming itself is work.
	if wake, _ := g.orch.roomNominate(fl, g.room, des, "m2", g.des.Slug, "do 爻"); !wake {
		t.Fatal("a check that names its own bot next let it sleep")
	}
	// Woken at most roomMaxHolds times by nominations.
	woke := 0
	for i := 0; i < roomMaxHolds+2; i++ {
		mark := "n" + strconv.Itoa(i)
		g.orch.roomNominate(fl, g.room, alma, mark, "@"+g.des.Slug, "")
		if wake, _ := g.orch.roomNominate(fl, g.room, des, mark, "", ""); wake {
			woke++
		}
	}
	if woke != roomMaxHolds {
		t.Fatalf("woke %d times, want %d", woke, roomMaxHolds)
	}
}
