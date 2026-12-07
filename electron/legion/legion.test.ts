import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import {
    applyOutcome,
    churnByDir,
    commanderBrief,
    emptyStats,
    nextCallsign,
    planSlots,
    rankOf,
    regionOf,
    staff,
    type Op,
    type Scan,
    type Unit,
} from './core';
import { LegionService, type LegionHost } from './legion';
import { LEGION_SKILL_BODY } from './skill';

const unit = (over: Partial<Unit>): Unit => ({
    id: over.callsign ?? 'u',
    callsign: 'alpha',
    role: 'eng',
    agent: 'claude',
    notes: [],
    stats: emptyStats(),
    createdAt: 0,
    ...over,
});

describe('legion core', () => {
    it('ranks by wins, and from Lieutenant up by success rate too', () => {
        expect(rankOf({ ops: 0, wins: 0, reworks: 0, minutes: 0 })).toBe(0);
        expect(rankOf({ ops: 1, wins: 1, reworks: 0, minutes: 0 })).toBe(1);
        expect(rankOf({ ops: 6, wins: 6, reworks: 0, minutes: 0 })).toBe(3);
        expect(rankOf({ ops: 10, wins: 10, reworks: 0, minutes: 0 })).toBe(4);
        // 10 wins of 20: stuck at Second Lieutenant.
        expect(rankOf({ ops: 20, wins: 10, reworks: 0, minutes: 0 })).toBe(3);
        expect(rankOf({ ops: 30, wins: 30, reworks: 0, minutes: 0 })).toBe(7);
    });

    it('hands out the first free NATO callsign, then numbered ones', () => {
        expect(nextCallsign([])).toBe('alpha');
        expect(nextCallsign(['alpha', 'Bravo'])).toBe('charlie');
        const all = ['alpha', 'bravo', 'charlie', 'delta', 'echo', 'foxtrot', 'golf', 'hotel', 'india', 'juliett', 'kilo', 'lima', 'mike'];
        const more = ['november', 'oscar', 'papa', 'quebec', 'romeo', 'sierra', 'tango', 'uniform', 'victor', 'whiskey', 'xray', 'yankee', 'zulu'];
        expect(nextCallsign([...all, ...more])).toBe('alpha-2');
    });

    it('reads manifests as regions with their test command', () => {
        expect(regionOf(new Set(['go.mod']))).toEqual({ kind: 'go', test: 'go test ./...' });
        expect(regionOf(new Set(['package.json', 'pnpm-lock.yaml']), { devDependencies: { vitest: '1' } })).toEqual({ kind: 'node', test: 'pnpm exec vitest run' });
        expect(regionOf(new Set(['package.json']), { scripts: { test: 'echo "Error: no test specified" && exit 1' } })).toEqual({ kind: 'node' });
        expect(regionOf(new Set(['package.json']), { scripts: { test: 'jest' } })).toEqual({ kind: 'node', test: 'npm test' });
        expect(regionOf(new Set(['gradlew', 'build.gradle.kts']))).toEqual({ kind: 'gradle', test: './gradlew test' });
        expect(regionOf(new Set(['project.yml']))).toEqual({ kind: 'xcode' });
        expect(regionOf(new Set(['README.md']))).toBeNull();
    });

    it('counts changed files per top-level folder', () => {
        const m = churnByDir('\nserver/a.go\nserver/b.go\n\napp/x.ts\nREADME.md\n');
        expect(m.get('server')).toBe(2);
        expect(m.get('app')).toBe(1);
        expect(m.get('')).toBe(1);
    });

    const scan: Scan = {
        name: 'shop',
        regions: [
            { dir: '', kind: 'node', test: 'pnpm test', churn: 3 },
            { dir: 'server', kind: 'go', test: 'go test ./...', churn: 40 },
            { dir: 'web', kind: 'node', test: 'pnpm test', churn: 25 },
            { dir: 'ios', kind: 'xcode', churn: 5 },
            { dir: 'old', kind: 'go', test: 'go test ./...', churn: 0 },
        ],
        agents: ['claude', 'codex'],
        computers: [],
    };

    it('standard: commander, scout, an engineer per busiest region, a reviewer on another agent', () => {
        const plan = planSlots(scan, 'standard');
        expect(plan.map(p => p.role)).toEqual(['cmd', 'sco', 'eng', 'eng', 'eng', 'rev']);
        expect(plan.filter(p => p.role === 'eng').map(p => p.area)).toEqual(['server', 'web', 'ios']);
        expect(plan.filter(p => p.role === 'eng').map(p => p.agent)).toEqual(['claude', 'codex', 'claude']);
        expect(plan.find(p => p.role === 'rev')!.agent).toBe('codex');
        expect(plan[0].agent).toBe('alma');
    });

    it('light and assault', () => {
        expect(planSlots(scan, 'light').map(p => p.role)).toEqual(['cmd', 'eng', 'rev']);
        const a = planSlots(scan, 'assault');
        expect(a.map(p => p.role)).toEqual(['cmd', 'eng', 'eng', 'eng', 'rev']);
        expect(a.filter(p => p.role === 'eng').every(p => p.area === '')).toBe(true);
    });

    it('with no coding agent installed, everyone is Alma', () => {
        const plan = planSlots({ ...scan, agents: [] }, 'light');
        expect(plan.every(p => p.agent === 'alma')).toBe(true);
    });

    it('staffs veterans first (best rank), recruits the rest', () => {
        const vet = unit({ id: 'v', callsign: 'bravo', role: 'eng', stats: { ops: 3, wins: 3, reworks: 0, minutes: 0 } });
        const green = unit({ id: 'g', callsign: 'charlie', role: 'eng' });
        const plan = planSlots(scan, 'light');
        let n = 0;
        const { slots, recruits } = staff(plan, [green, vet], (role, agent, callsign) => unit({ id: `r${n++}`, role, agent, callsign }));
        expect(slots[1].unitId).toBe('v');
        expect(recruits.map(r => r.role)).toEqual(['cmd', 'rev']);
        expect(recruits.map(r => r.callsign)).toEqual(['alpha', 'delta']);
    });

    it('applies an outcome and reports promotions', () => {
        const u = unit({ callsign: 'bravo' });
        const op = { reworks: { bravo: 1 } } as unknown as Op;
        expect(applyOutcome([u], op, true, 12)).toEqual({ bravo: 1 });
        expect(u.stats).toEqual({ ops: 1, wins: 1, reworks: 1, minutes: 12 });
    });

    it('briefs the commander with every member’s spawn line', () => {
        const cmd = unit({ id: 'a', callsign: 'alpha', role: 'cmd', agent: 'alma' });
        const eng = unit({ id: 'b', callsign: 'bravo', role: 'eng', agent: 'codex', model: 'gpt-5' });
        const text = commanderBrief({
            op: { id: 'op_1', squadId: 's', task: 'Add dark mode', lead: '', state: 'active', startedAt: 0, debriefs: [], reworks: {} },
            squad: {
                id: 's',
                name: 'shop squad',
                cwd: '/code/shop',
                formation: 'pincer',
                slots: [],
                orders: { budget: 5, timeLimit: 60, askOnlyForPermissions: true, worktrees: true, noPushMain: true },
                objectives: [{ cmd: 'go test ./...', dir: 'server' }],
                createdAt: 0,
                updatedAt: 0,
            },
            members: [
                { unit: cmd, slot: { unitId: 'a' } },
                { unit: eng, slot: { unitId: 'b', area: 'server' } },
            ],
        });
        expect(text).toContain('Task: Add dark mode');
        expect(text).toContain("alma lead spawn --agent codex --model 'gpt-5' --cwd '/code/shop'");
        expect(text).toContain('Bravo — engineer, Codex · gpt-5, owns server');
        expect(text).toContain('`(cd server && go test ./...)`');
        expect(text).toContain('alma legion debrief --op op_1');
        expect(text).not.toContain('Alpha —');
    });

    it('the bundled skill is the managed one', () => {
        const bundled = fs.readFileSync(path.join(__dirname, '../skills/bundled/legion/SKILL.md'), 'utf8');
        expect(bundled.slice(bundled.indexOf('# Legion'))).toBe(LEGION_SKILL_BODY);
    });
});

