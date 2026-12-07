/**
 * Legion (docs/legion.md): a roster of named units that outlive any one
 * conversation, squads of them bound to a project, and operations — a squad
 * deployed on a task. An operation is a lead (electron/lead): the commander
 * is the lead conversation and starts every other member with
 * `alma lead spawn`; legion adds who to start, the orders, the objectives a
 * debrief runs, and the record (ranks) that carries over.
 */
import { spawn as spawnProc, execFile } from 'child_process';
import crypto from 'crypto';
import fs from 'fs';
import path from 'path';
import {
    applyOutcome,
    CALLSIGN_RE,
    churnByDir,
    commanderBrief,
    DEFAULT_ORDERS,
    debriefText,
    emptyStats,
    FORMATION_OF,
    isAgent,
    isFormation,
    isRole,
    isTemplate,
    mvpOf,
    nextCallsign,
    objectivesOf,
    passed,
    planSlots,
    rankOf,
    RANK_NAMES,
    regionOf,
    SKIP_DIRS,
    squadName,
    staff,
    titleCase,
    type Agent,
    type Objective,
    type ObjectiveRun,
    type Op,
    type Orders,
    type Region,
    type Role,
    type Scan,
    type Slot,
    type Squad,
    type Template,
    type Unit,
} from './core';

export class LegionError extends Error {
    constructor(
        readonly status: number,
        message: string
    ) {
        super(message);
    }
}

export interface LegionProject {
    id: string;
    name: string;
    cwd: string;
}

export interface LegionHost {
    /** A local Alma project by id. */
    project(id: string): LegionProject | null;
    /** The local Alma project at this folder, if any. */
    projectAt(cwd: string): LegionProject | null;
    installedAgents(): Promise<string[]>;
    computers(): Promise<{ id: string; label: string; state: string }[]>;
    /** A new Alma chat in a project; its thread id. */
    createThread(title: string, opts: { projectId?: string; model?: string }): string;
    sendAlma(threadId: string, text: string, opts?: { model?: string }): Promise<{ status: number; body: unknown }>;
    /** Opens a herdr chat here with `text`; its pane id. */
    startHerdr?(body: { text: string; agent: string; title: string; cwd: string; args?: string[] }): Promise<string>;
    /** Lead mode on for a conversation (LeadService.startLead). */
    startLead(b: { ref: string; goal: string; title?: string; self?: boolean }): { ref: string; title: string };
    changed?(): void;
}

export interface LegionServiceOptions {
    file: string;
    host: LegionHost;
    now?: () => number;
    /** How long one objective may run. */
    objectiveTimeoutMs?: number;
}

interface Store {
    version: 1;
    units: Unit[];
    squads: Squad[];
    ops: Op[];
}

const OBJECTIVE_TIMEOUT_MS = 15 * 60_000;
const TAIL = 4000;
const MAX_OPS = 200;

const str = (v: unknown) => (typeof v === 'string' && v.trim() ? v.trim() : undefined);
const newId = (p: string) => `${p}_${crypto.randomBytes(5).toString('hex')}`;

export interface UnitView extends Unit {
    rank: number;
    rankName: string;
    /** Squads it serves in. */
    squads: string[];
}

export interface SquadView extends Omit<Squad, 'slots'> {
    slots: (Slot & { unit: UnitView | null; recruit: boolean })[];
    /** Its operation in progress. */
    activeOp: Op | null;
    lastOp: Op | null;
}

export class LegionService {
    private store: Store = { version: 1, units: [], squads: [], ops: [] };

    constructor(private readonly options: LegionServiceOptions) {
        this.load();
    }

    private get host() {
        return this.options.host;
    }
    private now() {
        return this.options.now?.() ?? Date.now();
    }

    // ── Store ────────────────────────────────────────────────────────

    private load(): void {
        try {
            const raw = JSON.parse(fs.readFileSync(this.options.file, 'utf8')) as Partial<Store>;
            if (raw && typeof raw === 'object')
                this.store = {
                    version: 1,
                    units: Array.isArray(raw.units) ? raw.units : [],
                    squads: Array.isArray(raw.squads) ? raw.squads : [],
                    ops: Array.isArray(raw.ops) ? raw.ops : [],
                };
        } catch (err) {
            if ((err as NodeJS.ErrnoException)?.code !== 'ENOENT') console.warn('[legion] load:', err instanceof Error ? err.message : err);
        }
    }

