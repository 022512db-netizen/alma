/**
 * The computer's clipboard (text), for Remote Screen.
 *
 * Under Electron this is Electron's clipboard. The server the native
 * desktop app runs is headless: its `electron` is a shim whose clipboard
 * reads "" and writes nowhere, so a paste sent from another computer
 * pasted whatever this one already held, and nothing copied here ever went
 * back. Headless, the platform's own tools stand in: pbcopy/pbpaste,
 * PowerShell's Get/Set-Clipboard, wl-copy/wl-paste or xclip. They run
 * asynchronously so a poll never stalls the server.
 */

import { clipboard } from './headless/electron-shim';
import { spawn } from 'node:child_process';

const TOOL_TIMEOUT_MS = 3000;

const headless = () => process.env.ALMA_HEADLESS === '1';

type Tool = { read: [string, string[]]; write: [string, string[]] };

export function clipboardTool(platform: NodeJS.Platform = process.platform, env: NodeJS.ProcessEnv = process.env): Tool {
    switch (platform) {
        case 'darwin':
            return { read: ['pbpaste', []], write: ['pbcopy', []] };
        case 'win32': {
            const ps = (script: string): [string, string[]] => ['powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', script]];
            return {
                read: ps('[Console]::OutputEncoding=[Text.Encoding]::UTF8; $t=Get-Clipboard -Raw; if ($t) { [Console]::Out.Write($t) }'),
                write: ps('[Console]::InputEncoding=[Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())'),
            };
        }
        default:
            if (env.WAYLAND_DISPLAY) {
                return { read: ['wl-paste', ['--no-newline', '--type', 'text']], write: ['wl-copy', ['--type', 'text/plain;charset=utf-8']] };
            }
            return { read: ['xclip', ['-selection', 'clipboard', '-o']], write: ['xclip', ['-selection', 'clipboard', '-i']] };
    }
}

/** pbcopy/pbpaste read and write bytes in the locale's encoding: without a
 *  UTF-8 one (a launchd start has no LANG) Chinese comes out garbled. */
function toolEnv(): NodeJS.ProcessEnv {
    const env = { ...process.env };
    if (!/utf-?8/i.test(env.LC_ALL || env.LC_CTYPE || env.LANG || '')) env.LC_ALL = 'en_US.UTF-8';
    return env;
}

function run([cmd, args]: [string, string[]], input?: string): Promise<string> {
    return new Promise((resolve, reject) => {
        let done = false;
        const finish = (err: Error | null, out = '') => {
            if (done) return;
            done = true;
            clearTimeout(timer);
            if (err) reject(err);
            else resolve(out);
        };
        // A writer's stdout stays shut: xclip and wl-copy leave a child
        // behind to serve the selection, and it must not hold a pipe open.
        const child = spawn(cmd, args, {
            env: toolEnv(),
            stdio: [input === undefined ? 'ignore' : 'pipe', input === undefined ? 'pipe' : 'ignore', 'ignore'],
            windowsHide: true,
        });
        const timer = setTimeout(() => {
            child.kill();
            finish(new Error(`${cmd} timed out`));
        }, TOOL_TIMEOUT_MS);
        const chunks: Buffer[] = [];
        child.stdout?.on('data', (c: Buffer) => chunks.push(c));
        child.on('error', e => finish(e));
        const end = (code: number | null) => finish(code === 0 ? null : new Error(`${cmd} exited with ${code}`), Buffer.concat(chunks).toString('utf8'));
        if (input === undefined) child.on('close', end);
        else {
            child.on('exit', end);
            child.stdin?.on('error', () => undefined);
            child.stdin?.end(input, 'utf8');
        }
    });
}

/** The clipboard's text ("" when it holds none); null when it can't be read. */
export async function readClipboardText(): Promise<string | null> {
    if (!headless()) {
        try {
            return clipboard.readText();
        } catch {
            return null;
        }
    }
    try {
        return await run(clipboardTool().read);
    } catch {
        return null;
    }
}

/** Put text on the clipboard. */
export async function writeClipboardText(text: string): Promise<void> {
    if (!headless()) {
        clipboard.writeText(text);
        return;
    }
    await run(clipboardTool().write, text);
}

/** Whether the clipboard holds Alma's own transient paste (typing that went
 *  in through the clipboard, RemoteControl.swift), when that can be told. */
export function clipboardIsTransient(): boolean {
    if (headless() || process.platform !== 'darwin') return false;
    try {
        return clipboard.has('org.nspasteboard.TransientType');
    } catch {
        return false;
    }
}