describe('LegionService', () => {
    let dir: string;
    let proj: string;
    let leads: { ref: string; goal: string }[];
    let sent: { threadId: string; text: string }[];
    let svc: LegionService;

    const host = (): LegionHost => ({
        project: id => (id === 'p1' ? { id: 'p1', name: 'shop', cwd: proj } : null),
        projectAt: cwd => (cwd === proj ? { id: 'p1', name: 'shop', cwd: proj } : null),
        installedAgents: async () => ['claude', 'codex'],
        computers: async () => [],
        createThread: () => 'T1',
        sendAlma: async (threadId, text) => {
            sent.push({ threadId, text });
            return { status: 200, body: {} };
        },
        startLead: b => {
            leads.push({ ref: b.ref, goal: b.goal });
            return { ref: b.ref, title: 'x' };
        },
    });

    beforeEach(() => {
        dir = fs.mkdtempSync(path.join(os.tmpdir(), 'legion-'));
        proj = path.join(dir, 'shop');
        fs.mkdirSync(path.join(proj, 'server'), { recursive: true });
        fs.mkdirSync(path.join(proj, 'web'), { recursive: true });
        fs.mkdirSync(path.join(proj, 'node_modules', 'x'), { recursive: true });
        fs.writeFileSync(path.join(proj, 'server', 'go.mod'), 'module x\n');
        fs.writeFileSync(path.join(proj, 'web', 'package.json'), JSON.stringify({ scripts: { test: 'vitest run' } }));
        fs.writeFileSync(path.join(proj, 'node_modules', 'x', 'package.json'), '{}');
        leads = [];
        sent = [];
        svc = new LegionService({ file: path.join(dir, 'legion.json'), host: host() });
    });
    afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

    it('scaffolds a squad from the project, and undo takes it and its recruits back', async () => {
        const s = await svc.scaffold({ projectId: 'p1' });
        expect(s.name).toBe('shop squad');
        expect(s.formation).toBe('pincer');
        expect(s.slots.map(x => x.unit!.role)).toEqual(['cmd', 'sco', 'eng', 'eng', 'rev']);
        expect(s.slots.map(x => x.area).filter(Boolean).sort()).toEqual(['server', 'web']);
        expect(s.objectives).toEqual([
            { cmd: 'go test ./...', dir: 'server' },
            { cmd: 'npm test', dir: 'web' },
        ]);
        expect(s.slots.every(x => x.recruit)).toBe(true);
        expect(svc.roster().units).toHaveLength(5);
        // It survives a restart.
        const again = new LegionService({ file: path.join(dir, 'legion.json'), host: host() });
        expect(again.squads().squads).toHaveLength(1);

        const light = await svc.scaffold({ squad: s.id, template: 'light' });
        expect(light.formation).toBe('cover');
        expect(light.slots).toHaveLength(3);
        expect(svc.roster().units).toHaveLength(3);

        const r = svc.undo({ squad: s.id });
        expect(r.removed.sort()).toEqual(['alpha', 'bravo', 'charlie'].sort());
        expect(svc.squads().squads).toHaveLength(0);
        expect(svc.roster().units).toHaveLength(0);
    });

    it('a second scaffold uses the first one’s units as veterans; undo keeps them', async () => {
        const a = await svc.scaffold({ cwd: proj, template: 'light' });
        svc.updateSquad({ squad: a.id, name: 'mine' });
        const b = await svc.scaffold({ cwd: proj, template: 'light' });
        expect(b.slots.every(x => !x.recruit)).toBe(true);
        expect(b.name).toBe('shop squad');
        svc.undo({ squad: b.id });
        expect(svc.roster().units).toHaveLength(3);
        expect(() => svc.undo({ squad: a.id })).toThrow(/fresh scaffold/);
    });

    it('deploys into a new commander chat and debriefs to a win with promotions', async () => {
        const s = await svc.scaffold({ projectId: 'p1', template: 'light' });
        svc.updateSquad({ squad: s.id, objectives: ['true', { cmd: 'test -f go.mod', dir: 'server' }] });
        const d = await svc.deploy({ squad: s.id, task: 'Ship it' });
        expect(d.lead).toBe('alma:T1');
        expect(leads).toEqual([{ ref: 'alma:T1', goal: 'Ship it' }]);
        expect(sent[0].text).toContain(`<legion-op id="${d.op.id}">`);
        await expect(svc.deploy({ squad: s.id, task: 'again' })).rejects.toThrow(/already in operation/);

        const r = await svc.debrief({ op: d.op.id, rework: 'bravo' });
        expect(r.runs.every(x => x.ok)).toBe(true);
        expect(r.op.state).toBe('won');
        expect(r.op.mvp).toBe('bravo');
        expect(r.text).toContain('won');
        expect(Object.values(r.op.promotions!)).toEqual([1, 1, 1]);
        expect(svc.roster().units.every(u => u.rankName === 'Corporal')).toBe(true);
    });

    it('a failing objective keeps the operation going; --end loses it', async () => {
        const s = await svc.scaffold({ projectId: 'p1', template: 'light' });
        svc.updateSquad({ squad: s.id, objectives: ['echo boom; exit 3'] });
        const d = await svc.deploy({ squad: s.id, task: 'Fix it', lead: 'herdr:hc:t1', self: true });
        expect(sent).toHaveLength(0);
        expect(d.brief).toContain('Task: Fix it');
        const r = await svc.debrief({ lead: 'herdr:hc:t1' });
        expect(r.op.state).toBe('active');
        expect(r.runs[0]).toMatchObject({ ok: false, code: 3 });
        expect(r.runs[0].tail).toContain('boom');
        expect(r.text).toContain('1 of 1 objectives failed');
        const end = await svc.debrief({ op: d.op.id, end: 'blocked on API keys' });
        expect(end.op.state).toBe('lost');
        expect(svc.roster().units.every(u => u.stats.ops === 1 && u.stats.wins === 0)).toBe(true);
    });

    it('keeps objectives inside the project', async () => {
        const s = await svc.scaffold({ projectId: 'p1' });
        expect(() => svc.updateSquad({ squad: s.id, objectives: [{ cmd: 'ls', dir: '../x' }] })).toThrow(/inside the project/);
    });
});