    private save(): void {
        try {
            fs.mkdirSync(path.dirname(this.options.file), { recursive: true });
            const tmp = `${this.options.file}.${process.pid}.tmp`;
            fs.writeFileSync(tmp, JSON.stringify(this.store, null, 1));
            fs.renameSync(tmp, this.options.file);
        } catch (err) {
            console.warn('[legion] save:', err instanceof Error ? err.message : err);
        }
        try {
            this.host.changed?.();
        } catch {
            /* a broadcast is best effort */
        }
    }

    // ── Views ────────────────────────────────────────────────────────

    private unitView(u: Unit): UnitView {
        const rank = rankOf(u.stats);
        return { ...u, rank, rankName: RANK_NAMES[rank], squads: this.store.squads.filter(s => s.slots.some(x => x.unitId === u.id)).map(s => s.id) };
    }

    private squadView(s: Squad): SquadView {
        const ops = this.store.ops.filter(o => o.squadId === s.id);
        const recruits = new Set(s.scaffold?.recruits ?? []);
        return {
            ...s,
            slots: s.slots.map(x => {
                const u = this.unit(x.unitId);
                return { ...x, unit: u ? this.unitView(u) : null, recruit: recruits.has(x.unitId) };
            }),
            activeOp: ops.find(o => o.state === 'active') ?? null,
            lastOp: ops.filter(o => o.state !== 'active').sort((a, b) => (b.endedAt ?? 0) - (a.endedAt ?? 0))[0] ?? null,
        };
    }

    private unit(id: string): Unit | undefined {
        return this.store.units.find(u => u.id === id);
    }

    /** A unit by id or callsign. */
    private findUnit(v: unknown): Unit {
        const k = str(v)?.toLowerCase();
        const u = k ? this.store.units.find(x => x.id === k || x.callsign === k) : undefined;
        if (!u) throw new LegionError(404, `no unit ${k ?? ''}`.trim());
        return u;
    }

    /** A squad by id or name; with none given, the only one, or the one for `cwd`. */
    private findSquad(v: unknown, cwd?: string): Squad {
        const k = str(v);
        const all = this.store.squads;
        let s: Squad | undefined;
        if (k) s = all.find(x => x.id === k) ?? all.find(x => x.name.toLowerCase() === k.toLowerCase());
        else {
            if (cwd) s = all.filter(x => cwd === x.cwd || cwd.startsWith(x.cwd + path.sep)).sort((a, b) => b.cwd.length - a.cwd.length)[0];
            if (!s && all.length === 1) s = all[0];
        }
        if (!s) throw new LegionError(404, k ? `no squad ${k}` : 'which squad? (pass --squad)');
        return s;
    }

    private findOp(v: unknown, lead?: string): Op {
        const k = str(v);
        const o = k
            ? this.store.ops.find(x => x.id === k)
            : lead
              ? this.store.ops.filter(x => x.lead === lead).sort((a, b) => b.startedAt - a.startedAt)[0]
              : undefined;
        if (!o) throw new LegionError(404, k ? `no operation ${k}` : 'which operation? (pass --op)');
        return o;
    }

    roster(): { units: UnitView[] } {
        return { units: this.store.units.map(u => this.unitView(u)).sort((a, b) => b.rank - a.rank || a.createdAt - b.createdAt) };
    }

    squads(q: Record<string, unknown> = {}): { squads: SquadView[] } {
        const cwd = str(q.cwd);
        const projectId = str(q.projectId);
        let list = this.store.squads;
        if (projectId) list = list.filter(s => s.projectId === projectId);
        if (cwd) list = list.filter(s => s.cwd === cwd);
        return { squads: list.map(s => this.squadView(s)) };
    }

    squad(q: Record<string, unknown>): SquadView {
        return this.squadView(this.findSquad(q.squad ?? q.id, str(q.cwd)));
    }

