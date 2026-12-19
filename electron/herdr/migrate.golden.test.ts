/**
 * The differential golden for moving the old herdr's chats into Herdr Core
 * (migrate.ts; server-go/internal/herdr/migrate.go): every case in
 * testdata/migrate-cases.json runs migrationPlan and legacyCount, settledPlan,
 * or a whole migrate() against fake deps — the old herdr answers as the
 * case says, sleep and kill are only recorded (no process is signalled),
 * and each kick moves to the case's next snapshot. Every dep call goes into
 * one ordered event list. `HERDR_GOLDEN_UPDATE=1` writes
 * migrate-golden.jsonl; otherwise the output must equal it. The Go test
 * (TestMigrateGolden) compares its own output to the same file, byte for
 * byte.
 */
import fs from 'fs';
import path from 'path';
import { describe, expect, it, vi } from 'vitest';
import { HerdrRpcError } from './client';
import { legacyCount, migrate, migrationPlan, settledPlan, type MigrateDeps } from './migrate';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'migrate-golden.jsonl');

type Json = any;

/** The key a call is answered by: the method and the id it names, else the method alone. */
function keysOf(method: string, params: Json): string[] {
    const id = params?.pane_id ?? params?.tab_id ?? params?.workspace_id ?? params?.label;
    return id === undefined || id === null ? [method] : [`${method} ${String(id)}`, method];
}

/** A fake's answer: {$throw: {code?, message}} throws, {$seq: [...]} answers in turn (the last again), else the value. */
function answerer(table: Record<string, Json> | undefined) {
    const turns: Record<string, number> = {};
    return (method: string, params: Json): unknown => {
        const key = keysOf(method, params).find(k => table?.[k] !== undefined);
        if (key === undefined) return { ok: true };
        let a = table![key];
        if (a && typeof a === 'object' && Array.isArray(a.$seq)) {
            const n = turns[key] ?? 0;
            turns[key] = n + 1;
            a = a.$seq[Math.min(n, a.$seq.length - 1)];
        }
        if (a && typeof a === 'object' && a.$throw) throw a.$throw.code ? new HerdrRpcError(a.$throw.code, a.$throw.message) : new Error(a.$throw.message);
        return a;
    };
}

/** A case's plan options: `core` plans Herdr Core's panes, `only` keeps those listed. */
const planOpts = (c: Json) => ({ core: !!c.core, ...(c.only ? { only: new Set<string>(c.only) } : {}) });

async function runMigrate(c: Json): Promise<unknown> {
    const snaps: Json[] = c.snaps;
    let at = 0;
    const events: unknown[] = [];
    const answer = answerer(c.calls);
    const deps: MigrateDeps = {
        call: async (m, p) => {
            events.push(['call', m, p]);
            return answer(m, p);
        },
        kill: (pid, sig) => void events.push(['kill', pid, sig]),
        sleep: async ms => void events.push(['sleep', ms]),
        log: msg => void events.push(['log', msg]),
        snapshot: () => snaps[at],
        kick: () => {
            events.push(['kick']);
            at = Math.min(at + 1, snaps.length - 1);
        },
        asleep: id => {
            events.push(['asleep', id]);
            return c.asleep?.[id] ?? null;
        },
        forgetAsleep: id => void events.push(['forget', id]),
        background: async id => {
            events.push(['background', id]);
            const b = c.background?.[id];
            if (b?.$throw) throw new Error(b.$throw.message);
            return b ?? [];
        },
        holding: (id, on) => void events.push(['holding', id, on]),
        moved: m => void events.push(['moved', m]),
        progress: s => void events.push(['progress', s]),
    };
    const random = vi.spyOn(Math, 'random').mockImplementation(() => 0.5);
    const now = vi.spyOn(Date, 'now').mockImplementation(() => 1_000_000_000_000);
    try {
        const state = await migrate(deps, c.plan ?? migrationPlan(snaps[0], planOpts(c)), c.to ?? 'hc');
        return JSON.parse(JSON.stringify({ state, events }));
    } finally {
        random.mockRestore();
        now.mockRestore();
    }
}

async function runCase(c: Json): Promise<unknown> {
    if (c.plan !== undefined && c.snaps === undefined) return JSON.parse(JSON.stringify({ plan: migrationPlan(c.plan, planOpts(c)), count: legacyCount(c.plan) }));
    if (c.settled) {
        const s = c.settled;
        const la: Record<string, number> = s.lastActive ?? {};
        return JSON.parse(
            JSON.stringify(
                settledPlan(migrationPlan(s.snapshot), {
                    now: s.now,
                    quietMs: s.quietMs,
                    lastActive: id => la[id] ?? null,
                    inUse: id => (s.inUse ?? []).includes(id),
                    gaveUp: new Set(s.gaveUp ?? []),
                })
            )
        );
    }
    return runMigrate(c);
}

describe('migrate golden', () => {
    it('matches migrate-golden.jsonl', async () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'migrate-cases.json'), 'utf8')).cases as Json[];
        const lines: string[] = [];
        for (const c of cases) lines.push(JSON.stringify({ name: c.name, out: await runCase(c) }));
        if (process.env.HERDR_GOLDEN_UPDATE === '1') {
            fs.writeFileSync(GOLDEN, lines.join('\n') + '\n');
            return;
        }
        const want = fs.readFileSync(GOLDEN, 'utf8').trimEnd().split('\n');
        expect(lines.length).toBe(want.length);
        for (let i = 0; i < lines.length; i++) expect(lines[i], cases[i].name).toBe(want[i]);
    });
});
