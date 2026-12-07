/**
 * Legion (docs/legion.md): the rules that need no I/O — ranks, callsigns,
 * the scaffold that turns a scanned project into a default squad, and the
 * texts a commander is handed. legion.ts holds the files, git and the lead.
 */

export type Role = 'cmd' | 'eng' | 'rev' | 'sco';
export type Agent = 'alma' | 'claude' | 'codex' | 'pi' | 'agy';
export type Formation = 'relay' | 'pincer' | 'race' | 'cover';
export type Template = 'standard' | 'light' | 'assault';

export const ROLES: Role[] = ['cmd', 'eng', 'rev', 'sco'];
export const AGENTS: Agent[] = ['alma', 'claude', 'codex', 'pi', 'agy'];
export const CODING_AGENTS: Agent[] = ['claude', 'codex', 'pi', 'agy'];
export const FORMATIONS: Formation[] = ['relay', 'pincer', 'race', 'cover'];
export const TEMPLATES: Template[] = ['standard', 'light', 'assault'];
export const AGENT_LABELS: Record<Agent, string> = { alma: 'Alma', claude: 'Claude Code', codex: 'Codex', pi: 'pi', agy: 'agy' };
export const ROLE_LABELS: Record<Role, string> = { cmd: 'commander', eng: 'engineer', rev: 'reviewer', sco: 'scout' };
export const FORMATION_OF: Record<Template, Formation> = { standard: 'pincer', light: 'cover', assault: 'race' };

export const CALLSIGNS = [
    'alpha', 'bravo', 'charlie', 'delta', 'echo', 'foxtrot', 'golf', 'hotel', 'india', 'juliett', 'kilo', 'lima', 'mike',
    'november', 'oscar', 'papa', 'quebec', 'romeo', 'sierra', 'tango', 'uniform', 'victor', 'whiskey', 'xray', 'yankee', 'zulu',
];

export const isRole = (v: unknown): v is Role => typeof v === 'string' && (ROLES as string[]).includes(v);
export const isAgent = (v: unknown): v is Agent => typeof v === 'string' && (AGENTS as string[]).includes(v);
export const isFormation = (v: unknown): v is Formation => typeof v === 'string' && (FORMATIONS as string[]).includes(v);
export const isTemplate = (v: unknown): v is Template => typeof v === 'string' && (TEMPLATES as string[]).includes(v);

export interface Stats {
    /** Operations it fought to the end. */
    ops: number;
    /** Of them, won: every objective green. */
    wins: number;
    /** Times its work was sent back. */
    reworks: number;
    /** Minutes in operations, summed. */
    minutes: number;
}

export interface Unit {
    id: string;
    /** Lowercase NATO word (or a name the user gave). */
    callsign: string;
    role: Role;
    agent: Agent;
    model?: string;
    /** A computer id from `alma herdr computers`; unset is this computer. */
    computer?: { id: string; label: string };
    /** Standing notes it carries into every operation (its perks). */
    notes: string[];
    stats: Stats;
    createdAt: number;
}

export interface Objective {
    /** A shell command; it passes when it exits 0. */
    cmd: string;
    /** Folder relative to the squad's, where it runs ('' = the squad's own). */
    dir: string;
}

export interface Orders {
    /** Dollars, told to the commander. */
    budget: number;
    /** Minutes. */
    timeLimit: number;
    /** The commander asks the user only for permissions and decisions. */
    askOnlyForPermissions: boolean;
    /** Each engineer works in a git worktree of its own. */
    worktrees: boolean;
    /** Nobody pushes to main. */
    noPushMain: boolean;
}

export interface Slot {
    unitId: string;
    /** What this unit owns in this squad: a folder, or a note like "same task · A". */
    area?: string;
    /** Why the scaffold picked it, for the squad card. */
    why?: string;
}

export interface Squad {
    id: string;
    name: string;
    cwd: string;
    projectId?: string | null;
    formation: Formation;
    slots: Slot[];
    orders: Orders;
    objectives: Objective[];
    /** Set while the squad is a fresh scaffold that can still be undone or re-templated. */
    scaffold?: { template: Template; recruits: string[]; scan: ScanSummary };
    createdAt: number;
    updatedAt: number;
}

export type OpState = 'active' | 'won' | 'lost';

export interface ObjectiveRun {
    cmd: string;
    dir: string;
    ok: boolean;
    code: number | null;
    ms: number;
    /** The output's tail. */
    tail: string;
}

