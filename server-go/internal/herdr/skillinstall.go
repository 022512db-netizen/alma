package herdr

// The skills Node's registerHerdrRoutes installs at every boot (its
// setTimeout 0 after building HerdrService): alma-send-file
// (electron/herdr/send-skill.ts) and alma-swarm (electron/swarm/skill.ts),
// written into each installed agent's skills folder. A lazy boot that
// leaves Node down installs them here instead (herdr P1); a woken Node
// finds them current and writes nothing. TestSkillTextsMirrorNode keeps the
// texts in step with the TypeScript.

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// SendSkillName is SEND_SKILL_NAME.
const SendSkillName = "alma-send-file"

// SwarmSkillName is SWARM_SKILL_NAME.
const SwarmSkillName = "alma-swarm"

// Marker is send-skill.ts MARKER: a copy without it is the user's own.
const Marker = "<!-- alma-managed-skill: Alma keeps this file up to date. Edit a copy under another name to keep your changes. -->"

// AgentSkillDirs is agentSkillDirs(home, env): the skills folders of the
// agents installed here, only those whose own folder exists.
func AgentSkillDirs(home string, env func(string) string) []string {
	var dirs []string
	add := func(agentDir string, sub ...string) {
		if _, err := os.Stat(agentDir); err == nil {
			dirs = append(dirs, filepath.Join(append([]string{agentDir}, sub...)...))
		}
	}
	or := func(v, fallback string) string {
		if v != "" {
			return v
		}
		return fallback
	}
	add(or(env("CLAUDE_CONFIG_DIR"), filepath.Join(home, ".claude")), "skills")
	add(or(env("CODEX_HOME"), filepath.Join(home, ".codex")), "skills")
	add(filepath.Join(home, ".agents"), "skills")
	add(filepath.Join(home, ".pi", "agent"), "skills")
	add(filepath.Join(home, ".omp", "agent"), "skills")
	return dirs
}

// skillWrite: the file installManagedSkill writes for name in dir, ok=false
// when it is current, the user's own, or unreadable (a folder, say).
func skillWrite(dir, name, text string) (string, bool) {
	file := filepath.Join(dir, name, "SKILL.md")
	cur, err := os.ReadFile(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return file, true
	case err != nil:
		return "", false // readFileSync throws: the catch skips it
	case string(cur) == text:
		return "", false
	case !bytes.Contains(cur, []byte(Marker)):
		return "", false // the user's own now
	}
	return file, true
}

// InstallManagedSkill is installManagedSkill: writes text where it is
// missing or out of date and returns the files written.
func InstallManagedSkill(name, text string, dirs []string) []string {
	var written []string
	for _, dir := range dirs {
		file, ok := skillWrite(dir, name, text)
		if !ok {
			continue
		}
		if os.MkdirAll(filepath.Dir(file), 0o777) != nil || os.WriteFile(file, []byte(text), 0o666) != nil {
			continue // a folder we may not write: the agent goes without
		}
		written = append(written, file)
	}
	return written
}

// bootSkills are the two registerHerdrRoutes installs, in its order.
var bootSkills = [][2]string{{SendSkillName, SendSkill}, {SwarmSkillName, SwarmSkill}}

// InstallBootSkills installs both skills into AgentSkillDirs(home, env).
func InstallBootSkills(home string, env func(string) string) []string {
	dirs := AgentSkillDirs(home, env)
	var out []string
	for _, s := range bootSkills {
		out = append(out, InstallManagedSkill(s[0], s[1], dirs)...)
	}
	return out
}

// BootSkillsPending lists the files InstallBootSkills would write.
func BootSkillsPending(home string, env func(string) string) []string {
	var out []string
	for _, dir := range AgentSkillDirs(home, env) {
		for _, s := range bootSkills {
			if f, ok := skillWrite(dir, s[0], s[1]); ok {
				out = append(out, f)
			}
		}
	}
	return out
}

