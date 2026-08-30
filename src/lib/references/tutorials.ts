/**
 * What a functional `@` object IS, written for the person using it.
 *
 * Two decisions worth stating, because both were forks in the road:
 *
 * Per KIND, not per instance. A tutorial for every installed skill or MCP
 * server cannot be written or maintained — those arrive from outside. What can
 * be written once is what a Skill *is*, how you ask for one, what it may touch,
 * what it will ask before doing. The instance then supplies its own content
 * (a skill's SKILL.md, a tool's schema), and the two read as one page.
 *
 * Static, not generated. The whole point is that someone who has not connected
 * a model yet can attach `@` objects and learn what Alma can do, so a tutorial
 * that needs a model to exist would be missing exactly when it is most needed.
 * These strings ship with the app and cost nothing to read.
 */
import type { ReferenceKind } from './core';

/** Sections every functional tutorial answers, in this order. */
const TUTORIALS: Partial<Record<ReferenceKind, string>> = {
    skill: `
## What it is
A skill is a packaged set of instructions Alma loads on demand — a procedure someone wrote down, not a button. Attaching one tells Alma to follow that procedure for this message.

## When to reach for it
When the task has a *right way* to be done that you would otherwise have to re-explain: a deploy sequence, a review checklist, a repo-specific workflow.

## Before you use it
The skill must be installed and enabled (Settings → Skills). A disabled skill still appears here so you can read it, but it will not run.

## How to ask for it
Plain language is enough once it is attached: "follow this for the payments module". You can also name it directly — "use the release skill" — and Alma will load it without an \`@\`.

## What it can touch
Whatever its own instructions say, using the tools it is allowed. The skill's content is below — the allowed tools are part of it, and it cannot quietly exceed them.

## What will ask first
Anything the skill does that is itself gated — running a command, writing outside the workspace — still asks. A skill does not grant permissions.

## Where it stops
A skill is instructions, not magic: if it says "run the tests" and there are none, it will report that rather than invent them. It also does not persist — attaching it applies to this turn, not to the whole thread.

## Examples
- \`@skill\` + "do this for the auth service" — apply a procedure to a new target.
- "which of my skills applies here?" — no \`@\` needed; Alma can search them.

## Backing out
Delete the \`@\` from the draft before sending and nothing was loaded. After sending, simply do not reference it again — nothing is left behind.
`,
    agent: `
## What it is
An agent is a separately-configured worker with its own model, tools and instructions. Attaching one says: hand this part of the work to that worker.

## When to reach for it
When a job wants a different setup than the current conversation — a cheaper model for bulk edits, a research-shaped agent for a broad sweep, a reviewer with a narrower tool set.

## Before you use it
The agent must exist and its model must be reachable. An agent pointing at a provider you have not configured will fail at launch, not silently.

## How to ask for it
"Have @<agent> look at the migration" — or describe the work and let Alma pick. Attaching one is you overriding that choice.

## What it can touch
Its own tool set and the workspace it is launched in. It reports back; it does not take over your conversation.

## What will ask first
The same gates you have: risky commands, writes outside the workspace. An agent inherits your permissions, it does not widen them.

## Where it stops
It cannot see this conversation unless what it needs is in the instructions it is given. Vague delegation produces vague work — say what "done" means.

## Examples
- \`@agent\` + "find every call site of this API and list them" — parallel search.
- \`@agent\` + "review this diff for correctness only" — a narrow lens on purpose.

## Backing out
Remove the \`@\` before sending. A running agent can be stopped from the task list; its partial output stays visible rather than vanishing.
`,
    tool: `
## What it is
A tool is a single capability Alma can invoke — read a file, run a command, search the web. Attaching one points at that capability specifically.

## When to reach for it
When you know the operation you want and want it named, rather than described: "use @Read on this path" instead of "look at this file, maybe".

## Before you use it
Nothing, for built-ins. Tools from an MCP server need that server connected.

## How to ask for it
Name it and say what for. Tools are chosen automatically most of the time — attaching one is a way to be explicit, not a requirement.

## What it can touch
Exactly what its parameters allow, and nothing else. The schema below is the full extent of it.

## What will ask first
Tools that change things — running commands, editing files, sending anything outward — ask before acting unless you have already allowed that kind of action.

## Where it stops
A tool does one thing. Asking it to do a second thing produces an error, not an improvisation.

## Examples
- \`@tool\` + "on src/index.ts" — a specific operation on a specific target.
- "what can this tool actually do?" — read the schema here first; it costs nothing.

## Backing out
Remove it from the draft. Nothing has run until you send.
`,
    mcp: `
## What it is
An MCP server is an outside program that lends Alma a set of tools — a database client, a ticketing system, a browser.

## When to reach for it
When the work needs something Alma does not have on its own, and there is a server for it.

## Before you use it
The server must be connected and authenticated. A server that needs a login shows that here rather than failing mid-task.

## How to ask for it
Describe the outcome — "find my open tickets" — once the server is connected. Attaching it scopes the request to that server when several could answer.

## What it can touch
Whatever the server exposes, on the account it is authenticated as. That is outside Alma and outside this machine: treat it as real.

## What will ask first
Anything that writes, sends or deletes through the server. Reads generally do not.

## Where it stops
Alma cannot exceed the server's own tools, and cannot repair a server that is down — it will say so instead of guessing at the answer.

## Examples
- \`@mcp\` + "list what you can do" — the tool list, read locally.
- \`@mcp\` + "search for X" — scoped to that server when several might match.

## Backing out
Remove the \`@\`, or disconnect the server in Settings to remove its tools entirely.
`,
    model: `
## What it is
A specific model from a specific provider. Attaching one says: answer this with that.

## When to reach for it
When the message deserves a different trade-off than your default — something cheaper for a mechanical task, something stronger for a hard one.

## Before you use it
The provider must be configured with a working key or session. A model you cannot reach is shown here so you can see what it would need.

## How to ask for it
Attaching it is the whole instruction. You can also switch the composer's model, which applies until you change it again — the \`@\` applies to this message.

## What it can touch
Nothing by itself. A model choice changes who answers, not what they are allowed to do.

## What will ask first
Nothing extra. Permissions belong to the conversation, not to the model.

## Where it stops
Capabilities differ: not every model accepts images, calls tools, or holds the same amount of context. Those limits are listed here rather than discovered mid-answer.

## Examples
- \`@model\` + "just reformat this" — spend less on something mechanical.
- \`@model\` + "think this through" — spend more where it matters.

## Backing out
Remove the \`@\`; the composer's own model selection is unchanged either way.
`,
    prompt: `
## What it is
A saved prompt — wording you have used before and want again, exactly.

## When to reach for it
When you have already found the phrasing that works and re-typing it invites drift.

## Before you use it
Nothing. Saved prompts are yours and local.

## How to ask for it
Attach it and add what is specific to today. The saved text carries the constant part.

## What it can touch
Nothing on its own — it becomes words in your message.

## What will ask first
Nothing. It is text until you send it.

## Where it stops
A prompt cannot make a model do what it cannot do; it makes YOU consistent, which is usually the harder half.

## Examples
- \`@prompt\` + "…for the billing module this time".

## Backing out
Delete it from the draft; the saved copy is untouched.
`,
    cron: `
## What it is
A scheduled job: something Alma runs on its own, on a clock, without you present.

## When to reach for it
When you want to inspect or change a schedule — attaching it here shows what it runs, when, and what happened last time.

## Before you use it
Alma has to be running for a schedule to fire. Jobs missed while it was closed do not silently pile up.

## How to ask for it
"@<job> — change this to weekdays only", or ask it to show you the last few runs.

## What it can touch
Whatever its own instructions do, unattended. That is the part worth reading here BEFORE it next fires.

## What will ask first
Nothing — that is the nature of unattended work, and the reason to read its scope now rather than later.

## Where it stops
It cannot ask you a question mid-run. A job that needs a decision records that it needed one.

## Examples
- \`@cron\` + "what did this do yesterday?"
- \`@cron\` + "pause this until I say otherwise".

## Backing out
Disable or delete the job — reading it here changes nothing by itself.
`,
    module: `
## What it is
A capability of Alma itself — themes, remote hosts, projects, settings pages. Attaching one points the conversation at that part of the app.

## When to reach for it
When you want to *change Alma* rather than work in a project: switch a theme, test whether your hosts are reachable, find the setting you half-remember.

## Before you use it
Nothing. Modules are built in, and reading one here costs nothing — including before any model is connected.

## How to ask for it
Plain language: "switch to a dark theme", "are my hosts up?". The commands listed below are what Alma actually runs; you never have to type them.

## What it can touch
Alma's own settings and state — not your files. The listed commands are the whole surface.

## What will ask first
Anything that changes a setting you would notice. Listing and testing do not ask.

## Where it stops
A module cannot reach into a project or into your data; it configures Alma.

## Examples
- \`@module\` + "pick one at random" — for the ones that support it.
- \`@module\` + "what can this do?" — the actions are right here.

## Backing out
Settings changes are visible in the settings page and reversible there.
`,
    host: `
## What it is
A remote machine reachable over SSH, backing a remote project.

## When to reach for it
When work belongs on another machine — its files, its shell, its network — rather than this one.

## Before you use it
Key-based SSH that already works from your terminal. Alma uses the system ssh, so if the terminal cannot get in, neither can Alma.

## How to ask for it
"@<host> — is it up?", or attach it and describe work to run there.

## What it can touch
That machine, as the user you log in as. This is a real machine: the same care applies as in your own terminal.

## What will ask first
Commands run there ask exactly as they do locally.

## Where it stops
Alma does not install anything to make a host work, and it will not silently fall back to running locally when a host is unreachable — it says so.

## Examples
- \`@host\` + "test connectivity".
- \`@host\` + "what is using the disk?"

## Backing out
Nothing runs until you send. Hosts themselves are managed in settings.
`,
    provider: `
## What it is
A model provider — an API key or a subscription that makes some models available.

## When to reach for it
When something is failing at the provider level: a key that expired, a base URL that changed, models that stopped appearing.

## Before you use it
Nothing to read it. Using its models needs valid credentials.

## How to ask for it
"@<provider> — why are its models missing?" Alma can list what it exposes and what it refused.

## What it can touch
Its own configuration. Keys are stored locally and are not shown back to you in full.

## What will ask first
Anything that changes credentials or endpoints.

## Where it stops
Alma cannot create an account, buy quota, or fix a provider outage — those it reports rather than works around.

## Examples
- \`@provider\` + "list the models it offers".
- \`@provider\` + "test whether the key still works".

## Backing out
Provider settings are edited in one place and can be reverted there.
`,
    memory: `
## What it is
Something Alma wrote down to carry across conversations — a card in Alma's memory store (\`alma memory add\`, or extracted automatically). Not to be confused with a Markdown file that happens to live under a \`memory/\` folder: that is a plain file and is attached as \`@file\`.

## When to reach for it
When you want to check what is remembered about a topic, correct it, or drop it.

## Before you use it
Nothing.

## How to ask for it
"@<memory> — this is out of date now", or attach it and say what changed.

## What it can touch
Its own file. A memory is a note, not an instruction: it informs Alma, it does not command it.

## What will ask first
Rewrites and deletions are visible actions and are reported.

## Where it stops
A memory does not update itself when the world changes — that is why reading and correcting one is a normal thing to do.

## Examples
- \`@memory\` + "delete this, it was a one-off".
- \`@memory\` + "the path moved, fix it".

## Backing out
Memories are plain files; a correction is another edit.
`,
    mission: `
## What it is
A standing instruction for a thread — what this conversation is for.

## When to reach for it
When the conversation keeps drifting, or when you want the same framing to hold across many turns without repeating it.

## Before you use it
Nothing.

## How to ask for it
Attach it and say what should change, or ask what the current mission actually says.

## What it can touch
The conversation's framing. It does not grant permissions or run anything.

## What will ask first
Nothing — it is text that shapes answers.

## Where it stops
A mission cannot force a model to do what it cannot do, and it does not survive into other threads.

## Examples
- \`@mission\` + "narrow this to the API only".

## Backing out
Clear or rewrite it; nothing else is affected.
`,
    task: `
## What it is
A background job Alma started — usually an agent working while you carry on.

## When to reach for it
To see where something got to, read its output, or stop it.

## Before you use it
Nothing.

## How to ask for it
"@<task> — what did it find?" or "stop this".

## What it can touch
Whatever the task itself was allowed to touch. Reading it changes nothing.

## What will ask first
Stopping is immediate; partial output is kept rather than discarded.

## Where it stops
A finished task cannot be resumed — it can be run again, which is a new task.

## Examples
- \`@task\` + "summarise what it found".
- \`@task\` + "stop it, I have what I need".

## Backing out
Stopping leaves everything it had already produced.
`,
    plan: `
## What it is
A plan: a task graph Alma keeps in files, with acceptance criteria per task.

## When to reach for it
When work is bigger than one turn and you want the state to outlive the conversation.

## Before you use it
The plan lives in the workspace. A thread with no workspace has nowhere to keep one.

## How to ask for it
"@<plan> — what is blocked?", or attach it and describe the next piece of work.

## What it can touch
The plan files, and whatever executing a task does. Reading it changes nothing.

## What will ask first
Anything a task itself does that is gated. Marking a task done is evidence-based, not a courtesy.

## Where it stops
A plan does not do the work; it records what the work is and whether it passed.

## Examples
- \`@plan\` + "show me what is ready to start".
- \`@plan\` + "add a task for the migration script".

## Backing out
Remove the \`@\`. The plan on disk is unchanged unless you asked for a change.
`,
};

/** The tutorial for a functional kind, or null for a content object. */
export function kindTutorial(kind: ReferenceKind): string | null {
    return TUTORIALS[kind]?.trim() ?? null;
}

/** Whether this kind is functional (has a tutorial) rather than content. */
export function isFunctionalKind(kind: ReferenceKind): boolean {
    return kindTutorial(kind) !== null;
}
