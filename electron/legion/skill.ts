// The `legion` skill for the coding agents in herdr (Claude Code, Codex, pi,
// agy): Alma writes it into each agent's skills folder as `alma-legion`
// (installManagedSkill). Alma's own copy is
// electron/skills/bundled/legion/SKILL.md; legion.test keeps the two bodies
// the same. docs/legion.md has the rest.

import { MARKER } from '../herdr/send-skill';

export const LEGION_SKILL_NAME = 'alma-legion';

export const LEGION_SKILL_BODY = `# Legion

A **legion** is the user's standing roster of agents. Each **unit** has a
callsign (Alpha, Bravo …), a role (commander, engineer, reviewer, scout), an
agent and model, and a record: operations fought, won, sent back. Wins earn
ranks, so the units that deliver get picked first. A **squad** is a set of
units bound to one project, with a **formation** (how they fight), standing
**orders** (budget, time, worktrees, no push to main) and **objectives**:
test commands that decide whether an operation is won.

An **operation** is a squad sent on a task. Its commander is a lead
conversation (the \`lead\` skill): it starts every other member with
\`alma lead spawn\`, using exactly that unit's agent, model and computer.

Everything goes through \`alma legion\` (\`~/.local/bin/alma legion\` if \`alma\`
is not found).

| Command | What it is for |
|---|---|
| \`alma legion init [--template standard\\|light\\|assault] [--cwd DIR]\` | One click: read the project and make a default squad for it (veterans first, recruits for the rest). |
| \`alma legion undo [--squad S]\` | Undo a fresh scaffold: the squad and its recruits go. |
| \`alma legion squads\` / \`alma legion status [--squad S]\` | The squads; one squad, its members and its operation. |
| \`alma legion roster\` | Every unit with its rank and record. |
| \`alma legion deploy [--squad S] "<task>"\` | This conversation commands the squad on the task; prints the orders. |
| \`alma legion debrief [--op ID] [--rework CALLSIGN] [--signoff] [--end "<why>"]\` | Run the objectives. All green ends it as won and updates ranks. |

## Commanding an operation

1. \`alma legion deploy "<task>"\` (in the squad's project; \`--squad\` when there
   are several) and follow the orders it prints: the members, how to start
   each, the formation's play, the standing orders and the objectives.
2. Start each member as a lead thread titled \`<Callsign>: <its piece>\`, with a
   complete brief. Do not do a member's work yourself.
3. When the work is in, \`alma legion debrief\`. Send each failure back to its
   owner with \`alma lead send #n\` and record it (\`--rework bravo\`), then
   debrief again. If the task cannot be done, \`--end "<why>"\`.
4. Tell the user the result in two or three lines: won or lost, who did what,
   the MVP and any promotions.

When the user asks for a legion or a squad and has none for this project,
\`alma legion init\` makes one; show them the squad (\`alma legion status\`)
before deploying it.
`;

export const LEGION_SKILL = `---
name: legion
description: "Legion: the user's standing roster of agents with callsigns and ranks, grouped into squads per project. Use when the user mentions a legion, squad, roster or deploying a squad (/legion), or when a message carries <legion-op>."
allowed-tools:
  - Bash
---
${MARKER}

${LEGION_SKILL_BODY}`;