export interface Op {
    id: string;
    squadId: string;
    task: string;
    /** The commanding conversation: `alma:<thread>` or `herdr:<pane>`. */
    lead: string;
    state: OpState;
    startedAt: number;
    endedAt?: number;
    /** Each debrief's objective runs, oldest first. */
    debriefs: { at: number; runs: ObjectiveRun[] }[];
    /** Per callsign: reworks recorded in this op. */
    reworks: Record<string, number>;
    /** Units promoted when it ended: callsign → new level. */
    promotions?: Record<string, number>;
    mvp?: string;
    summary?: string;
}

export const DEFAULT_ORDERS: Orders = { budget: 5, timeLimit: 60, askOnlyForPermissions: true, worktrees: true, noPushMain: true };

export const emptyStats = (): Stats => ({ ops: 0, wins: 0, reworks: 0, minutes: 0 });

// ── Ranks ────────────────────────────────────────────────────────────

/** Recruit … Colonel. Level i needs RANK_WINS[i] won operations. */
export const RANK_WINS = [0, 1, 3, 6, 10, 15, 22, 30];
export const RANK_NAMES = ['Recruit', 'Corporal', 'Sergeant', 'Second Lieutenant', 'Lieutenant', 'Captain', 'Major', 'Colonel'];
/** From Lieutenant up a unit also needs this success rate. */
export const RANK_RATE = 0.8;

export function rankOf(s: Stats): number {
    let lvl = 0;
    for (let i = 1; i < RANK_WINS.length; i++) {
        if (s.wins < RANK_WINS[i]) break;
        if (i >= 4 && rate(s) < RANK_RATE) break;
        lvl = i;
    }
    return lvl;
}

/** Wins over operations, 0 before the first. */
export const rate = (s: Stats) => (s.ops ? s.wins / s.ops : 0);

// ── Callsigns ────────────────────────────────────────────────────────

/** The first NATO word no unit has, then alpha-2, bravo-2 … */
export function nextCallsign(taken: Iterable<string>): string {
    const used = new Set([...taken].map(t => t.toLowerCase()));
    for (let round = 1; ; round++) {
        for (const w of CALLSIGNS) {
            const c = round === 1 ? w : `${w}-${round}`;
            if (!used.has(c)) return c;
        }
    }
}

export const CALLSIGN_RE = /^[a-z][a-z0-9-]{0,23}$/;

export const titleCase = (s: string) => s.replace(/(^|-)([a-z])/g, (_, a: string, b: string) => a + b.toUpperCase());

// ── Scanning a project ───────────────────────────────────────────────

export type RegionKind = 'go' | 'node' | 'rust' | 'python' | 'xcode' | 'gradle' | 'make' | 'dir';

export interface Region {
    /** Relative to the project ('' = its root). */
    dir: string;
    kind: RegionKind;
    /** The command that tests it, when there is one. */
    test?: string;
    /** Files changed under it in the last 30 days. */
    churn: number;
}

export interface ScanSummary {
    name: string;
    regions: number;
    agents: Agent[];
    computers: number;
    objectives: number;
}

/** What legion.ts finds in a folder, the scaffold's input. */
export interface Scan {
    name: string;
    regions: Region[];
    /** Coding agents installed here. */
    agents: Agent[];
    computers: { id: string; label: string; state: string }[];
}

/** One manifest in a folder (files = the names in it) as a region kind and its test command. */
export function regionOf(files: Set<string>, pkg?: { scripts?: Record<string, string>; devDependencies?: Record<string, string>; dependencies?: Record<string, string> } | null): { kind: RegionKind; test?: string } | null {
    if (files.has('go.mod')) return { kind: 'go', test: 'go test ./...' };
    if (files.has('Cargo.toml')) return { kind: 'rust', test: 'cargo test' };
    if (files.has('gradlew') || files.has('build.gradle') || files.has('build.gradle.kts') || files.has('settings.gradle.kts'))
        return { kind: 'gradle', test: files.has('gradlew') ? './gradlew test' : 'gradle test' };
    if (files.has('project.yml') || [...files].some(f => f.endsWith('.xcodeproj') || f.endsWith('.xcworkspace')) || files.has('Package.swift'))
        return { kind: 'xcode', ...(files.has('Package.swift') ? { test: 'swift test' } : {}) };
    if (files.has('package.json')) {
        const pm = files.has('pnpm-lock.yaml') ? 'pnpm' : files.has('bun.lock') || files.has('bun.lockb') ? 'bun' : files.has('yarn.lock') ? 'yarn' : 'npm';
        const script = pkg?.scripts?.test;
        const real = script && !/no test specified/.test(script);
        const vitest = !!(pkg?.devDependencies?.vitest ?? pkg?.dependencies?.vitest);
        const test = real ? `${pm} test` : vitest ? `${pm === 'npm' ? 'npx' : `${pm} exec`} vitest run` : undefined;
        return { kind: 'node', ...(test ? { test } : {}) };
    }
    if (files.has('pyproject.toml') || files.has('setup.py')) return { kind: 'python', test: 'pytest' };
    if (files.has('Makefile')) return { kind: 'make' };
    return null;
}

