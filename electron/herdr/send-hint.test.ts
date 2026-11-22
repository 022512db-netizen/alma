import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { removeSendSkill, SEND_HINT, withSendHint } from './send-hint';

const home = () => fs.mkdtempSync(path.join(os.tmpdir(), 'send-hint-'));

describe('send hint', () => {
    it('goes on the command line of the agents that take one', () => {
        const h = home();
        expect(withSendHint('claude', [], h, {})).toEqual(['--append-system-prompt', SEND_HINT]);
        expect(withSendHint('claude', ['--model', 'opus'], h, {})).toEqual(['--model', 'opus', '--append-system-prompt', SEND_HINT]);
        expect(withSendHint('pi', [], h, {})).toEqual(['--append-system-prompt', SEND_HINT]);
        expect(withSendHint('codex', [], h, {})).toEqual(['-c', `developer_instructions=${JSON.stringify(SEND_HINT)}`]);
        expect(withSendHint('omp', ['x'], h, {})).toEqual(['x']);
    });

    it("never replaces the user's own prompt", () => {
        const h = home();
        expect(withSendHint('claude', ['--append-system-prompt', 'mine'], h, {})).toEqual(['--append-system-prompt', 'mine']);
        expect(withSendHint('claude', ['--system-prompt=mine'], h, {})).toEqual(['--system-prompt=mine']);
        fs.mkdirSync(path.join(h, '.codex'));
        fs.writeFileSync(path.join(h, '.codex', 'config.toml'), 'developer_instructions = "mine"\n');
        expect(withSendHint('codex', [], h, {})).toEqual([]);
        expect(withSendHint('codex', ['resume', 'abc'], home(), {})).toEqual(['resume', 'abc']);
        fs.mkdirSync(path.join(h, '.pi', 'agent'), { recursive: true });
        fs.writeFileSync(path.join(h, '.pi', 'agent', 'APPEND_SYSTEM.md'), 'mine');
        expect(withSendHint('pi', [], h, {})).toEqual([]);
    });

    it('takes back the skill 0.4.997 wrote, and nothing the user owns', () => {
        const h = home();
        const ours = path.join(h, '.claude', 'skills', 'alma-send-file');
        const theirs = path.join(h, '.codex', 'skills', 'alma-send-file');
        fs.mkdirSync(ours, { recursive: true });
        fs.mkdirSync(theirs, { recursive: true });
        fs.writeFileSync(path.join(ours, 'SKILL.md'), '---\nname: alma-send-file\n---\n<!-- alma-managed-skill: Alma keeps this file up to date. -->\n');
        fs.writeFileSync(path.join(theirs, 'SKILL.md'), '---\nname: alma-send-file\n---\nmine');
        expect(removeSendSkill(h, {})).toEqual([path.join(ours, 'SKILL.md')]);
        expect(fs.existsSync(ours)).toBe(false);
        expect(fs.existsSync(path.join(h, '.claude', 'skills'))).toBe(true);
        expect(fs.readFileSync(path.join(theirs, 'SKILL.md'), 'utf8')).toContain('mine');
    });
});