// AgentSkillsOn is send-skill.ts agentSkillsOn: Settings → General →
// "Install Alma's skills for coding agents" is on unless
// general.installAgentSkills is false (a missing or odd general, on).
func AgentSkillsOn(settings *jsonx.Object) bool {
	if settings == nil {
		return true
	}
	gv, _ := settings.Get("general")
	g, ok := jsonx.AsObject(gv)
	if !ok {
		return true
	}
	v, _ := g.Get("installAgentSkills")
	return v != false
}

// Enabled is send-skill.ts herdrEnabledOn: Settings → General → "Use
// Herdr" is on unless general.herdrEnabled is false. Off, Alma does not
// start Herdr Core nor wake Node for herdr (Discord: OverStep).
func Enabled(settings *jsonx.Object) bool {
	if settings == nil {
		return true
	}
	gv, _ := settings.Get("general")
	g, ok := jsonx.AsObject(gv)
	if !ok {
		return true
	}
	v, _ := g.Get("herdrEnabled")
	return v != false
}

// RemoveManagedSkill is removeManagedSkill: takes away the copies of name
// Alma wrote (those with Marker) from each folder, and the skill's folder
// when that leaves it empty; the user's own copies stay. Returns the files
// removed.
func RemoveManagedSkill(name string, dirs []string) []string {
	var removed []string
	for _, dir := range dirs {
		skillDir := filepath.Join(dir, name)
		file := filepath.Join(skillDir, "SKILL.md")
		cur, err := os.ReadFile(file)
		if err != nil || !bytes.Contains(cur, []byte(Marker)) {
			continue // missing, unreadable or the user's own
		}
		if os.Remove(file) != nil {
			continue // a folder we may not write: left as it is
		}
		removed = append(removed, file)
		if ents, err := os.ReadDir(skillDir); err == nil && len(ents) == 0 {
			os.Remove(skillDir)
		}
	}
	return removed
}

// SyncAgentSkills is index.ts syncAgentSkills: on installs both skills
// (installSendSkill, then alma-swarm), off removes Alma's copies of both.
func SyncAgentSkills(on bool, dirs []string) []string {
	if on {
		return append(InstallManagedSkill(SendSkillName, SendSkill, dirs), InstallManagedSkill(SwarmSkillName, SwarmSkill, dirs)...)
	}
	return append(RemoveManagedSkill(SendSkillName, dirs), RemoveManagedSkill(SwarmSkillName, dirs)...)
}

// SendSkill is send-skill.ts SEND_SKILL.
const SendSkill = "---\n" +
	"name: alma-send-file\n" +
	"description: \"Send a file to the user in the Alma chat when you run inside a Herdr pane (HERDR_ENV, HERDR_PANE_ID or HC_TERMINAL_ID is set). Use it whenever the user asks you to send, share, give or show them a file, or when you made something for them to have: a PDF, document, spreadsheet, slide deck, image, archive, audio or video. The file shows in their chat as a card they can open, on their computer or their phone. Never email the file, upload it somewhere, or only print its path instead. Also use it to show the user something live in their chat (a chart, a diagram, a small interactive tool) with `alma send widget`.\"\n" +
	"allowed-tools:\n" +
	"  - Bash\n" +
	"---\n" +
	"<!-- alma-managed-skill: Alma keeps this file up to date. Edit a copy under another name to keep your changes. -->\n" +
	"\n" +
	"# Send a file to the user\n" +
	"\n" +
	"You run in a Herdr pane, and the user follows your conversation in Alma's\n" +
	"chat, on this computer or on their phone. To hand them a file, run:\n" +
	"\n" +
	"```bash\n" +
	"alma send file \"/absolute/path/to/report.pdf\" \"optional caption\"\n" +
	"```\n" +
	"\n" +
	"- Use the file's absolute path, quoted. Any file type works; pictures can\n" +
	"  go with `alma send photo`, which shows the picture itself.\n" +
	"- Send each file with its own command. Afterwards, tell the user in a line\n" +
	"  what you sent; there is no need to repeat the path.\n" +
	"- If `alma` is not found, run `~/.local/bin/alma` instead.\n" +
	"- Do not mail the file, upload it to a file host, or open it in Finder to\n" +
	"  deliver it: `alma send file` is how the user receives files here.\n" +
	"\n" +
	"## Show a live widget\n" +
	"\n" +
	"When a picture explains it better than words (a chart, a diagram, a small\n" +
	"calculator or simulation), write it as one HTML file and run:\n" +
	"\n" +
	"```bash\n" +
	"alma send widget \"/absolute/path/to/widget.html\" \"Title\"\n" +
	"```\n" +
	"\n" +
	"- The chat draws the page inline, sized to its content and in the app's\n" +
	"  theme, on the computer and on the phone.\n" +
	"- Write a fragment: no `<!DOCTYPE>`, `<html>`, `<head>` or `<body>`.\n" +
	"  Put styles in a `<style>` and code in a `<script>`. Leave the outer\n" +
	"  background transparent.\n" +
	"- Take colours from the app so it fits light and dark: `var(--foreground)`,\n" +
	"  `var(--muted-foreground)`, `var(--background)`, `var(--card)`,\n" +
	"  `var(--border)`, `var(--primary)`, `var(--chart-1)` to\n" +
	"  `var(--chart-5)`, `var(--radius)`, `var(--font-sans)`, `var(--font-mono)`.\n" +
	"- Scripts may load libraries from cdnjs.cloudflare.com, cdn.jsdelivr.net,\n" +
	"  unpkg.com or esm.sh. Keep everything else in the file.\n" +
	"- A button can ask you for more: `sendPrompt(\"…\")` sends the text to you\n" +
	"  as the user's next message.\n" +
	"- Give each widget a new file name; the chat shows what the file holds now.\n"