    ops(q: Record<string, unknown> = {}): { ops: Op[] } {
        const squad = str(q.squad);
        const list = squad ? this.store.ops.filter(o => o.squadId === this.findSquad(squad).id) : this.store.ops;
        return { ops: [...list].sort((a, b) => b.startedAt - a.startedAt).slice(0, 50) };
    }

    // ── Scaffold ─────────────────────────────────────────────────────

    /** Where a body points: a project id, or a folder. */
    private where(b: Record<string, unknown>): { cwd: string; projectId: string | null; name: string } {
        const pid = str(b.projectId);
        if (pid) {
            const p = this.host.project(pid);
            if (!p) throw new LegionError(404, 'project not found');
            if (!p.cwd) throw new LegionError(400, 'this project has no folder on this computer');
            return { cwd: p.cwd, projectId: p.id, name: p.name };
        }
        const cwd = str(b.cwd);
        if (!cwd) throw new LegionError(400, 'cwd or projectId required');
        const abs = path.resolve(cwd);
        if (!fs.existsSync(abs) || !fs.statSync(abs).isDirectory()) throw new LegionError(400, `${abs} is not a folder`);
        const p = this.host.projectAt(abs);
        return { cwd: abs, projectId: p?.id ?? null, name: p?.name || path.basename(abs) };
    }

    /** Reads a folder: its regions (root and first level), their tests and how busy each was this month. */
    async scan(cwd: string, name: string): Promise<Scan> {
        const regions: Region[] = [];
        const churn = await gitChurn(cwd);
        const look = (dir: string): Region | null => {
            const abs = path.join(cwd, dir);
            let files: Set<string>;
            try {
                files = new Set(fs.readdirSync(abs));
            } catch {
                return null;
            }
            let pkg = null;
            if (files.has('package.json')) {
                try {
                    pkg = JSON.parse(fs.readFileSync(path.join(abs, 'package.json'), 'utf8'));
                } catch {
                    /* unreadable */
                }
            }
            const r = regionOf(files, pkg);
            return r ? { dir, kind: r.kind, ...(r.test ? { test: r.test } : {}), churn: dir ? (churn.get(dir) ?? 0) : 0 } : null;
        };
        const root = look('');
        if (root) regions.push(root);
        let entries: fs.Dirent[] = [];
        try {
            entries = fs.readdirSync(cwd, { withFileTypes: true });
        } catch {
            /* unreadable */
        }
        for (const e of entries) {
            if (!e.isDirectory() || e.name.startsWith('.') || SKIP_DIRS.has(e.name)) continue;
            const r = look(e.name);
            if (r) regions.push(r);
            else if ((churn.get(e.name) ?? 0) > 0) regions.push({ dir: e.name, kind: 'dir', churn: churn.get(e.name)! });
        }
        if (root && regions.length > 1) root.churn = churn.get('') ?? 0;
        const agents = (await this.host.installedAgents().catch(() => [] as string[])).filter(isAgent) as Agent[];
        const computers = await this.host.computers().catch(() => []);
        return { name, regions, agents, computers };
    }

    private newUnit(role: Role, agent: Agent, callsign: string): Unit {
        return { id: newId('u'), callsign, role, agent, notes: [], stats: emptyStats(), createdAt: this.now() };
    }

