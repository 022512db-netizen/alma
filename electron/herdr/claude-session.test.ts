import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import {
    ClaudeSessionFinder,
    claudeBorderTitle,
    claudeConfigDirs,
    claudeJobs,
    claudeSessionReport,
    claudeSessionsByFolder,
    claudeShownSession,
    liveClaudeSessions,
    parseClaudeSessionFile,
    type ClaudeJob,
} from './claude-session';

const A = '/work/a';
const B = '/work/b';

describe("Claude Code's session file", () => {
    it('is read up to its object when a shorter rewrite left the old last bytes after it', () => {
        const file = { pid: 30651, sessionId: '784b2d4d-5c5d', cwd: 'C:\\work\\a "b"', name: 'a}b', status: 'busy', statusUpdatedAt: 1794152034632 };
        expect(parseClaudeSessionFile(JSON.stringify(file))).toEqual(file);
        expect(parseClaudeSessionFile(JSON.stringify(file) + '}')).toEqual(file);
        expect(parseClaudeSessionFile(JSON.stringify(file) + '432}')).toEqual(file);
        expect(parseClaudeSessionFile('{"pid":1,"sessionId":"x')).toBeNull();
        expect(parseClaudeSessionFile('')).toBeNull();
        expect(parseClaudeSessionFile('[1]')).toBeNull();
    });

    it('torn, still names a live Claude', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cs-'));
        fs.mkdirSync(path.join(dir, 'sessions'));
        fs.writeFileSync(path.join(dir, 'sessions', '7.json'), JSON.stringify({ pid: 7, sessionId: 'abc12345-0000', cwd: A }) + '}');
        expect(liveClaudeSessions([dir], () => true)).toEqual([expect.objectContaining({ id: 'abc12345-0000', pid: 7 })]);
        fs.rmSync(dir, { recursive: true, force: true });
    });
});

describe('Claude sessions for panes herdr left unnamed (Discord: mamba)', () => {
    it('names a pane by the one live Claude in its folder', () => {
        const panes = [{ pane_id: 'w1:p1', agent: 'claude', cwd: A, agent_session: null }];
        expect(claudeSessionsByFolder(panes, [{ id: 'sess-aaaa', cwd: A }])).toEqual([{ paneId: 'w1:p1', sessionId: 'sess-aaaa' }]);
    });

    it('prefers the foreground folder and leaves named panes and other agents alone', () => {
        const panes = [
            { pane_id: 'w1:p1', agent: 'claude', cwd: '/home', foreground_cwd: B },
            { pane_id: 'w1:p2', agent: 'claude', cwd: A, agent_session: { value: 'sess-named' } },
            { pane_id: 'w1:p3', agent: 'codex', cwd: A },
        ];
        const live = [
            { id: 'sess-named', cwd: A },
            { id: 'sess-bbbb', cwd: B },
        ];
        expect(claudeSessionsByFolder(panes, live)).toEqual([{ paneId: 'w1:p1', sessionId: 'sess-bbbb' }]);
    });

    it('names nothing when the folder is ambiguous', () => {
        const two = [
            { id: 'sess-1111', cwd: A },
            { id: 'sess-2222', cwd: A },
        ];
        expect(claudeSessionsByFolder([{ pane_id: 'w1:p1', agent: 'claude', cwd: A }], two)).toEqual([]);
        const panes = [
            { pane_id: 'w1:p1', agent: 'claude', cwd: A },
            { pane_id: 'w1:p2', agent: 'claude', cwd: A },
        ];
        expect(claudeSessionsByFolder(panes, [{ id: 'sess-1111', cwd: A }])).toEqual([]);
    });

    it('a session another pane already has is not offered again', () => {
        const panes = [
            { pane_id: 'w1:p1', agent: 'claude', cwd: A, agent_session: { value: 'sess-1111' } },
            { pane_id: 'w1:p2', agent: 'claude', cwd: A },
        ];
        const live = [
            { id: 'sess-1111', cwd: A },
            { id: 'sess-2222', cwd: A },
        ];
        expect(claudeSessionsByFolder(panes, live)).toEqual([{ paneId: 'w1:p2', sessionId: 'sess-2222' }]);
    });

    it('reads live sessions from ~/.claude/sessions, skipping dead pids and bad files', () => {
        const home = fs.mkdtempSync(path.join(os.tmpdir(), 'claude-sess-'));
        const dir = path.join(home, '.claude', 'sessions');
        fs.mkdirSync(dir, { recursive: true });
        fs.writeFileSync(path.join(dir, '100.json'), JSON.stringify({ sessionId: 'sess-live', cwd: A }));
        fs.writeFileSync(path.join(dir, '200.json'), JSON.stringify({ sessionId: 'sess-dead', cwd: A }));
        fs.writeFileSync(path.join(dir, '300.json'), '{not json');
        fs.writeFileSync(path.join(dir, 'notes.txt'), 'x');
        const live = liveClaudeSessions([path.join(home, '.claude')], pid => pid !== 200);
        expect(live.map(s => s.id)).toEqual(['sess-live']);
        fs.rmSync(home, { recursive: true, force: true });
    });
});

