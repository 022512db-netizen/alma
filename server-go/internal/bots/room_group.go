package bots

// Group-chat floor rules for Bot Rooms, after Cumora's multi-agent rooms
// (server/src/agents/glance-protocol.ts, triage-core.ts, docs/COORDINATION.md):
//
//   - Broadcast wake: every room message reaches every enabled member, like a
//     Slack channel. An @mention only puts that bot at the front of the line.
//   - Silence is the norm: each woken bot passes a cheap gate first, and the
//     full model is told to reply "(no output)" unless it adds something.
//   - Glance before speaking: a reply overtaken by a newer peer message is
//     HELD (hidden) and the bot re-reads and tries again; a reply that repeats
//     a peer is dropped.
//   - Anti-loop: more bot messages since the human's last word than bots
//     taking part is a lap, and the room goes quiet until the human speaks.
//   - Human priority: a human message stops the speaking bot and resets it all.

import (
	"context"
	"encoding/json"
	"fmt"
	stdlog "log"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/alma/server-go/internal/cronops"
	"github.com/yetone/alma/server-go/internal/llmsession"
)

// RoomLine is one visible message in a room, oldest first in RoomLog.
type RoomLine struct {
	ID    string
	Kind  string // human | bot | system
	BotID string
	Name  string
	Slug  string
	Text  string
}

const (
	// roomLogWindow is how far back the gate and the HOLD check read.
	roomLogWindow = 60
	// roomHardLoopCap bounds bot messages since the human's last word even
	// while a goal is in flight (Cumora HARD_LOOP_CAP).
	roomHardLoopCap = 20
	// roomMaxHolds is how many times one bot's reply may be held for newer
	// messages before it goes through anyway.
	roomMaxHolds = 2

	// Why a bot is woken again without triage.
	rewakeOvertaken = `Newer messages arrived while you were writing, so your draft was not posted. Read them, then say only what is still missing, or "(no output)".`
	rewakeRepeated  = `Your last reply repeated what was already posted, so it was hidden. Read the newest messages again: in a task done in turns, post only the next step nobody has posted yet; otherwise reply "(no output)".`
	// rewakeNominated wakes a bot that a teammate's check named as the one
	// whose step is next, after its own check let it sleep (%s: who named it).
	rewakeNominated = `%s's check of the room says the next step of the owner's task is yours. Read the posts since the owner's newest message and post that step if it is still missing; otherwise reply "(no output)".`
)

var (
	roomTriageTimeout = 8 * time.Second
	// roomPreemptWait bounds how long a human message waits for the stopped
	// bot's generation_stopped frame before waking the room itself.
	roomPreemptWait = 5 * time.Second
)

// GroupRoomTitle names a room from its members when the title is left
// blank: "A & B", "A, B & C", then "A, B & 2 more".
func GroupRoomTitle(names []string) string {
	var xs []string
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			xs = append(xs, n)
		}
	}
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	case 2:
		return xs[0] + " & " + xs[1]
	case 3:
		return xs[0] + ", " + xs[1] + " & " + xs[2]
	}
	return fmt.Sprintf("%s, %s & %d more", xs[0], xs[1], len(xs)-2)
}

// roomTriage is the small model's verdict on one woken bot.
type roomTriage struct {
	Remaining  string `json:"remaining"`
	Next       string `json:"next"`
	Actionable bool   `json:"actionable"`
	Reason     string `json:"reason"`
	PromptNote string `json:"promptNote"`
}

func parseRoomTriage(raw string) *roomTriage {
	m := jsonObjRE.FindString(strings.TrimSpace(raw))
	if m == "" {
		return nil
	}
	var t roomTriage
	var probe map[string]any
	if json.Unmarshal([]byte(m), &probe) != nil {
		return nil
	}
	if _, ok := probe["actionable"].(bool); !ok {
		return nil
	}
	if json.Unmarshal([]byte(m), &t) != nil {
		return nil
	}
	t.PromptNote = strings.TrimSpace(t.PromptNote)
	if r := []rune(t.PromptNote); len(r) > 240 {
		t.PromptNote = string(r[:240])
	}
	return &t
}