    /**
     * One click: reads the project and makes a squad for it — veterans where
     * the roster has them, recruits for the rest. With `squad` it re-templates
     * that fresh scaffold in place (its recruits are replaced).
     */
    async scaffold(b: Record<string, unknown>): Promise<SquadView> {
        const template: Template = isTemplate(b.template) ? b.template : 'standard';
        let squad: Squad | undefined;
        if (str(b.squad)) {
            squad = this.findSquad(b.squad);
            if (!squad.scaffold) throw new LegionError(409, 'this squad has been changed by hand; its template is fixed');
            if (this.activeOp(squad.id)) throw new LegionError(409, 'this squad is in an operation');
        }
        const at = squad ? { cwd: squad.cwd, projectId: squad.projectId ?? null, name: squad.scaffold!.scan.name } : this.where(b);
        const scan = await this.scan(at.cwd, at.name);
        if (squad) this.dropRecruits(squad);
        const plan = planSlots(scan, template);
        const { slots, recruits } = staff(plan, this.store.units, (r, a, c) => this.newUnit(r, a, c));
        this.store.units.push(...recruits);
        const objectives = objectivesOf(scan);
        const summary = { name: scan.name, regions: scan.regions.length, agents: scan.agents, computers: scan.computers.length, objectives: objectives.length };
        const now = this.now();
        if (squad) {
            Object.assign(squad, { formation: FORMATION_OF[template], slots, objectives, scaffold: { template, recruits: recruits.map(u => u.id), scan: summary }, updatedAt: now });
        } else {
            squad = {
                id: newId('sq'),
                name: str(b.name) ?? squadName(scan.name, this.store.squads.map(s => s.name)),
                cwd: at.cwd,
                projectId: at.projectId,
                formation: FORMATION_OF[template],
                slots,
                orders: { ...DEFAULT_ORDERS },
                objectives,
                scaffold: { template, recruits: recruits.map(u => u.id), scan: summary },
                createdAt: now,
                updatedAt: now,
            };
            this.store.squads.push(squad);
        }
        this.save();
        return this.squadView(squad);
    }

    /** Removes a scaffold's recruits that serve nowhere else and never fought. */
    private dropRecruits(s: Squad): void {
        const ids = new Set(s.scaffold?.recruits ?? []);
        this.store.units = this.store.units.filter(
            u => !ids.has(u.id) || u.stats.ops > 0 || this.store.squads.some(o => o.id !== s.id && o.slots.some(x => x.unitId === u.id))
        );
    }

    /** Undo a fresh scaffold: the squad and its recruits go; veterans stay on the roster. */
    undo(b: Record<string, unknown>): { ok: true; removed: string[] } {
        const s = this.findSquad(b.squad);
        if (!s.scaffold) throw new LegionError(409, 'only a fresh scaffold can be undone; use delete');
        if (this.activeOp(s.id)) throw new LegionError(409, 'this squad is in an operation');
        const before = new Set(this.store.units.map(u => u.callsign));
        this.dropRecruits(s);
        this.store.squads = this.store.squads.filter(x => x.id !== s.id);
        this.save();
        const after = new Set(this.store.units.map(u => u.callsign));
        return { ok: true, removed: [...before].filter(c => !after.has(c)) };
    }

    // ── Editing ──────────────────────────────────────────────────────

    private touched(s: Squad): void {
        // Once edited by hand, the squad is the user's: keep its recruits.
        delete s.scaffold;
        s.updatedAt = this.now();
    }

    createSquad(b: Record<string, unknown>): SquadView {
        const at = this.where(b);
        const now = this.now();
        const s: Squad = {
            id: newId('sq'),
            name: str(b.name) ?? squadName(at.name, this.store.squads.map(x => x.name)),
            cwd: at.cwd,
            projectId: at.projectId,
            formation: isFormation(b.formation) ? b.formation : 'relay',
            slots: [],
            orders: { ...DEFAULT_ORDERS },
            objectives: [],
            createdAt: now,
            updatedAt: now,
        };
        this.store.squads.push(s);
        this.save();
        return this.squadView(s);
    }

    updateSquad(b: Record<string, unknown>): SquadView {
        const s = this.findSquad(b.squad);
        if (str(b.name)) s.name = str(b.name)!.slice(0, 80);
        if (isFormation(b.formation)) s.formation = b.formation;
        if (b.orders && typeof b.orders === 'object') s.orders = ordersOf({ ...s.orders, ...(b.orders as object) });
        if (Array.isArray(b.objectives)) s.objectives = objectivesFrom(b.objectives);
        if (Array.isArray(b.slots)) {
            const slots: Slot[] = [];
            for (const x of b.slots as Record<string, unknown>[]) {
                const u = this.findUnit(x?.unitId ?? x?.callsign);
                if (slots.some(y => y.unitId === u.id)) continue;
                slots.push({ unitId: u.id, ...(typeof x.area === 'string' ? { area: x.area.trim() } : {}) });
            }
            s.slots = slots;
        }
        this.touched(s);
        this.save();
        return this.squadView(s);
    }