describe('the session on screen after /fork (Discord: oreoft)', () => {
    const job = (short: string, name: string, updatedAt = 0, cwd = '/work/a'): ClaudeJob => ({ short, sessionId: `${short}-0000`, name, cwd, updatedAt });
    const file = { sessionId: 'orig1234-0000', cwd: '/work/a', parkedJobId: 'park1234' };
    const jobs = [job('park1234', 'Greeting'), job('fork1234', 'Greeting ⑂'), job('else1234', 'Greeting ⑂', 5, '/work/b')];
    const has = () => true;

    it('reads the name on the composer border', () => {
        expect(claudeBorderTitle('⏺ banana\n────────────── Greeting ⑂ ─\n❯ \n──────────────\n')).toBe('Greeting ⑂');
        expect(claudeBorderTitle('──────────────\n❯ hi\n──────────────\n')).toBeNull();
    });

    it('reads a long name, cut short or wrapped onto two lines (X: liukaybee)', () => {
        const name = 'douyin-plan ⑂ ⑂ msg: "抖音退款失败（错误码 22001, logid 20261120171513EDFF01';
        const cut = ' douyin-plan ⑂ ⑂ msg: "抖音退款失败（错误码 22001, logid… ─\n❯ \n──────────\n';
        const wrapped = '⏺ done\n────── douyin-plan ⑂ ⑂ msg: "抖 音 退 款 失 败（错 误 码 22001, logid\n20261120171513EDFF01 ─\n❯ \n──────────\n';
        expect(claudeBorderTitle(cut)).toBe('douyin-plan ⑂ ⑂ msg: "抖音退款失败（错误码 22001, logid…');
        expect(claudeBorderTitle(wrapped)).toBe('douyin-plan ⑂ ⑂ msg: "抖 音 退 款 失 败（错 误 码 22001, logid 20261120171513EDFF01');
        expect(claudeBorderTitle('see a ─\nnot the prompt\n')).toBeNull();
        const long = [job('park1234', 'clear-conversation'), job('fork1234', name), job('else1234', name + ' more', 9, '/work/b')];
        expect(claudeShownSession(file, long, claudeBorderTitle(cut), has)).toBe('fork1234-0000');
        expect(claudeShownSession(file, long, claudeBorderTitle(wrapped), has)).toBe('fork1234-0000');
    });

    it('takes the session file as it is until Claude parks its talk', () => {
        expect(claudeShownSession({ ...file, parkedJobId: null }, jobs, 'Greeting ⑂', has)).toBe('orig1234-0000');
    });

    it('follows the job the border names, in the folder, the parked one first', () => {
        expect(claudeShownSession(file, jobs, 'Greeting ⑂', has)).toBe('fork1234-0000');
        expect(claudeShownSession(file, jobs, 'Greeting', has)).toBe('park1234-0000');
        expect(claudeShownSession(file, [...jobs, job('newr1234', 'Greeting', 9)], 'Greeting', has)).toBe('park1234-0000');
    });

    it('falls back to the parked job, then the file, without a name it knows', () => {
        expect(claudeShownSession(file, jobs, null, has)).toBe('park1234-0000');
        expect(claudeShownSession(file, jobs, 'Other', has)).toBe('park1234-0000');
        expect(claudeShownSession(file, jobs, null, () => false)).toBe('orig1234-0000');
        expect(claudeShownSession(file, [], null, has)).toBe('orig1234-0000');
    });

    it('reads jobs from <config>/jobs, skipping bad ones', () => {
        const config = fs.mkdtempSync(path.join(os.tmpdir(), 'claude-jobs-'));
        fs.mkdirSync(path.join(config, 'jobs', 'aaaa1111'), { recursive: true });
        fs.writeFileSync(
            path.join(config, 'jobs', 'aaaa1111', 'state.json'),
            JSON.stringify({ sessionId: 'aaaa1111-0000', name: 'Hi', cwd: '/w', updatedAt: '2026-11-06T18:29:00.000Z' })
        );
        fs.mkdirSync(path.join(config, 'jobs', 'bad'), { recursive: true });
        fs.writeFileSync(path.join(config, 'jobs', 'bad', 'state.json'), '{nope');
        fs.writeFileSync(path.join(config, 'jobs', 'pins.json'), '{}');
        expect(claudeJobs(config)).toEqual([
            { short: 'aaaa1111', sessionId: 'aaaa1111-0000', name: 'Hi', cwd: '/w', updatedAt: Date.parse('2026-11-06T18:29:00.000Z') },
        ]);
        fs.rmSync(config, { recursive: true, force: true });
    });
});