// lastHumanIndex is the index of the newest human line, or -1.
func lastHumanIndex(log []RoomLine) int {
	for i := len(log) - 1; i >= 0; i-- {
		if log[i].Kind == "human" {
			return i
		}
	}
	return -1
}

// roomLoopState counts bot messages since the human's last word and the
// distinct bots that sent them.
func roomLoopState(log []RoomLine) (sinceHuman, distinct int) {
	seen := map[string]bool{}
	for _, l := range log[lastHumanIndex(log)+1:] {
		if l.Kind != "bot" {
			continue
		}
		sinceHuman++
		if !seen[l.BotID] {
			seen[l.BotID] = true
			distinct++
		}
	}
	return sinceHuman, distinct
}

// roomUnread is what bot has not seen yet: visible lines from others after
// both its own last message and the last line it looked at (seenMark).
func roomUnread(log []RoomLine, botID, seenMark string) []RoomLine {
	start := 0
	for i := len(log) - 1; i >= 0; i-- {
		if (log[i].Kind == "bot" && log[i].BotID == botID) || (seenMark != "" && log[i].ID == seenMark) {
			start = i + 1
			break
		}
	}
	var out []RoomLine
	for _, l := range log[start:] {
		if l.Kind == "bot" && l.BotID == botID {
			continue
		}
		out = append(out, l)
	}
	return out
}

func roomLineLabel(l RoomLine) string {
	switch l.Kind {
	case "human":
		return "Owner (User)"
	case "system":
		return "Room"
	}
	if l.Slug != "" {
		return fmt.Sprintf("%s (@%s)", l.Name, l.Slug)
	}
	if l.Name != "" {
		return l.Name
	}
	return "Bot"
}

func roomLinesText(lines []RoomLine, maxLen int) string {
	var b strings.Builder
	for _, l := range lines {
		t := l.Text
		if r := []rune(t); len(r) > maxLen {
			t = string(r[:maxLen]) + "…"
		}
		fmt.Fprintf(&b, "[%s]: %s\n", roomLineLabel(l), t)
	}
	return strings.TrimSpace(b.String())
}

const roomTriageSystem = `You triage a group chat for ONE AI teammate. Decide whether the new messages are worth waking that teammate's full model to consider replying.

One principle: wake only when this teammate has something real to do now — it was named or asked something, a question or task in its specialty is still unanswered, work it owns or can unblock is pending, or a teammate who should act is absent and it can cover.

Do not wake for acknowledgements, thanks, agreement, sign-offs, status chatter, teammates talking to each other with no open work left, or anything another teammate is already doing or has already answered. When the owner (the human) addressed a different teammate by name, do not wake. When unsure and there is open work, wake.

When the owner gave the group a task to do in turns (one by one, in order, each takes a step, a relay, a count), the next step that nobody has posted yet is open work: wake, and say in promptNote which step is next. When every step is posted, do not wake. Decide that from the numbered posts since the owner's newest message: go through the owner's task item by item, and write in "remaining" every item not posted yet, before you decide. The task is done only when nothing remains. Steps posted before the owner's newest message belong to an earlier round.

Output ONLY JSON: {"remaining": "<the task's items not posted yet, in order, or empty>", "next": "<@slug of the teammate whose step is next when the task goes in turns, or empty>", "actionable": true|false, "reason": "<short>", "promptNote": "<one line telling the teammate what to focus on, or empty>"}`

// roomGate decides whether a woken bot should take a turn, and returns a note
// for its prompt. Cheap checks first; the small model only for bot-only news.
// turnModel is the model the bot's turn would run on: triage asks it when no
// tool model gives a verdict.
func (o *Orchestrator) roomGate(ctx context.Context, host RoomHost, room *BotRoomSummary, bot *BotProfile, log []RoomLine, seenMark, turnModel string) (bool, string) {
	wake, note, _ := o.roomGateNext(ctx, host, room, bot, log, seenMark, turnModel)
	return wake, note
}

