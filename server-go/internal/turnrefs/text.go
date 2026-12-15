package turnrefs

// Code extracted from electron/references/context.ts (USAGE_RULES) and
// shared/lib/references/core.ts (REFERENCE_KIND_META's modelHint, in key order).

var kindHints = []struct{ kind, hint string }{
	{"date", "An absolute date/range in a stated timezone. Resolve supplies source lookups; message dates are not event/due/completion dates. Scheduling requires an explicit request."},
	{"file", "A file or directory in a workspace. Resolve gives the absolute path (and host) — read/edit it with your file tools."},
	{"project", "A workspace/project folder (local or on an SSH host). Resolve gives its path, host and recent threads."},
	{"host", "A machine: `local` or a registered SSH host. Resolve gives the ssh target; run commands there with `ssh <target> <cmd>` or by switching the workspace to a project on that host."},
	{"agent", "A subagent (managed specialist profile, built-in subagent type, or custom agent definition). Delegate to it with the Task tool using the parameter shown on the card (`agent_id` or `subagent_type`)."},
	{"skill", "An installed skill. Load it with the Skill tool (by name) before following its instructions."},
	{"prompt", "A saved prompt / rule text. Resolve returns the full text — treat it as instructions to follow."},
	{"thread", "Another conversation. Resolve gives its title and a digest; `alma ref resolve <uri> --full` returns the transcript."},
	{"message", "A single message (addressed by slot, so it follows edits). Resolve returns its text."},
	{"snippet", "A text selection captured from a message. Resolve returns the exact quoted text plus its source."},
	{"mission", "An agent-crew mission. Resolve gives objective, status, sprints and runs."},
	{"plan", "A Plan Weave plan, task or block in a workspace. Drive it with `alma plan …` from that workspace."},
	{"mcp", "An MCP server. Resolve lists its tools; call them through the normal tool surface."},
	{"model", "A provider:model id. Use it for Task `model` or when the user asks to run something with this model."},
	{"memory", "A semantic memory card in Alma's memory store (created by `alma memory add` or auto-extraction) — NOT a Markdown file under a memory/ directory; those are plain files (@file). Resolve returns its content."},
	{"artifact", "A generated artifact (code/html/react/mermaid/svg/script) inside a message. Resolve returns its title, type and content."},
	{"tool", "One tool call made in a conversation. Resolve returns the tool name, input and result — use it to refer back to \"what that search/command found\"."},
	{"task", "A specific subagent run. Resolve gives its agent, status and output summary; resume/inspect via the Task tooling."},
	{"provider", "An AI provider configuration. Resolve lists its enabled models."},
	{"cron", "A scheduled/cron job. Resolve gives its schedule, what it runs and last-run status; manage with `alma cron …`."},
	{"module", "An Alma capability module — the COLLECTION of one kind of object plus its management verbs (e.g. @Themes can switch/randomize, @Remote Hosts can test all). Resolve gives the module's CLI cheatsheet; a specific object of that kind is its own @."},
	{"mail", "An ingested email (inbox item / 原料仓). Resolve gives headers, body and attachment file paths. Draft a reply/forward with `alma mail draft <id> …`; the USER confirms sending — never send yourself."},
	{"rearview", "A 倒后镜 trail line — the system waypoints one run passed through (closed vocabulary; ✓ receipt, ! explicit failure, ? no reliable receipt — never coerce ? into either). Resolve gives the line and a pointer back to its thread; explore with `alma rearview show|stats|diff|filter|freeze`. Never decide to share/upload it for the user."},
	{"bundle", "A 记录束 — a user-picked set of conversation turn cards, stored as POINTERS only (never copies). Lightweight by design: it exists so several turns can be referenced at once, or handed to a 结晶 as formation material, without minting a top-level object per pick. Resolve gives the turn anchors and their previews."},
	{"crystal", "A 结晶 (crystallization) object — something the user kept naming (nucleus) or chose to observe (seed), condensing toward a formal @-object. Candidates can be referenced and fed materials but NEVER executed; only the user can approve crystallization, and a formal crystal still resolves to content only (promotion to Skill/rule is a separate, higher gate)."},
	{"scratch", "A temporary reference the user gathered for the discussion at hand (a text passage, a file, an image, a web page or a media file). It lives 30 minutes from capture: resolve gives its content/path while it lives, and for as long as a sent message quotes it; an expired one that was never sent has no content left — say so and ask the user to add it again or keep it. If one is worth keeping, SUGGEST the user keep it (升级为 @, which turns it into a snippet/file); you cannot promote it yourself."},
}

const usageRulesHead = "How to use references:\n- A token like @[label](alma://kind/id) in a message is a pointer to a real object in Alma; the cards below describe each one. Never guess at their contents — resolve when you need more than the card: `alma ref resolve <uri>` (card as JSON) or `alma ref resolve <uri> --full` (full text/transcript/file body).\n- Kinds: "

const usageRulesTail = "\n- When the user combines references, read them as a task graph: agent refs say WHO should do it (Task tool — use agent_id or subagent_type as shown on the card), skill/prompt refs say HOW (load the skill / follow the rule text), file/thread/message/snippet refs are the INPUTS, host/project refs say WHERE to run and WHERE to write results.\n- Find more objects with `alma ref search \"<query>\" [--kind <kind>]`, see who mentions an object with `alma ref backlinks <uri>`. To point the user at an object in your reply, write a markdown link with its URI: [label](alma://kind/id) — it renders as a clickable card.\n- scratch refs (alma://scratch/…) are TEMPORARY: material the user put on the table for this discussion, gone from the table 30 minutes after capture. One the user quoted in a sent message stays readable with the conversation; a card marked (MISSING) with \"expired\" means the content is gone — say so, never reconstruct it. When one clearly deserves to outlive the conversation, suggest the user keep it (升级为 @ in the reference page); there is no command for you to keep it.\n- module refs are capability modules (the set of one kind of object + its management verbs): resolve one for its CLI cheatsheet. When the user describes an intent with no @ at all, try `alma ref search \"<their words>\" --kind module` to find the right module (反查).\n- Surface honesty: prefer Alma's own surfaces for work the user will continue in — files open in the sidebar editor, URLs/evidence in the built-in browser, host logins in the sidebar Terminal. When you act on an object, NAME the surface your action actually touched, and never report an adjacent action's success as the surface the user asked for (a sidebar Terminal SSH session is not the Remote Hosts settings page). The object's `@` page shows surface buttons — link the object's URI when the user should pick."
