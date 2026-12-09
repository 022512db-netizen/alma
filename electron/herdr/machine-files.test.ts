import { execFileSync } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { machineListScript, machineReadScript, parseMachineList } from './machine-files';

function sh(line: string): { code: number; out: Buffer } {
    try {
        return { code: 0, out: execFileSync('/bin/sh', ['-c', line]) };
    } catch (e) {
        const err = e as { status: number; stdout: Buffer };
        return { code: err.status, out: err.stdout };
    }
}

describe('machine files', () => {
    it('lists a folder folders first, hidden and odd names intact, and reads a file', () => {
        const d = fs.mkdtempSync(path.join(os.tmpdir(), 'mf-'));
        for (const f of ['b.txt', 'A.md', '.env', "it's a file"]) fs.writeFileSync(path.join(d, f), `hello ${f}`);
        fs.mkdirSync(path.join(d, 'src'));
        const r = sh(machineListScript(d));
        expect(r.code).toBe(0);
        expect(parseMachineList(r.out)).toEqual([
            { name: 'src', dir: true },
            { name: '.env', dir: false },
            { name: 'A.md', dir: false },
            { name: 'b.txt', dir: false },
            { name: "it's a file", dir: false },
        ]);
        expect(sh(machineListScript(path.join(d, 'nope'))).code).toBe(3);
        const f = sh(machineReadScript(path.join(d, "it's a file"), 100));
        expect(f.code).toBe(0);
        expect(f.out.toString()).toBe("hello it's a file");
        expect(sh(machineReadScript(path.join(d, 'b.txt'), 3)).code).toBe(4);
        expect(sh(machineReadScript(path.join(d, 'src'), 100)).code).toBe(3);
        fs.rmSync(d, { recursive: true, force: true });
    });
});
