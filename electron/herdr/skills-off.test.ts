import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { syncAgentSkills } from './index';

// A skill turned off on its own is not installed and Alma's copy of it goes; the others stay (Discord: royce).
describe('syncAgentSkills with skills turned off', () => {
    it('installs the rest and takes the turned-off ones away', () => {
        const dir = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'skills-off-')), 'skills');
        fs.mkdirSync(dir, { recursive: true });
        const has = (name: string) => fs.existsSync(path.join(dir, name, 'SKILL.md'));
        syncAgentSkills(true, [dir]);
        expect(has('alma-legion')).toBe(true);
        expect(has('alma-swarm')).toBe(true);
        syncAgentSkills(true, [dir], ['alma-legion', 'alma-swarm']);
        expect(has('alma-legion')).toBe(false);
        expect(has('alma-swarm')).toBe(false);
        expect(has('alma-send-file')).toBe(true);
        expect(has('alma-lead')).toBe(true);
        syncAgentSkills(false, [dir]);
        expect(has('alma-send-file')).toBe(false);
    });
});
