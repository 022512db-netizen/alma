import { describe, expect, it } from 'vitest';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { parseStatusLine } from './gitService';

describe('parseStatusLine', () => {
    it('keeps non-ASCII paths and paths with spaces whole', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-git-status-'));
        const git = (...args: string[]) => execFileSync('git', args, { cwd: dir, encoding: 'utf8' });
        git('init', '-q');
        git('-c', 'user.email=a@b.c', '-c', 'user.name=a', 'commit', '-q', '--allow-empty', '-m', 'init');
        fs.writeFileSync(path.join(dir, '品质 说明.md'), 'a');
        git('add', '品质 说明.md');
        fs.writeFileSync(path.join(dir, '未跟踪.txt'), 'b');
        const lines = git('-c', 'core.quotepath=false', 'status', '--porcelain=v2', '-u').split('\n').filter(Boolean);
        const parsed = lines.map(parseStatusLine);
        expect(parsed.map(p => p.staged?.path).filter(Boolean)).toEqual(['品质 说明.md']);
        expect(parsed.map(p => p.unstaged?.path).filter(Boolean)).toEqual(['未跟踪.txt']);
        fs.rmSync(dir, { recursive: true, force: true });
    });
});