/** Folders a scan never treats as a region. */
export const SKIP_DIRS = new Set(['node_modules', 'vendor', 'third_party', 'dist', 'build', 'out', 'target', 'Pods', 'DerivedData', 'coverage', 'tmp', 'docs', 'website', 'scripts', 'assets', 'public', 'bin']);

/** Files changed per top-level folder, from `git log --name-only` output. */
export function churnByDir(gitLog: string): Map<string, number> {
    const out = new Map<string, number>();
    for (const line of gitLog.split('\n')) {
        const f = line.trim();
        if (!f) continue;
        const slash = f.indexOf('/');
        const top = slash > 0 ? f.slice(0, slash) : '';
        out.set(top, (out.get(top) ?? 0) + 1);
    }
    return out;
}

// ── The scaffold ─────────────────────────────────────────────────────

export interface PlannedSlot {
    role: Role;
    agent: Agent;
    area?: string;
    why: string;
    /** Region kind, for picking a base. */
    kind?: RegionKind;
}

export const MAX_ENGINEERS = 3;

/** Engineers' regions: the busiest ones with something to build, at most MAX_ENGINEERS. */
export function engineerRegions(scan: Scan): Region[] {
    const real = scan.regions.filter(r => r.kind !== 'dir' || r.churn > 0);
    const sub = real.filter(r => r.dir !== '');
    const pool = sub.length >= 2 ? sub : real;
    return [...pool].sort((a, b) => b.churn - a.churn || a.dir.localeCompare(b.dir)).slice(0, MAX_ENGINEERS);
}

/** Coding agents to hand out, most preferred first; Alma when none is installed. */
export function agentPool(scan: Scan): Agent[] {
    const pool = CODING_AGENTS.filter(a => scan.agents.includes(a));
    return pool.length ? pool : ['alma'];
}

const regionWhy = (r: Region) => [r.dir || 'whole project', r.test].filter(Boolean).join(' · ');

/** The slots a template wants, before anyone fills them. */
export function planSlots(scan: Scan, template: Template): PlannedSlot[] {
    const pool = agentPool(scan);
    const eng = engineerRegions(scan);
    const at = (i: number) => pool[i % pool.length];
    const cmd: PlannedSlot = { role: 'cmd', agent: 'alma', why: 'splits the task, briefs the squad' };
    const testCount = scan.regions.filter(r => r.test).length;
    const reviewer = (firstEng: Agent): PlannedSlot => ({
        role: 'rev',
        // A different agent from the engineers' first, to cross-check.
        agent: pool.find(a => a !== firstEng) ?? firstEng,
        why: testCount ? `runs ${testCount === 1 ? 'the objective' : `${testCount} objectives`}, signs off or sends back` : 'reviews every diff, signs off or sends back',
    });
    if (template === 'light') {
        return [cmd, { role: 'eng', agent: at(0), area: '', why: 'whole project' }, reviewer(at(0))];
    }
    if (template === 'assault') {
        const engs: PlannedSlot[] = ['A', 'B', 'C'].map((k, i) => ({ role: 'eng', agent: at(i), area: '', why: `same task · ${k}` }));
        return [cmd, ...engs, { ...reviewer(engs[0].agent), why: 'picks the best of three' }];
    }
    const engs: PlannedSlot[] = (eng.length ? eng : [{ dir: '', kind: 'dir', churn: 0 } as Region]).map((r, i) => ({
        role: 'eng',
        agent: at(i),
        area: r.dir,
        why: regionWhy(r),
        kind: r.kind,
    }));
    const scout: PlannedSlot = { role: 'sco', agent: pool.includes('claude') ? 'claude' : at(0), why: 'reads first, maps the code' };
    return [cmd, scout, ...engs, reviewer(engs[0].agent)];
}