/** A Claude config folder holding `sessions/<pid>.json` for each `{pid: [session, folder]}`. */
function configWith(sessions: Record<number, [string, string]>): string {
    const config = fs.mkdtempSync(path.join(os.tmpdir(), 'claude-config-'));
    fs.mkdirSync(path.join(config, 'sessions'));
    for (const [pid, [sessionId, cwd]] of Object.entries(sessions)) {
        fs.writeFileSync(path.join(config, 'sessions', `${pid}.json`), JSON.stringify({ pid: Number(pid), sessionId, cwd, status: 'idle' }));
    }
    return config;
}

describe('the chat finds the Claude in a pane (Discord: sunset3279)', () => {
    it('reads every config folder: CLAUDE_CONFIG_DIR, ~/.claude, and those of running Claudes', () => {
        expect(claudeConfigDirs('/home/u', ['/opt/claude-work', '/home/u/.claude'], '/env/claude')).toEqual([
            '/env/claude',
            '/home/u/.claude',
            '/opt/claude-work',
        ]);
        const plain = configWith({ 101: ['sess-plain', A] });
        const custom = configWith({ 102: ['sess-custom', B] });
        const live = liveClaudeSessions([plain, custom], () => true);
        expect(live.map(s => [s.id, s.pid])).toEqual([
            ['sess-plain', 101],
            ['sess-custom', 102],
        ]);
        fs.rmSync(plain, { recursive: true, force: true });
        fs.rmSync(custom, { recursive: true, force: true });
    });

    it('matches a pane in a symlinked folder to the real folder Claude records', () => {
        const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'claude-link-')));
        const real = path.join(root, 'real');
        const link = path.join(root, 'link');
        fs.mkdirSync(real);
        fs.symlinkSync(real, link);
        const config = configWith({ 103: ['sess-real', real] });
        const live = liveClaudeSessions([config], () => true);
        const panes = [{ pane_id: 'w1:p1', agent: 'claude', cwd: link + '/' }];
        expect(claudeSessionsByFolder(panes, live)).toEqual([{ paneId: 'w1:p1', sessionId: 'sess-real' }]);
        fs.rmSync(root, { recursive: true, force: true });
        fs.rmSync(config, { recursive: true, force: true });
    });

    /** `transcripts`: the sessions with a transcript, or each one's last write. */
    function finder(config: string, processes: Record<string, number[]>, transcripts: Set<string> | Map<string, number>, clock = { t: 0 }) {
        return new ClaudeSessionFinder({
            configDirs: async () => [config],
            paneProcesses: async paneId => processes[paneId] ?? [],
            transcriptWritten: id => (transcripts instanceof Map ? (transcripts.get(id) ?? null) : transcripts.has(id) ? 1 : null),
            alive: () => true,
            now: () => clock.t,
        });
    }

    it('tells two Claudes in one folder apart by their processes', async () => {
        const config = configWith({ 201: ['sess-left', A], 202: ['sess-right', A] });
        const panes = [
            { pane_id: 'w1:p1', agent: 'claude', cwd: A },
            { pane_id: 'w1:p2', agent: 'claude', cwd: A },
        ];
        const found = await finder(config, { 'w1:p1': [9, 202], 'w1:p2': [201] }, new Set()).find(panes);
        expect(found).toEqual([
            { paneId: 'w1:p1', sessionId: 'sess-right' },
            { paneId: 'w1:p2', sessionId: 'sess-left' },
        ]);
        fs.rmSync(config, { recursive: true, force: true });
    });

    it('follows a session Alma named on to the next after /clear', async () => {
        const config = configWith({ 301: ['sess-before', A] });
        const f = finder(config, { 'w1:p1': [301] }, new Set(['sess-before']));
        const pane = { pane_id: 'w1:p1', agent: 'claude', cwd: A, agent_session: null as { value: string } | null };
        expect(await f.find([pane])).toEqual([{ paneId: 'w1:p1', sessionId: 'sess-before' }]);
        pane.agent_session = { value: 'sess-before' };
        expect(await f.find([pane])).toEqual([]);
        // /clear: Claude Code rewrites its pid file with the new session.
        fs.writeFileSync(path.join(config, 'sessions', '301.json'), JSON.stringify({ sessionId: 'sess-after', cwd: A }));
        expect(await f.find([pane])).toEqual([{ paneId: 'w1:p1', sessionId: 'sess-after' }]);
        fs.rmSync(config, { recursive: true, force: true });
    });

    it("follows the pane's Claude off a session it left, though Alma restarted since naming it (Discord: jplay0647)", async () => {
        // Alma named the pane before it restarted; the new Alma can't tell
        // that naming from the hook's. The Claude has since moved on.
        const config = configWith({ 501: ['sess-after', A] });
        const clock = { t: 100_000 };
        const f = finder(
            config,
            { 'w1:p1': [501] },
            new Map([
                ['sess-before', 50_000],
                ['sess-after', 90_000],
            ]),
            clock
        );
        const pane = { pane_id: 'w1:p1', agent: 'claude', cwd: A, agent_session: { value: 'sess-before' } };
        expect(await f.find([pane])).toEqual([{ paneId: 'w1:p1', sessionId: 'sess-after' }]);
        fs.rmSync(config, { recursive: true, force: true });
    });

    it('leaves a hooked session some Claude is in, and never moves a pane back to a session written before its own', async () => {
        const config = configWith({ 601: ['sess-old', A], 602: ['sess-other', B] });
        const clock = { t: 100_000 };
        const written = new Map([
            ['sess-old', 10_000],
            ['sess-new', 90_000],
            ['sess-other', 95_000],
        ]);
        const asked: string[] = [];
        const f = new ClaudeSessionFinder({
            configDirs: async () => [config],
            paneProcesses: async paneId => (asked.push(paneId), paneId === 'w1:p1' ? [601] : [602]),
            transcriptWritten: id => written.get(id) ?? null,
            alive: () => true,
            now: () => clock.t,
        });
        // The pid file still says the session before a /clear the hook just reported.
        const moved = { pane_id: 'w1:p1', agent: 'claude', cwd: A, agent_session: { value: 'sess-new' } };
        // A pane whose session a running Claude is in isn't asked about at all.
        const settled = { pane_id: 'w1:p2', agent: 'claude', cwd: B, agent_session: { value: 'sess-other' } };
        expect(await f.find([moved, settled])).toEqual([]);
        expect(asked).toEqual(['w1:p1']);
        fs.rmSync(config, { recursive: true, force: true });
    });

    it('corrects a hooked session that has no transcript, at most every 15 seconds', async () => {
        const config = configWith({ 401: ['sess-real', A] });
        const clock = { t: 100_000 };
        const transcripts = new Set(['sess-real']);
        const f = finder(config, { 'w1:p1': [401] }, transcripts, clock);
        // A session that has its transcript is herdr's word, and left alone.
        const good = { pane_id: 'w1:p1', agent: 'claude', cwd: A, agent_session: { value: 'sess-real' } };
        expect(await f.find([good])).toEqual([]);
        const stale = { pane_id: 'w1:p1', agent: 'claude', cwd: A, agent_session: { value: 'sess-stale' } };
        clock.t += 1000;
        expect(await f.find([stale])).toEqual([]); // looked at a second ago
        clock.t += 15_000;
        expect(await f.find([stale])).toEqual([{ paneId: 'w1:p1', sessionId: 'sess-real' }]);
        fs.rmSync(config, { recursive: true, force: true });
    });
});

describe('herdr takes the session Alma names for a Claude pane (Discord: jplay0647)', () => {
    it('reports with a session_start_source herdr lets replace a session after /clear or /resume', () => {
        // herdr 0.9.1 drops a herdr:claude report that would replace a pane's
        // session unless it says resume, clear or compact (it still answers ok),
        // so the chat stayed on the talk before the /clear.
        const report = claudeSessionReport('w1:p1', 'sess-bbbb', 1);
        expect(report).toMatchObject({ pane_id: 'w1:p1', source: 'herdr:claude', agent: 'claude', agent_session_id: 'sess-bbbb', seq: 1_000_000 });
        expect(['resume', 'clear', 'compact']).toContain(report.session_start_source);
    });
});
