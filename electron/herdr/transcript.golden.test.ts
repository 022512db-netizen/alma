/**
 * The differential golden for the Go port (server-go/internal/herdrtranscript):
 * every case in testdata/cases.json run through the TypeScript reader, one
 * JSON line each. `HERDR_GOLDEN_UPDATE=1` writes golden.jsonl; otherwise the
 * output must equal it. The Go test reads the same cases and compares its own
 * output to the same file, byte for byte.
 */
import crypto from 'crypto';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { claudeModelConfig, claudeSettingsLayers, configDirOfTranscript, parseProcFiles, parseProcessLine } from './claude-models';
import { HerdrImageStore, HerdrTranscript, agyAnswers, agyTool, agyUserText, findClaudeSubagent, settleBackgroundSubagents, toolSummary, type HerdrChatItem } from './transcript';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdrtranscript', 'testdata');
const GOLDEN = path.join(TESTDATA, 'golden.jsonl');

interface Case {
    name: string;
    op: string;
    file?: string;
    format?: 'claude' | 'pi' | 'codex' | 'agy';
    sidechain?: boolean;
    [k: string]: unknown;
}

function copyTree(from: string, to: string, dirEsc: string) {
    fs.mkdirSync(to, { recursive: true });
    for (const name of fs.readdirSync(from).sort()) {
        const src = path.join(from, name);
        const dst = path.join(to, name);
        if (fs.statSync(src).isDirectory()) {
            copyTree(src, dst, dirEsc);
            continue;
        }
        // latin1 keeps every byte, the invalid UTF-8 ones too.
        const text = fs.readFileSync(src).toString('latin1');
        fs.writeFileSync(dst, Buffer.from(text.split('@DIR@').join(dirEsc), 'latin1'));
    }
}

/**
 * The folder as fixtures spell it: padded with `/.` to one length, so the
 * files' sizes (and the offsets in the golden) are the same wherever it runs.
 */
const PADDED = 240;
function padDir(esc: string): string {
    if (esc.length > PADDED - 2) throw new Error('temp folder too long: ' + esc);
    let out = esc;
    if ((PADDED - out.length) % 2) out += '/';
    while (out.length < PADDED) out += '/.';
    return out;
}

/** `line:N` is the offset where line N (from 0) starts. */
function offsetOf(file: string, since: unknown): number {
    if (typeof since !== 'string') return since as number;
    const n = Number(since.slice('line:'.length));
    const buf = fs.readFileSync(file);
    let at = 0;
    for (let i = 0; i < n; i++) at = buf.indexOf(0x0a, at) + 1;
    return at;
}

function run(dir: string, images: HerdrImageStore, c: Case): unknown {
    const file = c.file ? path.join(dir, c.file) : '';
    const t = () => new HerdrTranscript(file, images, c.sidechain === true, c.format ?? 'claude');
    const rel = (p: unknown) => (typeof p === 'string' ? path.join(dir, p) : null);
    switch (c.op) {
        case 'before':
            return t().readBefore(c.end as number, c.want as number);
        case 'since':
            return t().readSince(offsetOf(file, c.since), c.max as number, (c.maxBytes as number | undefined) ?? undefined);
        case 'from': {
            const tools = new Map<string, HerdrChatItem>();
            return t().readFrom(c.offset as number, tools);
        }
        case 'follow': {
            const full = fs.readFileSync(file);
            const steps: string[] = [];
            const tools = new Map<string, HerdrChatItem>();
            const reader = t();
            let offset = 0;
            for (const cut of [...(c.cuts as number[]), full.length]) {
                fs.writeFileSync(file, full.subarray(0, Math.min(cut, full.length)));
                const got = reader.readFrom(offset, tools);
                offset = got.offset;
                steps.push(JSON.stringify(got)); // before a later step attaches to these items
            }
            return steps.map(s => JSON.parse(s));
        }
        case 'queue':
            return t().pendingQueue();
        case 'settings':
            return t().agentSettings();
        case 'settle': {
            for (const [p, ago] of Object.entries((c.mtimes as Record<string, number>) ?? {})) {
                const when = new Date(Date.now() - ago * 1000);
                fs.utimesSync(path.join(dir, p), when, when);
            }
            const items = t().readBefore(-1, 400).items;
            const settled = settleBackgroundSubagents(file, items);
            return { settled: settled.map(item => item.tool!.id), items };
        }
        case 'subagent': {
            const agent = findClaudeSubagent(file, String(c.tool ?? ''));
            if (!agent) return { error: 'subagent_not_found' };
            const page = new HerdrTranscript(agent.file, images, true).readBefore((c.before as number | undefined) ?? -1, (c.limit as number | undefined) ?? 200);
            return { agent: { type: agent.agentType, description: agent.description, finished: agent.finished }, page };
        }
        case 'models':
            return claudeModelConfig(
                c.env as Record<string, string>,
                claudeSettingsLayers(rel(c.config)!, rel(c.project), rel(c.managed)),
                (c.argv as string | undefined) ?? null
            );
        case 'modelsInline':
            return claudeModelConfig(c.env as Record<string, string>, c.layers as never, (c.argv as string | null) ?? null, (c.effort as string | undefined) ?? null);
        case 'procline':
            return parseProcessLine(c.line as string);
        case 'procfiles':
            return parseProcFiles(c.environ as string, c.cmdline as string);
        case 'configdir':
            return configDirOfTranscript(c.path as string);
        case 'summary':
            return toolSummary(c.tool as string, c.input as Record<string, unknown>);
        case 'agyBranch': {
            const after = (c.offsets as unknown[]).map(o => t().agyRewindAfter(offsetOf(file, o)));
            return { branch: t().agyBranch(), after };
        }
        case 'agyIndexed': {
            const r = t();
            const moved = r.agyIndexed(c.index as { count: number; at: number }, c.prev as number | undefined);
            return { moved, branch: r.agyBranch(), page: r.readBefore(-1, 400) };
        }
        case 'agyUserText':
            return agyUserText(c.raw as string);
        case 'agyTool':
            return agyTool(c.tool as string, c.args as Record<string, unknown>);
        case 'agyAnswers':
            return agyAnswers(c.result as string, (c.input as Record<string, unknown> | null) ?? undefined);
        case 'images': {
            const out: string[] = [];
            for (const name of fs.readdirSync(images.dir).sort()) {
                const sum = crypto.createHash('sha256').update(fs.readFileSync(path.join(images.dir, name))).digest('hex');
                out.push(name + ' ' + sum);
            }
            return out;
        }
    }
    throw new Error('unknown op ' + c.op);
}

describe('herdr transcript golden (the Go port compares against it)', () => {
    it('matches golden.jsonl', () => {
        const { cases } = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'cases.json'), 'utf8')) as { cases: Case[] };
        const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-golden-')));
        const dirEsc = JSON.stringify(dir).slice(1, -1);
        const padded = padDir(dirEsc);
        try {
            copyTree(path.join(TESTDATA, 'fixtures'), dir, padded);
            const images = new HerdrImageStore(path.join(dir, 'images'));
            const lines = cases.map(c =>
                JSON.stringify({ name: c.name, out: run(dir, images, c) ?? null })
                    .split(padded)
                    .join('@DIR@')
                    .split(dirEsc)
                    .join('@DIR@')
            );
            const got = lines.join('\n') + '\n';
            if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, got);
            expect(got.split('\n')).toEqual(fs.readFileSync(GOLDEN, 'utf8').split('\n'));
        } finally {
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});