// roomGateNext is roomGate that also returns whose step the small model
// says is next ("@slug" or ""), so a teammate it names can be woken when its
// own check let it sleep.
func (o *Orchestrator) roomGateNext(ctx context.Context, host RoomHost, room *BotRoomSummary, bot *BotProfile, log []RoomLine, seenMark, turnModel string) (bool, string, string) {
	unread := roomUnread(log, bot.ID, seenMark)
	news := false
	human := false
	for _, l := range unread {
		switch l.Kind {
		case "human":
			human, news = true, true
		case "bot":
			news = true
		}
	}
	if !news {
		return false, "", ""
	}
	if human {
		return true, "", ""
	}
	sinceHuman, distinct := roomLoopState(log)
	if sinceHuman >= roomHardLoopCap {
		return false, "", ""
	}
	// Past one lap the room goes quiet, unless a goal is in flight or the
	// owner set a task in turns that still has steps left (the small model
	// decides that below, and fails closed).
	lapped := !o.roomClaimed(ctx, room.ThreadID) && sinceHuman > distinct
	if !lapped {
		for _, l := range unread {
			if l.Kind == "bot" && len(ExtractMentionedBots(l.Text, []BotProfile{*bot}, l.BotID, 1, false)) > 0 {
				return true, fmt.Sprintf("%s addressed you by name.", roomLineLabel(l)), ""
			}
		}
	}

	var roster []string
	for _, m := range room.Members {
		if m.Enabled {
			roster = append(roster, fmt.Sprintf("- %s (@%s): %s", m.Name, m.Slug, m.Description))
		}
	}
	seenUpTo := len(log) - len(unread)
	earlier := log[:seenUpTo]
	if h := lastHumanIndex(earlier); h >= 0 && len(earlier)-h > 12 {
		// Keep the owner's request in view however long the relay runs.
		earlier = append([]RoomLine{earlier[h]}, earlier[len(earlier)-11:]...)
	} else if len(earlier) > 12 {
		earlier = earlier[len(earlier)-12:]
	}
	prompt := fmt.Sprintf("Teammate to triage: %s (@%s) — %s\n\nGroup %q members:\n%s\n\nEarlier conversation:\n%s\n\nNew since this teammate last spoke:\n%s",
		bot.Name, bot.Slug, bot.Description, room.Title, strings.Join(roster, "\n"),
		orNone(roomLinesText(earlier, 400)), roomLinesText(unread, 800))
	if since := roomSinceOwner(log, ""); since != "" {
		prompt += "\n\n" + since
	}
	if lapped {
		prompt += "\n\nThe teammates have already gone round once since the owner last spoke. Wake only if the owner set a task in turns and a step of it is still not posted; otherwise do not wake."
	}
	// The verdict is a call of the room's chat: without its id Magpie listed
	// every triage as a session of its own, "未提供会话标识" (Discord: xinmm).
	ctx = llmsession.With(ctx, room.ThreadID)
	tctx, cancel := context.WithTimeout(ctx, roomTriageTimeout)
	t := parseRoomTriage(host.SmallText(tctx, roomTriageSystem, prompt, ""))
	cancel()
	via := "tool model"
	if t == nil && turnModel != "" {
		// No tool model set up (or no verdict from it): without this, every
		// bot-only wake failed closed and a relay stopped after its first lap
		// (yetone, room "all": 别, 逗, then silence). The room already runs on
		// the turn model, so it judges instead.
		fctx, fcancel := context.WithTimeout(ctx, 2*roomTriageTimeout)
		t = parseRoomTriage(host.SmallText(fctx, roomTriageSystem, prompt, turnModel))
		fcancel()
		via = turnModel
	}
	if t == nil {
		// Fail closed: a bot-only wake with no verdict stays quiet.
		stdlog.Printf("[Room] triage %s in %s: no verdict (%s) — stays quiet", bot.Slug, room.ThreadID, via)
		return false, "", ""
	}
	stdlog.Printf("[Room] triage %s in %s: wake=%v next=%q (%s) %s", bot.Slug, room.ThreadID, t.Actionable, t.Next, via, t.Reason)
	return t.Actionable, t.PromptNote, strings.TrimSpace(t.Next)
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

// roomClaimed reports whether the room has goal work in flight, which lets
// bots keep talking past one lap (up to roomHardLoopCap).
func (o *Orchestrator) roomClaimed(ctx context.Context, threadID string) bool {
	g, _ := o.Goals.GetActiveGoal(ctx, threadID)
	if g == nil {
		return false
	}
	switch g.Status {
	case "planning", "awaiting_plan_ok", "executing":
		return true
	}
	return false
}

// roomOvertaken reports whether a peer or the human posted after mark while
// botID was writing replyID.
func roomOvertaken(log []RoomLine, mark, botID, replyID string) bool {
	start := 0
	if mark != "" {
		start = -1
		for i, l := range log {
			if l.ID == mark {
				start = i + 1
				break
			}
		}
		if start < 0 {
			return false
		}
	}
	for _, l := range log[start:] {
		if l.ID == replyID || l.Kind == "system" || (l.Kind == "bot" && l.BotID == botID) {
			continue
		}
		return true
	}
	return false
}

// roomRepeats returns the id of a peer message since the human's last word
// that the reply only restates.
func roomRepeats(log []RoomLine, botID, replyID, text string) string {
	norm := func(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }
	want := norm(text)
	if want == "" {
		return ""
	}
	for _, l := range log[lastHumanIndex(log)+1:] {
		if l.Kind != "bot" || l.ID == replyID || l.BotID == botID {
			continue
		}
		if norm(l.Text) == want {
			return l.ID
		}
		if dup, _ := cronops.IsNearDuplicateReply(l.Text, text); dup {
			return l.ID
		}
		if roomRestates(l.Text, text) {
			return l.ID
		}
	}
	return ""
}

// roomRestates reports whether reply carries a peer's message over: a run of
// at least roomRestateRun letters shared with it covers most of the shorter
// of the two, once spaces, punctuation and emoji are gone. "别、逗、你…——这样
// 对吗？" restates "别 逗 你… 还真按顺序来了".
func roomRestates(peer, reply string) bool {
	a, b := roomLetters(peer), roomLetters(reply)
	short := min(len(a), len(b))
	if short < roomRestateRun {
		return false
	}
	run := longestCommonRun(a, b)
	return run >= roomRestateRun && float64(run) >= roomRestateShare*float64(short)
}

const (
	roomRestateRun   = 6
	roomRestateShare = 0.6
)

func roomLetters(s string) []rune {
	var out []rune
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, r)
		}
	}
	return out
}