// SwarmSkill is electron/swarm/skill.ts SWARM_SKILL.
const SwarmSkill = "---\n" +
	"name: swarm\n" +
	"description: \"Run a swarm: several agents working in parallel on one task, each in its own herdr chat, collaborating through a shared message board that the user watches in Alma. Use when the user asks for a swarm (/swarm), or explicitly for several agents to work on something at once. Needs a Herdr pane (HERDR_PANE_ID or HC_TERMINAL_ID set). Also read this if your first message says you are a member of a swarm.\"\n" +
	"allowed-tools:\n" +
	"  - Bash\n" +
	"---\n" +
	"<!-- alma-managed-skill: Alma keeps this file up to date. Edit a copy under another name to keep your changes. -->\n" +
	"\n" +
	"# Swarm\n" +
	"\n" +
	"A swarm is a set of workers, each its own agent in its own herdr chat, that\n" +
	"collaborate by posting to one shared board. The user watches the board, the\n" +
	"members and the mention graph in Alma's Swarm panel and can post to it.\n" +
	"\n" +
	"Everything goes through `alma swarm` (`~/.local/bin/alma swarm` if `alma`\n" +
	"is not found). It knows who you are from `$HERDR_PANE_ID` (`$HC_TERMINAL_ID` in Herdr.app).\n" +
	"\n" +
	"| Command | What it is for |\n" +
	"|---|---|\n" +
	"| `alma swarm add <name> --brief \"…\"` | add a worker (the first add makes you the coordinator) |\n" +
	"| `alma swarm post \"@name …\"` | say something on the board; this is how work is assigned |\n" +
	"| `alma swarm read [--since N] [--mentions]` | read the board |\n" +
	"| `alma swarm wait [--since N] [--all] [--timeout S]` | sleep until a post names you (or anything, with --all) |\n" +
	"| `alma swarm status` | each member's state, agent, model and posts |\n" +
	"| `alma swarm title \"…\"` | name the swarm (coordinator) |\n" +
	"| `alma swarm plan '<json>'` | the plan the Overview shows (coordinator) |\n" +
	"| `alma swarm model <name> <model>` | switch a member's model, keeping its conversation |\n" +
	"| `alma swarm kill <name>` | close a member's chat for good |\n" +
	"| `alma swarm channel list\\|create\\|subscribe\\|unsubscribe\\|archive [name]` | channels |\n" +
	"\n" +
	"## If you are a worker\n" +
	"\n" +
	"Your first message says so and holds your brief. Do the piece yourself, in\n" +
	"your folder, with your own tools; the board is only for talking.\n" +
	"\n" +
	"- When your piece is finished, post `alma swarm post \"@<who added you> [done] <what you did, where it is, what is left>\"`, then end your turn.\n" +
	"- **Ending your turn parks you.** A post that names you arrives as a new\n" +
	"  message in your chat. Never loop on `read` or `wait` for a reply: end the\n" +
	"  turn instead.\n" +
	"- Post results, questions, blockers and decisions — short. No greetings,\n" +
	"  acknowledgements or \"working on it\".\n" +
	"- `@name` wakes that member, so name only whoever acts next. Refer to earlier\n" +
	"  posts by number (`#4`) instead of copying them.\n" +
	"- When your own piece splits, add helpers: `alma swarm add <name> --brief \"…\"`.\n" +
	"  They report to you; you integrate and report upward, and you may `kill`\n" +
	"  or `model` them.\n" +
	"\n" +
	"## If you coordinate\n" +
	"\n" +
	"### Do not do the work\n" +
	"\n" +
	"Technical work goes to the swarm. A coordinator writing code is a coordinator\n" +
	"not watching the swarm, and an unwatched swarm quietly stops. Reading is not\n" +
	"doing: read what comes back, judge it, decide what happens next — that is the\n" +
	"job. Investigations, research, builds, tests and review fixes go to workers\n" +
	"too. Keep your turns short — brief, reply, end the turn — so you stay free for\n" +
	"the user. When the user asks for something new mid-swarm, brief a worker.\n" +
	"\n" +
	"### Start it\n" +
	"\n" +
	"1. **Size the swarm, then split the task** into pieces that do not collide:\n" +
	"   one worker per file, target or question, and say who owns what before\n" +
	"   anyone starts. Two workers editing the same file is the failure to design\n" +
	"   out. Stay lean: every worker costs tokens and reads every post. Count the\n" +
	"   pieces that can truly proceed independently, add that many workers, plus a\n" +
	"   verifier for every two to four of them.\n" +
	"2. **Name the swarm**: `alma swarm title \"the parser rewrite\"` (after the\n" +
	"   first add, which creates it).\n" +
	"3. **Add a worker per piece**, named for its job:\n" +
	"\n" +
	"```bash\n" +
	"alma swarm add parser --brief \"You own src/parser.rs. Make the three failing cases in parser_test.rs pass without changing the test. Post [done] with the diff summary and the test output when they pass.\"\n" +
	"```\n" +
	"\n" +
	"   - **The brief is public**: `add` posts it as you, `@parser <brief>`, and it\n" +
	"     is the worker's first message, so it starts at once.\n" +
	"   - **The brief is everything the worker gets.** It has not seen this\n" +
	"     conversation. Say what it owns, what it must not touch, what it needs to\n" +
	"     know that it cannot easily find, and what \"done\" looks like.\n" +
	"   - Workers run your own agent and model unless the user asks otherwise\n" +
	"     (`--agent claude|codex|pi`, `--model <m>`). Never pick other models on\n" +
	"     your own initiative.\n" +
	"   - Many copies of one role: `--n 4` (or `--task \"slice 1\" --task \"slice 2\"`)\n" +
	"     makes `name-1`…`name-k`; `@name` and `kill name` address the group.\n" +
	"   - Authors editing at the same time get their own working copy:\n" +
	"     `--workspace share` (a git worktree on branch `swarm/<name>-…`) or\n" +
	"     `--workspace branch` (a local clone). Readers and verifiers stay in yours.\n" +
	"     Have each author commit in its copy, and land the branches yourself.\n" +
	"4. **Write the plan** for the Overview, one task line per worker:\n" +
	"\n" +
	"```bash\n" +
	"alma swarm plan '{\"goal\":{\"title\":\"Parser rewrite\",\"line\":\"New recursive-descent parser, old tests green\"},\"tasks\":{\"parser\":\"src/parser.rs\",\"lexer\":\"src/lexer.rs\",\"verifier\":\"runs the suite, reviews diffs\"},\"threads\":[{\"id\":\"core\",\"title\":\"Core\",\"tasks\":[\"parser\",\"lexer\"]},{\"id\":\"check\",\"title\":\"Checks\",\"tasks\":[\"verifier\"]}]}'\n" +
	"```\n" +
	"\n" +
	"5. Add every worker in the turn that creates the swarm, tell the user the\n" +
	"   swarm is running (they watch it in Alma's Swarm panel), and end the turn.\n" +
	"\n" +
	"Names are short, lowercase, unique, and never reused: a killed `parser` is\n" +
	"replaced by `parser-2`. `all`, `coordinator`, `you` and `monitor` are\n" +
	"reserved.\n" +
	"\n" +
	"### Keep it going\n" +
	"\n" +
	"Each member is exactly one of:\n" +
	"\n" +
	"- `waiting`: its turn is over, costing nothing. It wakes only for a post\n" +
	"  that names it — hand it work by name.\n" +
	"- `working`: in a turn. It sees a post naming it when the turn ends.\n" +
	"- `blocked`: its chat waits on a question or approval; the user answers it.\n" +
	"- `starting`: its chat is opening.\n" +
	"- `stopped`: its chat is gone. A post naming it opens a new chat for it.\n" +
	"- `killed`: gone for good. `add` a fresh worker if its work is unfinished.\n" +
	"\n" +
	"Posts that name you arrive as messages in your chat, so the loop is: judge\n" +
	"what came back — accept it, send it back, or pass it on, by name, citing\n" +
	"`#seq` — hand idle workers the next step, report to the user, end the turn.\n" +
	"Use `alma swarm wait` only when you must stay inside a turn.\n" +
	"\n" +
	"If every worker is `waiting` and the job is not done, nobody is coming: the\n" +
	"swarm waits on you. Alma's monitor posts `@coordinator [stall]` when the\n" +
	"whole swarm has been quiet for three minutes; act on it that turn — read the\n" +
	"posts it cites and hand out the next step. Do not reply to the monitor.\n" +
	"\n" +
	"### Addressing\n" +
	"\n" +
	"- `@name` for work for one worker (or a whole numbered group). Most posts.\n" +
	"- `@all` only for what is genuinely everyone's: a rule, a decision, an\n" +
	"  interface. It wakes every worker.\n" +
	"- `@#channel` wakes everyone in that channel.\n" +
	"- `@you` reaches the user in Alma (\"Needs you\"). Use it for decisions only\n" +
	"  they can make; otherwise talk to them in your own chat as usual.\n" +
	"- `@name` is a doorbell, never a CC: it costs that agent a turn. Tell workers\n" +
	"  to name only the peer who acts next, and `@coordinator` only for the final\n" +
	"  result, a blocker or a decision.\n" +
	"\n" +
	"### Channels\n" +
	"\n" +
	"With more than about eight workers, or two or more independent areas, give\n" +
	"each area a channel: `alma swarm channel create parser`, then\n" +
	"`alma swarm add lexer --channel parser --brief \"…\"`. Everyone is always in\n" +
	"`main`; a member sees `main` plus its channels. Post area talk with\n" +
	"`--channel parser`, and keep `main` for what crosses areas. A helper joins\n" +
	"its adder's channels. Archive an area when it is done.\n" +
	"\n" +
	"### Finish\n" +
	"\n" +
	"When you report the finished job to the user, first post one line\n" +
	"`alma swarm post \"[done] <summary>\"` with no `@` in it: the Swarm panel\n" +
	"marks the swarm done and the monitor goes quiet. Kill workers only when there\n" +
	"is nothing left for them; a waiting worker costs nothing.\n" +
	"\n" +
	"## Things that will bite\n" +
	"\n" +
	"- `kill` is permanent and closes the chat; it is never a pause.\n" +
	"- A switched model keeps the member's conversation; Codex can't be switched,\n" +
	"  kill and re-add it with `--model` instead. Switch only a waiting member.\n" +
	"- The board outlives every turn: `alma swarm read --since 0` if you lose\n" +
	"  your place.\n" +
	"- A member out of quota stays `waiting`; switch its model (`alma swarm model\n" +
	"  <name> <model>`) and tell the user which model ran out.\n"
