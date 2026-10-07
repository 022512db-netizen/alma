import { execFileSync } from 'child_process';
import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { describe, expect, it } from 'vitest';
import { posixCliWrapperContent } from './cli-wrapper';

function runWrapper(content: string, args: string[] = []): { code: number; stdout: string; stderr: string } {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-cli-wrapper-'));
    const file = path.join(dir, 'alma');
    fs.writeFileSync(file, content, { mode: 0o755 });
    try {
        const stdout = execFileSync(file, args, { encoding: 'utf-8', stdio: ['ignore', 'pipe', 'pipe'] });
        return { code: 0, stdout, stderr: '' };
    } catch (err) {
        const e = err as { status: number; stdout: string; stderr: string };
        return { code: e.status, stdout: e.stdout, stderr: e.stderr };
    } finally {
        fs.rmSync(dir, { recursive: true, force: true });
    }
}

describe('posixCliWrapperContent', () => {
    it('execs bun directly outside an AppImage', () => {
        expect(posixCliWrapperContent('/A/bun', '/A/cli/alma')).toBe('#!/bin/bash\nexec "/A/bun" "/A/cli/alma" "$@"\n');
    });

    it('explains a stale AppImage mount instead of a bare ENOENT', () => {
        const content = posixCliWrapperContent(
            '/tmp/.mount_Alma.gone/resources/bun/bun',
            '/tmp/.mount_Alma.gone/resources/cli/alma',
            '/home/u/Apps/Alma.AppImage'
        );
        const result = runWrapper(content, ['status']);
        expect(result.code).toBe(1);
        expect(result.stderr).toContain('Alma is not running');
        expect(result.stderr).toContain('"/home/u/Apps/Alma.AppImage" --ozone-platform=x11');
    });

    it('still runs the CLI while the AppImage is mounted', () => {
        // /bin/echo stands in for bun: the wrapper must forward the CLI path and args.
        const result = runWrapper(posixCliWrapperContent('/bin/echo', '/m/cli/alma', '/home/u/Alma.AppImage'), ['status', 'a b']);
        expect(result.code).toBe(0);
        expect(result.stdout).toBe('/m/cli/alma status a b\n');
    });

    it('escapes shell metacharacters in paths', () => {
        const result = runWrapper(posixCliWrapperContent('/nope/bun', '/nope/cli', '/home/u/$HOME "x"`id`.AppImage'));
        expect(result.stderr).toContain('/home/u/$HOME "x"`id`.AppImage');
    });
});