    deleteSquad(b: Record<string, unknown>): { ok: true } {
        const s = this.findSquad(b.squad);
        if (this.activeOp(s.id)) throw new LegionError(409, 'this squad is in an operation');
        this.store.squads = this.store.squads.filter(x => x.id !== s.id);
        this.save();
        return { ok: true };
    }

    /** A new unit; with `squad`, it joins that squad too. */
    recruit(b: Record<string, unknown>): UnitView {
        const role = isRole(b.role) ? b.role : 'eng';
        const agent = isAgent(b.agent) ? b.agent : role === 'cmd' ? 'alma' : 'claude';
        const taken = this.store.units.map(u => u.callsign);
        let callsign = str(b.callsign)?.toLowerCase() ?? nextCallsign(taken);
        if (!CALLSIGN_RE.test(callsign)) throw new LegionError(400, 'a callsign is lowercase letters, digits and dashes');
        if (taken.includes(callsign)) throw new LegionError(409, `${titleCase(callsign)} is already on the roster`);
        const u = this.newUnit(role, agent, callsign);
        if (str(b.model)) u.model = str(b.model);
        this.store.units.push(u);
        if (str(b.squad)) {
            const s = this.findSquad(b.squad);
            s.slots.push({ unitId: u.id, ...(typeof b.area === 'string' ? { area: b.area.trim() } : {}) });
            this.touched(s);
        }
        this.save();
        return this.unitView(u);
    }

    updateUnit(b: Record<string, unknown>): UnitView {
        const u = this.findUnit(b.unit);
        if (isRole(b.role)) u.role = b.role;
        if (isAgent(b.agent)) u.agent = b.agent;
        if (b.model !== undefined) {
            if (str(b.model)) u.model = str(b.model);
            else delete u.model;
        }
        if (b.computer !== undefined) {
            const c = b.computer as { id?: unknown; label?: unknown } | null;
            if (c && typeof c.id === 'string' && typeof c.label === 'string') u.computer = { id: c.id, label: c.label };
            else delete u.computer;
        }
        if (Array.isArray(b.notes)) u.notes = (b.notes as unknown[]).map(str).filter((x): x is string => !!x).slice(0, 12);
        if (str(b.callsign)) {
            const c = str(b.callsign)!.toLowerCase();
            if (!CALLSIGN_RE.test(c)) throw new LegionError(400, 'a callsign is lowercase letters, digits and dashes');
            if (this.store.units.some(x => x.id !== u.id && x.callsign === c)) throw new LegionError(409, `${titleCase(c)} is already on the roster`);
            u.callsign = c;
        }
        for (const s of this.store.squads) if (s.slots.some(x => x.unitId === u.id) && s.scaffold) this.touched(s);
        this.save();
        return this.unitView(u);
    }

    /** Off the roster and out of every squad. */
    dismiss(b: Record<string, unknown>): { ok: true } {
        const u = this.findUnit(b.unit);
        for (const s of this.store.squads) {
            if (!s.slots.some(x => x.unitId === u.id)) continue;
            if (this.activeOp(s.id)) throw new LegionError(409, `${titleCase(u.callsign)} is in an operation`);
            s.slots = s.slots.filter(x => x.unitId !== u.id);
            this.touched(s);
        }
        this.store.units = this.store.units.filter(x => x.id !== u.id);
        this.save();
        return { ok: true };
    }

    // ── Operations ───────────────────────────────────────────────────

    private activeOp(squadId: string): Op | undefined {
        return this.store.ops.find(o => o.squadId === squadId && o.state === 'active');
    }

    private members(s: Squad) {
        return s.slots.flatMap(slot => {
            const unit = this.unit(slot.unitId);
            return unit ? [{ unit, slot }] : [];
        });
    }