/** Every region's test, as the squad's objectives (root first). */
export function objectivesOf(scan: Scan): Objective[] {
    return scan.regions
        .filter(r => r.test)
        .sort((a, b) => (a.dir === '' ? -1 : b.dir === '' ? 1 : a.dir.localeCompare(b.dir)))
        .map(r => ({ cmd: r.test!, dir: r.dir }));
}

/**
 * Fills planned slots: a veteran of the role not already taken (best rank
 * first, then same agent) or else a fresh recruit. Returns the slots and the
 * recruits to add to the roster.
 */
export function staff(
    plan: PlannedSlot[],
    roster: Unit[],
    mk: (role: Role, agent: Agent, callsign: string) => Unit
): { slots: Slot[]; recruits: Unit[] } {
    const used = new Set<string>();
    const recruits: Unit[] = [];
    const slots: Slot[] = [];
    const taken = () => [...roster, ...recruits].map(u => u.callsign);
    for (const p of plan) {
        const vets = roster
            .filter(u => u.role === p.role && !used.has(u.id))
            .sort((a, b) => Number(b.agent === p.agent) - Number(a.agent === p.agent) || rankOf(b.stats) - rankOf(a.stats) || a.createdAt - b.createdAt);
        let u = vets[0];
        if (!u) {
            u = mk(p.role, p.agent, nextCallsign(taken()));
            recruits.push(u);
        }
        used.add(u.id);
        slots.push({ unitId: u.id, ...(p.area !== undefined ? { area: p.area } : {}), why: p.why });
    }
    return { slots, recruits };
}

/** A name for a scaffolded squad: "<project> squad", numbered when taken. */
export function squadName(project: string, taken: string[]): string {
    const base = `${project || 'new'} squad`;
    if (!taken.includes(base)) return base;
    for (let i = 2; ; i++) if (!taken.includes(`${base} ${i}`)) return `${base} ${i}`;
}

// ── Debrief ──────────────────────────────────────────────────────────

export const passed = (runs: ObjectiveRun[]) => runs.length > 0 && runs.every(r => r.ok);

/** Applies an ended op to its units' stats; returns who went up a rank (callsign → level). */
export function applyOutcome(units: Unit[], op: Op, won: boolean, minutes: number): Record<string, number> {
    const promoted: Record<string, number> = {};
    for (const u of units) {
        const before = rankOf(u.stats);
        u.stats.ops++;
        if (won) u.stats.wins++;
        u.stats.reworks += op.reworks[u.callsign] ?? 0;
        u.stats.minutes += minutes;
        const after = rankOf(u.stats);
        if (after > before) promoted[u.callsign] = after;
    }
    return promoted;
}

/** The engineer with no rework, else the fewest; ties to the first. */
export function mvpOf(units: Unit[], op: Op): string | undefined {
    const engs = units.filter(u => u.role === 'eng');
    if (!engs.length) return undefined;
    return [...engs].sort((a, b) => (op.reworks[a.callsign] ?? 0) - (op.reworks[b.callsign] ?? 0))[0].callsign;
}

// ── What the commander is handed ─────────────────────────────────────

const FORMATION_PLAY: Record<Formation, string> = {
    relay: 'Relay: one engineer at a time. Each starts when the one before has finished and been checked; hand the next one what the last one left.',
    pincer: 'Pincer: split the task by area and start every engineer at once, each on its own area. When they are all done, the reviewer checks the whole.',
    race: 'Race: give every engineer the same task at once, each in its own worktree. When they are done, the reviewer compares the attempts and you keep the best one.',
    cover: 'Cover: the engineer does one step, the reviewer checks it, then the next step. Never two steps unchecked.',
};

export interface CommandUnit {
    unit: Unit;
    slot: Slot;
}

