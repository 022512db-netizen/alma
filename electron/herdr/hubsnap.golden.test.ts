/**
 * The differential golden for the Go port of the herdr hub's snapshot rules
 * (server-go/internal/herdr: hubsnap.go, hubstate.go): every case in
 * testdata/hubsnap-cases.json run through the TypeScript code, one JSON
 * line each. `HERDR_GOLDEN_UPDATE=1` writes hubsnap-golden.jsonl; otherwise
 * the output must equal it. The Go test (TestHubSnapGolden) compares its
 * own output to the same file, byte for byte.
 */
import fs from 'fs';
import path from 'path';
import { afterAll, afterEach, describe, expect, it, vi } from 'vitest';
import { coreAgentOf, coreSnapshot, coreStatusOf, mergeSnapshots, type AgentSession, type CoreTerminal, type HerdrAppLayout } from './core-snapshot';
import { seenTerminals } from './core-source';
import { HerdrHub, rollUp, spinnerless, type HerdrHubMessage } from './hub';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'hubsnap-golden.jsonl');

interface Case {
    name: string;
    op: string;
    [k: string]: unknown;
}

interface Step {
    online?: boolean;
    reason?: string;
    raw?: Record<string, unknown>;
    now?: number;
    extras?: Record<string, Record<string, unknown>>;
    ws?: Record<string, Record<string, unknown>>;
    setup?: unknown;
    announce?: boolean;
}

type Pane = { pane_id: string } & Record<string, unknown>;

function hubSequence(steps: Step[]): unknown[] {
    const hub = new HerdrHub({} as never);
    const sent: HerdrHubMessage[] = [];
    hub.join(m => sent.push(m));
    const h = hub as unknown as { setOnline(on: boolean, reason?: string): void; apply(raw: Record<string, unknown>): void };
    for (const s of steps) {
        if ('setup' in s) hub.setSetup(() => (s.setup ?? undefined) as never);
        if (s.announce) hub.announce();
        if (s.online !== undefined) h.setOnline(s.online, s.reason);
        if (s.raw) {
            vi.setSystemTime(s.now ?? 0);
            const extras = s.extras ?? {};
            const ws = s.ws ?? {};
            hub.setPaneExtras(id => extras[id]);
            hub.setWorkspaceExtras(id => ws[id]);
            h.apply(structuredClone(s.raw));
        }
    }
    return JSON.parse(JSON.stringify(sent));
}

function run(c: Case): unknown {
    switch (c.op) {
        case 'coreAgentOf':
            return coreAgentOf(c.terminal as CoreTerminal);
        case 'coreStatusOf':
            return coreStatusOf(c.terminal as CoreTerminal, (c.agent as string | null) ?? null, c.seen as boolean);
        case 'spinnerless':
            return spinnerless(c.title as string);
        case 'seenTerminals':
            return [...seenTerminals(c.view)];
        case 'coreSnapshot': {
            const sessions = c.sessions as Record<string, AgentSession>;
            return coreSnapshot(c.terminals as CoreTerminal[], c.layout as HerdrAppLayout | null, t => sessions[t.address] ?? null, c.home as string, new Set(c.seen as string[]));
        }
        case 'mergeSnapshots':
            return mergeSnapshots(c.old as Record<string, unknown> | null, c.core as ReturnType<typeof coreSnapshot> | null);
        case 'rollUp': {
            const raw = c.raw as Record<string, unknown>;
            const set = c.set as Record<string, Record<string, unknown>>;
            const panes = (raw.panes as Pane[]).map(p => (set[p.pane_id] ? { ...p, ...set[p.pane_id] } : p));
            return rollUp(raw, panes as never);
        }
        case 'hub':
            return hubSequence(c.steps as Step[]);
    }
    throw new Error('unknown op ' + c.op);
}

describe('hub snapshot golden', () => {
    const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'hubsnap-cases.json'), 'utf8')) as Case[];
    const lines: string[] = [];
    vi.useFakeTimers();
    afterEach(() => undefined);
    for (const c of cases) {
        it(c.name, () => {
            lines.push(JSON.stringify({ name: c.name, out: run(c) ?? null }));
        });
    }
    afterAll(() => {
        vi.useRealTimers();
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