func longestCommonRun(a, b []rune) int {
	a, b = a[:min(len(a), 4000)], b[:min(len(b), 4000)]
	best := 0
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			if a[i-1] == b[j-1] {
				cur[j] = prev[j-1] + 1
				best = max(best, cur[j])
			} else {
				cur[j] = 0
			}
		}
		prev, cur = cur, prev
	}
	return best
}

func (o *Orchestrator) buildRoomPromptContext(ctx context.Context, room *BotRoomSummary, bot *BotProfile, note string, roomLog []RoomLine) string {
	var members []string
	for _, m := range room.Members {
		if !m.Enabled {
			continue
		}
		me := ""
		if m.BotID == bot.ID {
			me = " — you"
		}
		members = append(members, fmt.Sprintf("- %s (@%s)%s: %s", m.Name, m.Slug, me, m.Description))
	}
	allBots, _ := o.Registry.ListBots(ctx, true)
	byID := make(map[string]BotProfile, len(allBots))
	for _, b := range allBots {
		byID[b.ID] = b
	}
	goalBlock := o.Goals.FormatPromptBlock(ctx, room.ThreadID, byID)
	lines := []string{
		fmt.Sprintf(`<bot_room threadId="%s">`, room.ThreadID),
		fmt.Sprintf("You are %s (@%s), one member of the group chat %q. The owner (a human) is here with these teammates:", bot.Name, bot.Slug, room.Title),
		strings.Join(members, "\n"),
		"",
		"It works like a human group chat: every message reaches everyone, nobody hands out turns, and each member decides for themselves whether to speak.",
		"",
		"How to behave:",
		`- Silence is the default. Speak only when you are named or @mentioned, when you are asked something in your specialty, or when your reply moves the work forward. Otherwise reply exactly "(no output)" and nothing else.`,
		"- When the owner addresses a teammate by name, that teammate answers; the rest stay quiet unless they hold something that teammate does not.",
		"- Reply from what is actually posted in the chat right now, not from what you expect others to say. Read the newest messages first and carry on from the last one.",
		`- When the owner gives the group a task to do in turns — one by one, in order, each of you, take turns, a relay, a count, a chain — you are one player, not the whole team. Find the next step that has not been posted yet, post only that one step, and stop. Never do the whole sequence yourself, never redo a step a teammate already posted, and never post the finished result. If every step is posted, reply "(no output)".`,
		"- Never repeat or restate what a teammate already said. If someone is already doing it, leave it to them; add only what is new.",
		"- If a teammate who was asked to do something is absent or silent and you can do it, cover for them briefly and say so.",
		"- Judge whether the work is done by the items that were asked for, not by how many people have replied. When every item is covered, stop.",
		`- Never claim or pass the floor ("over to @x", "let me hand this to…", "waiting for my turn"), and never write protocol markers or talk about turns.`,
		"- Teammates' messages appear as `[Name (@slug)]: ...` and the owner's as `[Owner (User)]: ...`. Stay in your own identity and specialty; never speak for a teammate.",
		"- Write short, the way a person types in a group chat. @mention a teammate only when you need something specific from them.",
		"- If newer messages overtake your reply while you write it, the room may drop it and let you read again. That is normal.",
		"- For multi-step work use the Goal Blackboard (`alma room goal set`, `alma room task add`, `alma room goal start`, `alma room decision add`).",
		"- If a decision needs the owner, run `alma room pause \"<question>\"`.",
		fmt.Sprintf("- What is in front of you may be only the recent part of this chat; the room keeps all of it. Look further back only when a reply depends on something that is not in front of you — who said something earlier, a decision or number agreed before, what was settled last week: `alma room history %s --grep \"<words>\"` searches the whole room, `alma room history %s --limit 30 --before <messageId>` pages back. Do not read the history otherwise.", room.ThreadID, room.ThreadID),
	}
	if goalBlock != "" {
		lines = append(lines, "", goalBlock)
	}
	if since := roomSinceOwner(roomLog, bot.ID); since != "" {
		lines = append(lines, "", since)
	}
	if note = strings.TrimSpace(note); note != "" {
		lines = append(lines, "", "Why you were woken: "+note)
	}
	lines = append(lines, "</bot_room>")
	return strings.Join(lines, "\n")
}