const q = (s: string) => `'${s.replace(/'/g, `'\\''`)}'`;

/** The spawn line the commander runs for one unit. */
export function spawnLine(u: Unit, cwd: string, title: string): string {
    const parts = ['alma lead spawn', `--agent ${u.agent}`];
    if (u.model) parts.push(`--model ${q(u.model)}`);
    if (u.computer) parts.push(`--computer ${q(u.computer.label)}`);
    if (u.agent !== 'alma') parts.push(`--cwd ${q(cwd)}`);
    parts.push(q(title), '--file - <<\'EOF\'');
    return parts.join(' ');
}

export function objectiveLine(o: Objective): string {
    return o.dir ? `(cd ${o.dir} && ${o.cmd})` : o.cmd;
}

/**
 * The commander's orders for one operation: the task, the squad and how to
 * start each member, the formation's play, the standing orders and how the
 * operation is judged.
 */
export function commanderBrief(i: { op: Op; squad: Squad; members: CommandUnit[] }): string {
    const { op, squad } = i;
    const o = squad.orders;
    const others = i.members.filter(m => m.unit.role !== 'cmd');
    const roster = others
        .map(m => {
            const u = m.unit;
            const where = u.computer ? ` on ${u.computer.label}` : '';
            const area = m.slot.area ? `, owns ${m.slot.area}` : m.slot.area === '' && u.role === 'eng' ? ', the whole project' : '';
            const notes = u.notes.length ? `\n    carries: ${u.notes.join(' / ')}` : '';
            return `- ${titleCase(u.callsign)} — ${ROLE_LABELS[u.role]}, ${AGENT_LABELS[u.agent]}${u.model ? ` · ${u.model}` : ''}${where}${area}${notes}`;
        })
        .join('\n');
    const example = others[0]
        ? `${spawnLine(others[0].unit, squad.cwd, `${titleCase(others[0].unit.callsign)}: <its piece>`)}\n<the whole brief>\nEOF`
        : '';
    const rules = [
        o.worktrees ? 'Every engineer works in a git worktree of its own (`git worktree add ../<repo>-<callsign> -b legion/<callsign>`), never in the shared checkout; you land the branches.' : null,
        o.noPushMain ? 'Nobody pushes to main; you merge when the objectives are green.' : null,
        o.askOnlyForPermissions ? 'Ask the user only for permissions and decisions only they can make; decide everything else yourself.' : null,
        `Budget about $${o.budget}; time limit ${o.timeLimit} minutes. Report to the user before going over either.`,
    ].filter(Boolean);
    const objectives = squad.objectives.length
        ? squad.objectives.map(x => `- \`${objectiveLine(x)}\``).join('\n')
        : '- none set: the reviewer signs off instead';
    return `<legion-op id="${op.id}">
You command the squad "${squad.name}" (formation: ${squad.formation}) in ${squad.cwd}.

Task: ${op.task}

Your squad — start each one as a lead thread with exactly its agent, model and computer:
${roster || '- (no members: do the task with lead threads of your own choosing)'}

${example ? `Start a member like this (the brief comes on stdin and is everything it gets):\n\n\`\`\`bash\n${example}\n\`\`\`\n\nTitle each thread "<Callsign>: <its piece>". A scout reads and reports only; it changes nothing.` : ''}

How this squad fights — ${FORMATION_PLAY[squad.formation]}

Standing orders:
${rules.map(r => `- ${r}`).join('\n')}

Objectives — the operation is won only when these pass:
${objectives}

When the work is in, run \`alma legion debrief --op ${op.id}\`. It runs the objectives and prints what failed. Send failing work back to whoever owns it (\`alma lead send #n\`), and record it with \`--rework <callsign>\`; debrief again until it is won. If the task cannot be done, \`alma legion debrief --op ${op.id} --end "<why>"\` ends it as lost. Then tell the user the result in two or three lines.
</legion-op>`;
}

/** What a debrief prints. */
export function debriefText(op: Op, runs: ObjectiveRun[], promoted: Record<string, number>, mvp?: string): string {
    const lines = runs.map(r => `${r.ok ? '✓' : '✗'} ${objectiveLine(r)}${r.ok ? '' : ` (exit ${r.code ?? 'timeout'})`} · ${Math.round(r.ms / 1000)}s`);
    const failed = runs.filter(r => !r.ok);
    const head =
        op.state === 'won'
            ? `Operation ${op.id} won.`
            : op.state === 'lost'
              ? `Operation ${op.id} ended as lost.`
              : runs.length
                ? `Operation ${op.id}: ${failed.length} of ${runs.length} objectives failed.`
                : `Operation ${op.id}: no objectives to run.`;
    const tails = failed.map(r => `--- ${objectiveLine(r)} ---\n${r.tail}`).join('\n\n');
    const promo = Object.entries(promoted).map(([c, l]) => `${titleCase(c)} → ${RANK_NAMES[l]}`);
    return [
        head,
        lines.join('\n'),
        tails,
        mvp && op.state === 'won' ? `MVP: ${titleCase(mvp)}` : '',
        promo.length ? `Promoted: ${promo.join(', ')}` : '',
        op.state === 'active' && failed.length ? 'Send each failure back to its owner, then debrief again.' : '',
    ]
        .filter(Boolean)
        .join('\n\n');
}
