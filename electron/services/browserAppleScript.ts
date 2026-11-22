// Reading the frontmost browser's tab URL + title over AppleScript (macOS).

import { spawn, type ChildProcessWithoutNullStreams } from 'node:child_process';

// Browsers are addressed by bundle id, never by name: a name that does not
// resolve (a renamed or localized app) makes osascript open a "Where is …?"
// chooser, which turns it into a foreground app with a Dock icon under
// Alma's identity. An unknown id just fails with -1728 and shows nothing.
const CHROMIUM_SCRIPT = (bundleId: string): string => `
tell application id "${bundleId}"
    if it is running then
        try
            set activeTab to active tab of front window
            set tabUrl to URL of activeTab
            set tabTitle to title of activeTab
            return tabUrl & (character id 9) & tabTitle
        on error
            return ""
        end try
    end if
end tell
return ""
`;

const SAFARI_SCRIPT = (bundleId: string): string => `
tell application id "${bundleId}"
    if it is running then
        try
            set currentTab to current tab of front window
            set tabUrl to URL of currentTab
            set tabTitle to name of currentTab
            return tabUrl & (character id 9) & tabTitle
        on error
            return ""
        end try
    end if
end tell
return ""
`;

const CHROMIUM_BUNDLE_IDS = new Set([
    'com.google.Chrome',
    'com.google.Chrome.canary',
    'com.google.Chrome.beta',
    'com.google.Chrome.dev',
    'org.chromium.Chromium',
    'com.microsoft.edgemac',
    'com.microsoft.edgemac.Beta',
    'com.microsoft.edgemac.Dev',
    'com.microsoft.edgemac.Canary',
    'com.brave.Browser',
    'com.brave.Browser.beta',
    'com.brave.Browser.nightly',
    'company.thebrowser.Browser',
    'company.thebrowser.dia',
    'com.vivaldi.Vivaldi',
    'com.vivaldi.Vivaldi.snapshot',
    'com.operasoftware.Opera',
    'com.operasoftware.OperaGX',
    'com.openai.atlas',
    'ai.perplexity.comet',
]);

const SAFARI_BUNDLE_IDS = new Set(['com.apple.Safari', 'com.apple.SafariTechnologyPreview']);

/** Browsers whose current tab URL + title AppleScript can read. */
export const SCRIPTABLE_BROWSER_BUNDLE_IDS: ReadonlySet<string> = new Set([...CHROMIUM_BUNDLE_IDS, ...SAFARI_BUNDLE_IDS]);

/**
 * Map a frontmost bundle id to the AppleScript that reads its current tab
 * URL + title. Returns null for non-browser apps (or browsers we don't yet
 * script — feel free to extend).
 */
export function getBrowserAppleScript(bundleId: string): string | null {
    if (CHROMIUM_BUNDLE_IDS.has(bundleId)) return CHROMIUM_SCRIPT(bundleId);
    if (SAFARI_BUNDLE_IDS.has(bundleId)) return SAFARI_SCRIPT(bundleId);
    return null;
}

/**
 * How long one browser poll may run. Long enough for the user to answer the
 * Automation consent prompt ("Alma wants to control …"): killing osascript
 * while that prompt is up takes the prompt down with it, and the next poll
 * would raise it again — a Dock icon flashing every interval.
 */
export const BROWSER_POLL_TIMEOUT_MS = 60_000;

export class AppleScriptTimeoutError extends Error {}

/**
 * Environment for helpers spawned from Alma. LaunchServices registers an
 * unbundled executable under `__CFBundleIdentifier` when it has one, and Alma
 * passes its own id down — so every osascript would check in as Alma.
 */
export function helperEnv(): NodeJS.ProcessEnv {
    const env = { ...process.env };
    delete env.__CFBundleIdentifier;
    return env;
}

/**
 * Long-lived helper that runs AppleScript in-process. One osascript per poll
 * made macOS 27 check a fresh process in under Alma's bundle id every 12
 * seconds, each flashing an Alma icon in the Dock; this helper checks in once,
 * as a background-only process.
 */
export const BROWSER_TAB_SWIFT_SOURCE = `
import Cocoa
import Foundation

// Background-only, like the input monitor: macOS 27 registers a bare
// executable spawned by Alma under Alma's bundle id, and anything but
// .prohibited can surface as an extra Alma icon in the Dock.
NSApplication.shared.setActivationPolicy(.prohibited)
setbuf(stdout, nil)

func reply(_ obj: [String: Any]) {
    if let data = try? JSONSerialization.data(withJSONObject: obj),
       let line = String(data: data, encoding: .utf8) {
        print(line)
    }
}

// One request per line: a base64 script. One JSON reply per line.
while let line = readLine() {
    guard let data = Data(base64Encoded: line),
          let source = String(data: data, encoding: .utf8),
          let script = NSAppleScript(source: source) else {
        reply(["ok": false, "code": 0, "error": "bad request"])
        continue
    }
    var info: NSDictionary?
    let result = script.executeAndReturnError(&info)
    if let info = info {
        let code = (info[NSAppleScript.errorNumber] as? Int) ?? 0
        let message = (info[NSAppleScript.errorMessage] as? String) ?? "AppleScript error"
        reply(["ok": false, "code": code, "error": message])
    } else {
        reply(["ok": true, "out": result.stringValue ?? ""])
    }
}
`;

