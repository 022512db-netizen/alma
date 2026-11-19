import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { FIND_RUNTIME } from './findRuntime';

// The machine's own node must not answer for the fake host: these are the
// candidates outside $HOME, which the snippet checks before the user's shell.
const SYSTEM_CANDIDATES = ['/usr/local/bin/node', '/opt/homebrew/bin/node', '/home/linuxbrew/.linuxbrew/bin/node', '/snap/bin/node'];
const systemNode = SYSTEM_CANDIDATES.some(c => fs.existsSync(c));

let root: string;
let home: string;
let bin: string;

function exe(file: string, body: string): string {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
    return file;
}

/** Runs the snippet as `sh -c` on the fake host and returns RUNTIME. */
function findRuntime(shell?: string): string {
    return execFileSync('/bin/sh', ['-c', `${FIND_RUNTIME}; printf %s "$RUNTIME"`], {
        env: { HOME: home, PATH: bin, ...(shell ? { SHELL: shell } : {}) },
        encoding: 'utf8',
    });
}

beforeEach(() => {
    root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'alma-findrt-')));
    home = path.join(root, 'home');
    bin = path.join(root, 'bin');
    fs.mkdirSync(home);
    fs.mkdirSync(bin);
    // Only what the snippet itself calls, so no node of the test machine is on PATH.
    for (const tool of ['sed', 'tail']) {
        const where = execFileSync('/bin/sh', ['-c', `command -v ${tool}`], { encoding: 'utf8' }).trim();
        fs.symlinkSync(where, path.join(bin, tool));
    }
});

afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
});

describe('FIND_RUNTIME', () => {
    it('takes node from PATH first', () => {
        const node = exe(path.join(bin, 'node'), 'exit 0');
        expect(findRuntime()).toBe(node);
    });

    it("takes Debian's nodejs when there is no node", () => {
        const nodejs = exe(path.join(bin, 'nodejs'), 'exit 0');
        expect(findRuntime()).toBe(nodejs);
    });

    it('finds the newest nvm node in $HOME', () => {
        exe(path.join(home, '.nvm/versions/node/v18.20.0/bin/node'), 'exit 0');
        const newest = exe(path.join(home, '.nvm/versions/node/v22.11.0/bin/node'), 'exit 0');
        expect(findRuntime()).toBe(newest);
    });

    it.skipIf(systemNode)('reports none when there is none', () => {
        const shell = exe(path.join(root, 'shell'), 'eval "$2"');
        expect(findRuntime(shell)).toBe('');
        expect(findRuntime()).toBe('');
    });

    it.skipIf(systemNode)('asks the interactive shell to run node, past what its rc files print', () => {
        const real = exe(path.join(root, 'custom-nvm/versions/node/v20/bin/node'), 'exit 0');
        // A lazy-loading nvm: `node` is a shell function, so `command -v node`
        // says "node"; running it gives the real binary's execPath.
        const shell = exe(path.join(root, 'shell'), `echo "Welcome to the host"; printf 'no newline'; node() { [ "$1" = -p ] && echo ${real}; }; eval "$2"`);
        expect(findRuntime(shell)).toBe(real);
    });

    it.skipIf(systemNode)('falls back to the interactive-login shell for a PATH set in .bash_profile/.zprofile', () => {
        const real = exe(path.join(root, 'linuxbrew/bin/node'), 'exit 0');
        const profileBin = path.join(root, 'profile-bin');
        exe(path.join(profileBin, 'node'), `[ "$1" = -p ] && echo ${real}`);
        const shell = exe(path.join(root, 'shell'), `[ "$1" = -lic ] && PATH="${profileBin}:$PATH"; eval "$2"`);
        expect(findRuntime(shell)).toBe(real);
    });

    it.skipIf(systemNode)('takes bun from the shell when it has no node', () => {
        const real = exe(path.join(root, 'bun-home/bin/bun'), 'exit 0');
        const shell = exe(path.join(root, 'shell'), `bun() { [ "$1" = -p ] && echo ${real}; }; eval "$2"`);
        expect(findRuntime(shell)).toBe(real);
    });

    it.skipIf(systemNode)('refuses a relative or missing path from the shell', () => {
        const shell = exe(path.join(root, 'shell'), `node() { echo node; }; bun() { echo /nowhere/bun; }; eval "$2"`);
        expect(findRuntime(shell)).toBe('');
    });

    it('survives the shq() wrapping a remote login shell parses', () => {
        // The daemon's command is `sh -lc <shq(script)>`; it must stay one
        // argument with no backslash a fish single-quoted string would eat.
        expect(FIND_RUNTIME).not.toContain('\\');
    });
});