    /**
     * Sends a squad on a task. With `lead` (a conversation's ref, from the
     * CLI) that conversation commands and gets the brief back to read; without
     * it a new chat is opened in the project for the commander and handed the
     * brief as its first message.
     */
    async deploy(b: Record<string, unknown>): Promise<{ op: Op; lead: string; brief: string; threadId?: string }> {
        const s = this.findSquad(b.squad, str(b.cwd));
        const task = str(b.task);
        if (!task) throw new LegionError(400, 'task required');
        const running = this.activeOp(s.id);
        if (running) throw new LegionError(409, `${s.name} is already in operation ${running.id}; debrief or end it first`);
        const members = this.members(s);
        const cmd = members.find(m => m.unit.role === 'cmd')?.unit;
        const op: Op = { id: newId('op'), squadId: s.id, task: task.slice(0, 4000), lead: '', state: 'active', startedAt: this.now(), debriefs: [], reworks: {} };
        const brief = commanderBrief({ op, squad: s, members });
        const title = `${s.name}: ${task.split('\n')[0].slice(0, 60)}`;
        let lead = str(b.lead);
        let threadId: string | undefined;
        if (lead) {
            this.host.startLead({ ref: lead, goal: task, self: b.self === true });
        } else if (!cmd || cmd.agent === 'alma') {
            threadId = this.host.createThread(title, { ...(s.projectId ? { projectId: s.projectId } : {}), ...(cmd?.model ? { model: cmd.model } : {}) });
            lead = `alma:${threadId}`;
            this.host.startLead({ ref: lead, goal: task, title });
        } else {
            if (!this.host.startHerdr) throw new LegionError(503, 'herdr is not available on this computer');
            const pane = await this.host.startHerdr({ text: brief, agent: cmd.agent, title, cwd: s.cwd, ...(cmd.model ? { args: ['--model', cmd.model] } : {}) });
            lead = `herdr:${pane}`;
            this.host.startLead({ ref: lead, goal: task, title });
        }
        op.lead = lead;
        this.store.ops.push(op);
        if (this.store.ops.length > MAX_OPS) this.store.ops = this.store.ops.filter(o => o.state === 'active').concat(this.store.ops.filter(o => o.state !== 'active').slice(-MAX_OPS));
        this.save();
        if (threadId) {
            const r = await this.host.sendAlma(threadId, brief, cmd?.model ? { model: cmd.model } : undefined);
            if (r.status >= 400) {
                const msg = (r.body as { error?: string })?.error ?? `HTTP ${r.status}`;
                throw new LegionError(r.status, `the commander's chat was made (${lead}) but did not start: ${msg}`);
            }
        }
        return { op, lead, brief, ...(threadId ? { threadId } : {}) };
    }

    /**
     * Runs the operation's objectives. All green → won (stats, ranks, MVP);
     * `end` ends it as lost; otherwise it stays active and the failures come
     * back. `rework` (callsigns) records work sent back.
     */
    async debrief(b: Record<string, unknown>): Promise<{ op: Op; runs: ObjectiveRun[]; text: string }> {
        const op = this.findOp(b.op, str(b.lead));
        if (op.state !== 'active') throw new LegionError(409, `operation ${op.id} has ended (${op.state})`);
        const s = this.store.squads.find(x => x.id === op.squadId);
        const rework = (Array.isArray(b.rework) ? b.rework : str(b.rework) ? [b.rework] : []).map(x => String(x).toLowerCase());
        for (const c of rework) op.reworks[c] = (op.reworks[c] ?? 0) + 1;
        const endWhy = typeof b.end === 'string' ? b.end.trim() || 'ended' : b.end === true ? 'ended' : null;
        let runs: ObjectiveRun[] = [];
        if (!endWhy && s) {
            runs = [];
            for (const o of s.objectives) runs.push(await this.runObjective(s.cwd, o));
            op.debriefs.push({ at: this.now(), runs });
        }
        const won = !endWhy && (s ? (s.objectives.length ? passed(runs) : b.signoff === true) : false);
        let promoted: Record<string, number> = {};
        if (won || endWhy) {
            op.state = won ? 'won' : 'lost';
            op.endedAt = this.now();
            if (endWhy) op.summary = endWhy.slice(0, 2000);
            const units = s ? this.members(s).map(m => m.unit) : [];
            promoted = applyOutcome(units, op, won, Math.round((op.endedAt - op.startedAt) / 60_000));
            op.promotions = promoted;
            if (won) op.mvp = mvpOf(units, op);
        }
        this.save();
        let text = debriefText(op, runs, promoted, op.mvp);
        if (!endWhy && s && !s.objectives.length && !won) text += '\n\nThis squad has no objectives: debrief with --signoff once the reviewer has signed off.';
        return { op, runs, text };
    }

