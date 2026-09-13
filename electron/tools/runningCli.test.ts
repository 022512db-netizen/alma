import { afterEach, describe, expect, it, vi } from 'vitest';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { mkdtemp, mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { tmpdir } from 'node:os';
import { bindRunningCli, runningCliWrappers } from './runningCli';

const run = promisify(execFile);
const roots: string[] = [];
afterEach(async () => {
    vi.restoreAllMocks();
    await Promise.all(roots.splice(0).map(root => rm(root, { recursive: true, force: true })));
});
describe('CLI ownership follows the running Alma, not a global installation', () => {
    it('executes its own source after a startup-style PATH reset and preserves arbitrary arguments', async () => {
        const root = await mkdtemp(path.join(tmpdir(), "alma-cli-owner-'"));
        roots.push(root);
        const current = path.join(root, 'running');
        const installed = path.join(root, 'old');
        await mkdir(current);
        await mkdir(installed);
        const source = path.join(root, "source ' alma.mjs");
        await writeFile(source, 'console.log(JSON.stringify(process.argv.slice(2)))');
        const old = '#!/bin/sh\nprintf "STALE CLI\\n"\n';
        await writeFile(path.join(installed, 'alma'), old, { mode: 0o700 });
        await writeFile(path.join(current, 'alma'), runningCliWrappers(process.execPath, source, false).posix, { mode: 0o700 });
        const command = bindRunningCli("alma --full --offset 2 'one two' '$(echo SHOULD_NOT_RUN)'", current, 'bash');
        const result = await run('/bin/bash', ['-c', command], { env: { ...process.env, PATH: installed + ':/usr/bin:/bin' } });
        expect(JSON.parse(result.stdout)).toEqual(['--full', '--offset', '2', 'one two', '$(echo SHOULD_NOT_RUN)']);
        expect(await readFile(path.join(installed, 'alma'), 'utf8')).toBe(old);
    });
    it('only enables Electron Node mode for development and produces bounded Windows wrappers', () => {
        expect(runningCliWrappers('/Applications/Alma.app/Bun', '/Applications/Alma.app/cli/alma', false).posix).not.toContain('ELECTRON_RUN_AS_NODE');
        const wrappers = runningCliWrappers('C:\\Apps\\100% Alma\\Electron.exe', 'C:\\Apps\\cli\\alma', true);
        expect(wrappers.windows).toContain('setlocal\r\nset "ELECTRON_RUN_AS_NODE=1"');
        expect(wrappers.windows).toContain('100%% Alma');
        expect(wrappers.windows).toContain(' %*\r\n');
        expect(bindRunningCli('alma status', "C:\\Test's dir", 'powershell')).toContain("'C:\\Test''s dir;' + $env:PATH");
        expect(bindRunningCli('original command', null, 'bash')).toBe('original command');
    });
});