interface PendingScript {
    resolve: (out: string) => void;
    reject: (err: Error) => void;
    timer: NodeJS.Timeout;
}

/** Drives a compiled BROWSER_TAB_SWIFT_SOURCE binary, one script at a time. */
export class AppleScriptHelper {
    private proc: ChildProcessWithoutNullStreams | null = null;
    private buffer = '';
    private pending: PendingScript | null = null;

    constructor(private readonly binaryPath: string) {}

    run(script: string, timeoutMs: number): Promise<string> {
        if (this.pending) return Promise.reject(new Error('AppleScript helper is busy'));
        const proc = this.ensureProcess();
        return new Promise((resolve, reject) => {
            const timer = setTimeout(() => {
                // Stuck on UI (a consent prompt): the process is unusable
                // until it returns, so drop it and start fresh next time.
                this.settle(new AppleScriptTimeoutError(`AppleScript timed out after ${timeoutMs}ms`));
                this.stop();
            }, timeoutMs);
            this.pending = { resolve, reject, timer };
            proc.stdin.write(`${Buffer.from(script, 'utf-8').toString('base64')}\n`);
        });
    }

    stop(): void {
        const proc = this.proc;
        this.proc = null;
        this.buffer = '';
        if (!proc) return;
        try {
            proc.kill('SIGKILL');
        } catch {
            /* already exited */
        }
    }

    private ensureProcess(): ChildProcessWithoutNullStreams {
        if (this.proc) return this.proc;
        const proc = spawn(this.binaryPath, [], { env: helperEnv() });
        proc.stdout.on('data', (chunk: Buffer) => {
            if (this.proc !== proc) return;
            this.buffer += chunk.toString('utf-8');
            const lines = this.buffer.split('\n');
            this.buffer = lines.pop() ?? '';
            for (const line of lines) this.handleLine(line);
        });
        proc.stderr.on('data', (chunk: Buffer) => {
            const msg = chunk.toString('utf-8').trim();
            if (msg) console.error('[AppleScriptHelper] stderr:', msg);
        });
        proc.stdin.on('error', () => {
            /* the helper died mid-write; its exit handler rejects the request */
        });
        proc.on('error', err => {
            if (this.proc === proc) this.proc = null;
            this.settle(err);
        });
        proc.on('exit', code => {
            if (this.proc !== proc) return;
            this.proc = null;
            this.settle(new Error(`AppleScript helper exited (${code})`));
        });
        this.proc = proc;
        return proc;
    }

    private handleLine(line: string): void {
        const trimmed = line.trim();
        if (!trimmed) return;
        let reply: { ok?: boolean; out?: string; code?: number; error?: string };
        try {
            reply = JSON.parse(trimmed);
        } catch {
            return; // not a reply line
        }
        if (reply.ok) this.settle(null, (reply.out ?? '').trim());
        else this.settle(new Error(`${reply.error ?? 'AppleScript error'} (${reply.code ?? 0})`));
    }

    private settle(err: Error | null, out = ''): void {
        const pending = this.pending;
        if (!pending) return;
        this.pending = null;
        clearTimeout(pending.timer);
        if (err) pending.reject(err);
        else pending.resolve(out);
    }
}

export function runAppleScript(script: string, timeoutMs: number): Promise<string> {
    return new Promise((resolve, reject) => {
        const child = spawn('/usr/bin/osascript', ['-e', script], { env: helperEnv() });
        let stdout = '';
        let stderr = '';
        let timedOut = false;
        const killer = setTimeout(() => {
            timedOut = true;
            try {
                child.kill('SIGKILL');
            } catch {
                /* already exited */
            }
        }, timeoutMs);
        child.stdout.on('data', (c: Buffer) => {
            stdout += c.toString();
        });
        child.stderr.on('data', (c: Buffer) => {
            stderr += c.toString();
        });
        child.on('error', err => {
            clearTimeout(killer);
            reject(err);
        });
        child.on('close', code => {
            clearTimeout(killer);
            if (timedOut) reject(new AppleScriptTimeoutError(`osascript timed out after ${timeoutMs}ms`));
            else if (code === 0) resolve(stdout.trim());
            else reject(new Error(stderr.trim() || `osascript exited ${code}`));
        });
    });
}