    private runObjective(cwd: string, o: Objective): Promise<ObjectiveRun> {
        const dir = path.resolve(cwd, o.dir || '.');
        const started = Date.now();
        return new Promise(resolve => {
            let out = '';
            const keep = (d: Buffer) => {
                out = (out + d.toString()).slice(-TAIL * 2);
            };
            const isWin = process.platform === 'win32';
            const child = spawnProc(isWin ? 'cmd.exe' : process.env.SHELL || '/bin/sh', isWin ? ['/d', '/s', '/c', o.cmd] : ['-lc', o.cmd], {
                cwd: dir,
                env: { ...process.env, CI: '1' },
                stdio: ['ignore', 'pipe', 'pipe'],
                ...(isWin ? {} : { detached: true }),
            });
            child.stdout?.on('data', keep);
            child.stderr?.on('data', keep);
            let timedOut = false;
            const timer = setTimeout(() => {
                timedOut = true;
                try {
                    if (!isWin && child.pid) process.kill(-child.pid, 'SIGKILL');
                    else child.kill('SIGKILL');
                } catch {
                    /* gone */
                }
            }, this.options.objectiveTimeoutMs ?? OBJECTIVE_TIMEOUT_MS);
            const done = (code: number | null) => {
                clearTimeout(timer);
                resolve({ cmd: o.cmd, dir: o.dir, ok: code === 0 && !timedOut, code: timedOut ? null : code, ms: Date.now() - started, tail: out.slice(-TAIL).trim() });
            };
            child.on('error', err => {
                out += `\n${err.message}`;
                done(127);
            });
            child.on('close', code => done(code));
        });
    }
}

function ordersOf(o: Record<string, unknown>): Orders {
    const num = (v: unknown, d: number, max: number) => (typeof v === 'number' && Number.isFinite(v) && v > 0 ? Math.min(v, max) : d);
    const bool = (v: unknown, d: boolean) => (typeof v === 'boolean' ? v : d);
    return {
        budget: num(o.budget, DEFAULT_ORDERS.budget, 10_000),
        timeLimit: Math.round(num(o.timeLimit, DEFAULT_ORDERS.timeLimit, 7 * 24 * 60)),
        askOnlyForPermissions: bool(o.askOnlyForPermissions, DEFAULT_ORDERS.askOnlyForPermissions),
        worktrees: bool(o.worktrees, DEFAULT_ORDERS.worktrees),
        noPushMain: bool(o.noPushMain, DEFAULT_ORDERS.noPushMain),
    };
}

function objectivesFrom(list: unknown[]): Objective[] {
    const out: Objective[] = [];
    for (const x of list) {
        const o = typeof x === 'string' ? { cmd: x, dir: '' } : (x as Record<string, unknown>);
        const cmd = str(o?.cmd);
        if (!cmd) continue;
        const dir = (str(o.dir) ?? '').replace(/^\.(\/|$)/, '');
        if (dir.split(/[\\/]/).includes('..') || path.isAbsolute(dir)) throw new LegionError(400, `an objective's folder stays inside the project: ${dir}`);
        out.push({ cmd: cmd.slice(0, 500), dir });
    }
    return out.slice(0, 12);
}

/** Files changed per top-level folder in the last 30 days; empty outside git. */
function gitChurn(cwd: string): Promise<Map<string, number>> {
    return new Promise(resolve => {
        execFile(
            'git',
            ['log', '--since=30.days', '--name-only', '--pretty=format:', '--no-renames', '-n', '2000'],
            { cwd, maxBuffer: 16 * 1024 * 1024, timeout: 10_000 },
            (err, stdout) => resolve(err ? new Map() : churnByDir(String(stdout)))
        );
    });
}
