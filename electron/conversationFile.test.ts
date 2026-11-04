import { describe, expect, it } from 'vitest';
import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { conversationFileNote, conversationTranscript, writeConversationFile } from './conversationFile';

const msg = (role: string, text: string, createdAt?: string) => ({ createdAt, message: { role, parts: [{ type: 'text', text }] } });

describe('conversationFile', () => {
    it('keeps the whole text of user and assistant messages, oldest first', () => {
        const long = 'x'.repeat(2000);
        const out = conversationTranscript([
            msg('user', 'hi', '2026-11-04T07:00:00Z'),
            { message: { role: 'tool', parts: [{ type: 'text', text: 'noise' }] } },
            msg('user', '[System Event - CronJob x] run'),
            msg('assistant', long),
        ]);
        expect(out).toContain('## user · 2026-11-04T07:00:00Z\n\nhi');
        expect(out).toContain(long);
        expect(out).not.toContain('noise');
        expect(out).not.toContain('CronJob');
        expect(out.indexOf('hi')).toBeLessThan(out.indexOf(long));
    });

    it('writes a readable file, sweeps week-old ones, and names it in the note', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'convfile-'));
        const stale = path.join(dir, 'old.md');
        fs.writeFileSync(stale, 'old');
        const week = 8 * 24 * 60 * 60 * 1000;
        fs.utimesSync(stale, new Date(Date.now() - week), new Date(Date.now() - week));
        const file = writeConversationFile(dir, 'main/1', [msg('user', '我好困'), msg('assistant', '睡吧')])!;
        expect(path.dirname(file)).toBe(dir);
        expect(path.basename(file)).toMatch(/^main_1-\d+\.md$/);
        expect(fs.readFileSync(file, 'utf8')).toContain('我好困');
        expect(fs.existsSync(stale)).toBe(false);
        expect(conversationFileNote(file)).toContain(file);
        expect(writeConversationFile(dir, 'empty', [])).toBeNull();
    });

    it('masks credentials and takes a stable name', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'convfile-'));
        const key = 'sk-ant-' + 'a1B2c3D4e5F6g7H8i9J0k1L2m3N4';
        const file = writeConversationFile(dir, 'main', [msg('user', `my key is ${key}`)], 1, 'main-run1')!;
        expect(path.basename(file)).toBe('main-run1.md');
        const body = fs.readFileSync(file, 'utf8');
        expect(body).not.toContain(key);
        expect(body).toContain('redacted');
    });
});
