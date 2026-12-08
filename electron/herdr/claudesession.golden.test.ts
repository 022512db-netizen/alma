/**
 * The differential golden for G59's Go port of claude-session.ts and
 * transcript.ts's transcript finders (server-go/internal/herdrtranscript/
 * claudesession.go): every case in testdata/claudesession-cases.json run
 * through the TypeScript, one JSON line each. `HERDR_GOLDEN_UPDATE=1` writes
 * claudesession-golden.jsonl; otherwise the output must equal it. The Go
 * test (TestClaudeSessionGolden) compares its own output to the same file.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import {
    ClaudeSessionFinder,
    claudeBorderTitle,
    claudeConfigDirs,
    claudeJobs,
    claudeSessionByPids,
    claudeSessionReport,
    claudeSessionsByFolder,
    claudeShownSession,
    liveClaudeSessions,
    parseClaudeSessionFile,
} from './claude-session';
import { codexHomes } from './codex-session';
import { claudeConfigDirOf, findClaudeTranscript, findCodexTranscript, findPiTranscript, validSessionId } from './transcript';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdrtranscript', 'testdata');
const CASES = path.join(TESTDATA, 'claudesession-cases.json');
const GOLDEN = path.join(TESTDATA, 'claudesession-golden.jsonl');

type Case = Record<string, any>;

/** Every "@DIR@" in a case's strings as the case's folder, "@HOME@" as the home folder. */
function fill(v: any, dir: string): any {
    if (typeof v === 'string') return v.split('@DIR@').join(dir).split('@HOME@').join(os.homedir());
    if (Array.isArray(v)) return v.map(x => fill(x, dir));
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x, dir)]));
    return v;
}

function lay(dir: string, c: Case) {
    for (const d of c.mkdirs ?? []) fs.mkdirSync(path.join(dir, d), { recursive: true });
    for (const [rel, text] of Object.entries((c.files ?? {}) as Record<string, string>)) {
        fs.mkdirSync(path.dirname(path.join(dir, rel)), { recursive: true });
        fs.writeFileSync(path.join(dir, rel), text);
    }
    for (const [rel, to] of Object.entries((c.links ?? {}) as Record<string, string>)) fs.symlinkSync(to, path.join(dir, rel));
    for (const [rel, s] of Object.entries((c.mtimes ?? {}) as Record<string, number>)) fs.utimesSync(path.join(dir, rel), s, s);
}

async function run(dir: string, c: Case): Promise<unknown> {
    switch (c.op) {
        case 'parse':
            return parseClaudeSessionFile(c.text);
        case 'configDirs':
            return claudeConfigDirs(c.home, c.extra ?? [], c.envDir ?? '');
        case 'live': {
            const dead = new Set<number>(c.dead ?? []);
            return liveClaudeSessions(
                (c.dirs as string[]).map(d => path.join(dir, d)),
                pid => !dead.has(pid)
            );
        }
        case 'byFolder':
            return claudeSessionsByFolder(c.panes, c.live);
        case 'byPids':
            return claudeSessionByPids(c.pids, c.live);
        case 'report':
            return claudeSessionReport(c.paneId, c.sessionId, c.now);
        case 'jobs':
            return claudeJobs(path.join(dir, 'cfg'));
        case 'border':
            return claudeBorderTitle(c.screen);
        case 'shown': {
            const has = (id: string) => c.transcripts === 'all' || (c.transcripts as string[]).includes(id);
            return claudeShownSession(c.file, c.jobs, c.title, has);
        }
        case 'valid':
            return (c.ids as string[]).map(validSessionId);
        case 'findClaude': {
            const was = process.env.CLAUDE_CONFIG_DIR;
            if (c.envDir) process.env.CLAUDE_CONFIG_DIR = c.envDir;
            else delete process.env.CLAUDE_CONFIG_DIR;
            try {
                return findClaudeTranscript(c.id, c.cwd, c.home, c.extra ?? []);
            } finally {
                if (was === undefined) delete process.env.CLAUDE_CONFIG_DIR;
                else process.env.CLAUDE_CONFIG_DIR = was;
            }
        }
        case 'findPi':
            return findPiTranscript(c.kind, c.value, c.home);
        case 'findCodex': {
            const was = process.env.CODEX_HOME;
            delete process.env.CODEX_HOME;
            try {
                return findCodexTranscript(c.id, c.home);
            } finally {
                if (was !== undefined) process.env.CODEX_HOME = was;
            }
        }
        case 'codexHomes':
            return codexHomes(c.home, { CODEX_HOME: c.codexHome });
        case 'configDirOf':
            return (c.envs as string[]).map(claudeConfigDirOf);
        case 'finder': {
            let step: Case = {};
            const asked: string[] = [];
            const f = new ClaudeSessionFinder({
                configDirs: async () => [path.join(dir, 'cfg')],
                paneProcesses: async paneId => {
                    asked.push(paneId);
                    const p = step.processes?.[paneId];
                    if (p === 'throw') throw new Error('gone');
                    return p ?? [];
                },
                transcriptWritten: id => step.written?.[id] ?? null,
                alive: pid => !(step.dead ?? []).includes(pid),
                now: () => step.now,
            });
            const out: unknown[] = [];
            for (const s of c.steps as Case[]) {
                step = s;
                asked.length = 0;
                for (const [rel, text] of Object.entries((s.write ?? {}) as Record<string, string>)) fs.writeFileSync(path.join(dir, rel), text);
                const found = await f.find(s.panes);
                out.push({ found, asked: [...asked].sort() });
            }
            return out;
        }
    }
    throw new Error('unknown op ' + c.op);
}

describe('claude-session golden (Go port)', () => {
    it('matches claudesession-golden.jsonl', async () => {
        const cases = JSON.parse(fs.readFileSync(CASES, 'utf8')).cases as Case[];
        const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'csg-')));
        const lines: string[] = [];
        try {
            for (let i = 0; i < cases.length; i++) {
                const dir = path.join(root, 'c' + i);
                fs.mkdirSync(dir);
                const c = fill(cases[i], dir);
                lay(dir, c);
                const out = (await run(dir, c)) ?? null;
                const esc = (s: string) => JSON.stringify(s).slice(1, -1);
                lines.push(
                    JSON.stringify({ name: cases[i].name, out })
                        .split(esc(dir))
                        .join('@DIR@')
                        .split(esc(os.homedir()))
                        .join('@HOME@')
                );
            }
        } finally {
            fs.rmSync(root, { recursive: true, force: true });
        }
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
