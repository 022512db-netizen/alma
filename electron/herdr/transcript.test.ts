import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { HERDR_IMAGE_PREFIX, HerdrImageStore, HerdrTranscript, findClaudeTranscript, validSessionId, type HerdrChatItem } from './transcript';

const PIXEL = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';

const dirs: string[] = [];

function writeTranscript(...lines: string[]): { transcript: HerdrTranscript; imageDir: string } {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-transcript-'));
    dirs.push(dir);
    const file = path.join(dir, 's.jsonl');
    fs.writeFileSync(file, lines.join('\n') + '\n');
    const imageDir = path.join(dir, 'img');
    return { transcript: new HerdrTranscript(file, new HerdrImageStore(imageDir)), imageDir };
}

afterEach(() => {
    for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

describe('HerdrTranscript', () => {
    it('pairs tool calls with their results and stores images', () => {
        const { transcript, imageDir } = writeTranscript(
            `{"type":"user","uuid":"u0","isMeta":true,"message":{"role":"user","content":"<local-command-caveat>x</local-command-caveat>"}}`,
            `{"type":"user","uuid":"u1","message":{"role":"user","content":"fix the bug<system-reminder>hidden</system-reminder>"}}`,
            `{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"}]}}`,
            `{"type":"assistant","uuid":"a2","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls -la","description":"List files"}}]}}`,
            `{"type":"attachment","uuid":"x"}`,
            `{"type":"user","uuid":"u2","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"a.txt"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"${PIXEL}"}}]}]}}`,
            `{"type":"assistant","uuid":"a3","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"sub agent"}]}}`,
            `{"type":"assistant","uuid":"a4","message":{"role":"assistant","content":[{"type":"text","text":"Done **ok**"}]}}`,
            `{"type":"user","uuid":"u3","message":{"role":"user","content":"<command-name>/model</command-name><command-args>opus</command-args>"}}`
        );
        const page = transcript.readBefore(-1, 100);
        expect(page.items.map(i => i.kind).join(',')).toBe('user,thinking,tool,assistant,notice');
        expect(page.items[0].text).toBe('fix the bug');
        const tool = page.items[2].tool!;
        expect(tool.done).toBe(true);
        expect(tool.result).toBe('a.txt');
        expect(tool.summary).toBe('List files');
        expect(tool.result_images).toHaveLength(1);
        const name = tool.result_images![0].url.slice(HERDR_IMAGE_PREFIX.length);
        expect(fs.existsSync(path.join(imageDir, name))).toBe(true);
        expect(page.items[4].text).toBe('/model opus');
        expect(page.start).toBe(0);
    });

    it('follows appends and re-emits a call when its result arrives', () => {
        const { transcript } = writeTranscript(
            `{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/x/y.go"}}]}}`
        );
        const tools = new Map<string, HerdrChatItem>();
        const first = transcript.readFrom(0, tools);
        expect(first.items).toHaveLength(1);
        expect(first.items[0].tool!.done).toBe(false);

        fs.appendFileSync(
            transcript.path,
            `{"type":"user","uuid":"u1","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"package y"}]}}\n` +
                `{"type":"assistant","uuid":"a2","message":{"role":"assistant","content":[{"type":"text","text":"partial` // not finished yet
        );
        const second = transcript.readFrom(first.offset, tools);
        expect(second.items).toHaveLength(1);
        expect(second.items[0].id).toBe('a1');
        expect(second.items[0].tool!.done).toBe(true);
        expect(second.items[0].tool!.result).toBe('package y');
        // The item sent the first time is a copy, not changed after the fact.
        expect(first.items[0].tool!.done).toBe(false);

        fs.appendFileSync(transcript.path, `"}]}}\n`);
        const third = transcript.readFrom(second.offset, tools);
        expect(third.items).toHaveLength(1);
        expect(third.items[0].text).toBe('partial');
    });

    it('reads pages backwards from the end', () => {
        const lines = Array.from(
            { length: 30 },
            (_, i) =>
                `{"type":"assistant","uuid":"a${'x'.repeat(i)}","message":{"role":"assistant","content":[{"type":"text","text":"${'y'.repeat(200_000)}"}]}}`
        );
        const { transcript } = writeTranscript(...lines);
        const page = transcript.readBefore(-1, 5);
        expect(page.start).toBeGreaterThan(0);
        expect(page.items.length).toBeGreaterThanOrEqual(5);
        expect(page.items.length).toBeLessThan(30);
        const prev = transcript.readBefore(page.start, 100);
        expect(prev.start).toBe(0);
        expect(prev.items.length + page.items.length).toBe(30);
    });

    it('rejects session ids that could escape the projects folder', () => {
        expect(validSessionId('../../etc')).toBe(false);
        expect(validSessionId('2a184e99-29cd-41e0-9adf-62910c2de46b')).toBe(true);
        expect(findClaudeTranscript('../../etc/passwd', '/tmp')).toBeNull();
    });

    it('finds a transcript by the encoded cwd or by searching', () => {
        const home = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-home-'));
        dirs.push(home);
        const id = '2a184e99-29cd-41e0-9adf-62910c2de46b';
        const project = path.join(home, '.claude', 'projects', '-Users-me-my-app');
        fs.mkdirSync(project, { recursive: true });
        fs.writeFileSync(path.join(project, id + '.jsonl'), '');
        expect(findClaudeTranscript(id, '/Users/me/my_app', home)).toBe(path.join(project, id + '.jsonl'));
        expect(findClaudeTranscript(id, '/elsewhere', home)).toBe(path.join(project, id + '.jsonl'));
        expect(findClaudeTranscript('ffff', '/elsewhere', home)).toBeNull();
    });
});
