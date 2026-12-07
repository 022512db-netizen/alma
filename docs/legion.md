# Legion — standing squads of agents

A **legion** is the person's standing roster of agents. Each **unit** has a
callsign (Alpha, Bravo …), a role, an agent (Alma, Claude Code, Codex, pi,
agy), an optional model and computer, and a record: operations fought, won,
and sent back. A **squad** is a set of units bound to one project, with:

- a **formation**: how its members work together;
- standing **orders**: budget, time limit, worktrees, never push to `main`;
- **objectives**: the test commands that decide whether an operation is won.

An **operation** is a squad sent on a task. Its commander is a Lead
conversation (docs/lead.md). The commander starts every other member with
`alma lead spawn`, using exactly that unit's agent, model and computer.

Code:

- `electron/legion/core.ts`: the pure rules, which are ranks, the scaffold
  plan, the brief and debrief scoring.
- `electron/legion/legion.ts`: the service, which also handles storage,
  deploy and debrief.
- `electron/legion/routes.ts`: the routes.
- `electron/skills/bundled/legion/SKILL.md`: the managed `legion` skill.
- `bin/alma legion`: the CLI.
- `desktop-native/internal/app/lg_page.go`: the desktop page on
  `/agents/legion`.

The data lives in `<userData>/legion/legion.json`, a single JSON file.

## Roles

| id | en | zh |
| --- | --- | --- |
| `cmd` | Commander | 指挥官 |
| `eng` | Engineer | 工兵 |
| `rev` | Reviewer | 审查官 |
| `sco` | Scout | 斥候 |

## Ranks

Level *i* needs `RANK_WINS[i]` won operations: 0, 1, 3, 6, 10, 15, 22 or 30.
The levels run Recruit, Corporal, Sergeant, Second Lieutenant, Lieutenant,
Captain, Major and Colonel. From Lieutenant up, a unit also needs a win rate
of at least 80%. When a squad is staffed, veterans of the role come first,
best rank first; recruits fill the rest.

## Formations

| id | play |
| --- | --- |
| `relay` | One engineer at a time; each starts when the previous one has finished and been checked. |
| `pincer` | The task is split by area and every engineer starts at once; the reviewer checks the whole at the end. |
| `race` | Every engineer gets the same task in its own worktree; the reviewer keeps the best attempt. |
| `cover` | The engineer does one step, then the reviewer checks it, then the next step. |

## The scaffold (one click)

`POST /api/legion/scaffold {projectId|cwd, template}`, or
`alma legion init [--template …]`, reads the project and makes its squad:

- **Areas**: its packages and top-level dirs, with their test commands and
  how many files changed in the last 30 days.
- **Agents**: the coding agents that are installed (Alma when there are none).
- **Computers**: the computers it can use.

| template | formation | slots |
| --- | --- | --- |
| `standard` | pincer | commander (Alma), scout, one engineer per busiest area (at most 3), reviewer |
| `light` | cover | commander, one engineer on the whole project, reviewer |
| `assault` | race | commander, three engineers on the same task, reviewer who picks the best |

The reviewer uses a different agent from the first engineer so that it
cross-checks the work. The objectives are every area's test command.

A squad keeps `scaffold` (template, recruits, scan) while it is fresh. In that
state it can be re-templated (scaffold with `squad`) or undone
(`POST /api/legion/undo`), which removes the squad and the recruits it brought.
Editing it by hand, or deploying it, makes it a normal squad; after that a
scaffold call answers 409.

## Operations

- `POST /api/legion/deploy {squad, task}` starts an operation. It opens a new
  Alma commander chat whose first message is the brief: the members and how to
  start each one, the formation's play, the orders and the objectives. It
  answers `{op, lead, threadId}`. Only one operation per squad can be active,
  so a second deploy answers 409.
- `POST /api/legion/debrief {op, signoff?, end?}` runs the objectives in
  their directories.
  - If all pass, or a squad with no objectives is signed off, the operation
    is **won**. Every member's record is updated and an MVP is named.
    Promotions are reported.
  - If any fail, the operation stays active and the failures are reported.
  - `end` closes it as **lost**.
  - Reworks (`--rework CALLSIGN`) count against that unit's record.
- Every change broadcasts `legion_changed` on `/ws/threads`, and clients
  refetch.

Objectives must stay inside the project: `dir` is relative and may not
contain `..`.

## Desktop

The page lives on `/agents/legion`. It is reached from:

- **Legion** in the herdr sidebar, under Boards. It shows how many squads are
  in an operation.
- **Legion** in the Alma pen's right-click menu.
- **Legion** in the command palette.

What the page shows:

- **With no squads:** the project, which defaults to the one the person was
  in, with Assemble (the standard scaffold) and Start blank.
- **With a squad:**
  - The header: the squad switcher (with New squad), the formation, Deploy,
    and a More menu with Refresh and Delete.
  - A fresh scaffold's bar: what it was assembled from, a
    Standard/Light/Assault segmented control and Undo.
  - The active operation: Open commander, End, and Debrief (or Sign off when
    the squad has no objectives).
  - The members as cards, then the objectives, the orders and the roster.

A server without `/api/legion` (an older Alma) hides the entry.