// roomSinceOwnerMax bounds the posts roomSinceOwner lists.
const roomSinceOwnerMax = 24

// roomSinceOwner lists what was posted after the owner's newest message,
// in order, so a task given again is played from that message on. In a
// room that had run the same relay before, Designer counted an earlier
// round's 逗 as already posted and said 你, skipping 逗 (yetone, room
// "all", 0.4.2887). "" when the window has no owner message.
func roomSinceOwner(log []RoomLine, botID string) string {
	last := -1
	for i, l := range log {
		if l.Kind == "human" {
			last = i
		}
	}
	if last < 0 {
		return ""
	}
	var posts []string
	for _, l := range log[last+1:] {
		if l.Kind != "bot" {
			continue
		}
		text := strings.Join(strings.Fields(l.Text), " ")
		if r := []rune(text); len(r) > 160 {
			text = string(r[:160]) + "…"
		}
		who := fmt.Sprintf("%s (@%s)", l.Name, l.Slug)
		if l.BotID == botID {
			who += " — you"
		}
		posts = append(posts, fmt.Sprintf("%d. %s: %s", len(posts)+1, who, text))
	}
	if n := len(posts); n > roomSinceOwnerMax {
		posts = append([]string{fmt.Sprintf("(%d earlier posts not shown)", n-roomSinceOwnerMax)}, posts[n-roomSinceOwnerMax:]...)
	}
	out := []string{"Posted since the owner's newest message, in order (hidden and passed replies left out):"}
	if len(posts) == 0 {
		out = append(out, "- nothing yet")
	} else {
		out = append(out, posts...)
	}
	out = append(out, "When that message gives a task (again), only these posts count toward it: steps said before it belong to an earlier round, even when they look the same.")
	return strings.Join(out, "\n")
}
