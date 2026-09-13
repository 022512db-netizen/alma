import { describe, expect, it, vi } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';

const run = promisify(execFile);
const native = process.platform === 'darwin' && process.arch === 'arm64';
describe.skipIf(!native)('actual bundled RTK POSIX shell execution (Mac only)', () => {
    it('executes the actual vendor binary through a Resources path with spaces and an apostrophe, retaining env assignment and isolated tracking', async () => {
        const descriptor = Object.getOwnPropertyDescriptor(process, 'resourcesPath');
        const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-rtk-shell-fixture-'));
        const resourceDir = path.join(directory, "Self App's resources");
        const binary = path.resolve('vendor/rtk/darwin-arm64/rtk');
        try {
            expect(fs.existsSync(binary), 'The actual bundled vendor binary must be present; absence is not a pass.').toBe(true);
            fs.mkdirSync(path.join(resourceDir, 'rtk'), { recursive: true });
            fs.symlinkSync(binary, path.join(resourceDir, 'rtk', 'rtk'));
            const receiverDir = path.join(directory, 'receiver');
            fs.mkdirSync(receiverDir);
            const receiver = path.join(receiverDir, 'git');
            fs.copyFileSync(path.resolve('electron/tools/rtkGitReceiver.fixture.sh'), receiver);
            fs.chmodSync(receiver, 0o700);
            const receipt = path.join(directory, 'env-receipt');
            const repositoryDir = path.join(directory, 'repository');
            await run('/usr/bin/git', ['init', '--quiet', repositoryDir]);
            fs.writeFileSync(path.join(repositoryDir, 'self-fixture.txt'), 'self-fixture\n');
            Object.defineProperty(process, 'resourcesPath', { configurable: true, value: resourceDir });
            vi.resetModules();
            const api = await import('./rtkBridge');
            expect(api.getRtkDir()).toBe(path.join(resourceDir, 'rtk'));
            const command = api.maybeApplyRtk('TASK_LABEL=self-fixture git status --short');
            expect(api.isRtkPrefixed(command)).toBe(true);
            const result = await run('/bin/bash', ['-c', command], {
                cwd: repositoryDir,
                timeout: 20000,
                env: {
                    ...process.env,
                    RTK_DB_PATH: path.join(directory, 'tracking.db'),
                    PATH: `${receiverDir}${path.delimiter}${process.env.PATH || ''}`,
                    ALMA_RTK_TEST_RECEIPT: receipt,
                },
            });
            expect(result.stderr).not.toContain('command not found');
            expect(result.stdout).toContain('self-fixture.txt');
            expect(fs.readFileSync(receipt, 'utf8')).toBe('self-fixture\n');
        } finally {
            if (descriptor) Object.defineProperty(process, 'resourcesPath', descriptor);
            else delete (process as unknown as { resourcesPath?: string }).resourcesPath;
            fs.rmSync(directory, { recursive: true, force: true });
        }
    }, 30000);
});
