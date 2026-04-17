/**
 * Focused Window Probe — "Hummingbird-style" live context capture.
 *
 * On every QuickChat send we want to know **what is on the user's screen
 * right now**, not what some background recorder happened to capture 30
 * seconds ago. The activity-recorder DB is for historical recap (what did
 * I do today); this module is for the present tense.
 *
 * Strategy (macOS):
 *   1. NSWorkspace → frontmost PID + bundle id + app name (via osascript)
 *   2. Browser shortcut path: if it's Chrome/Safari/Arc/Edge/Brave/Vivaldi/
 *      Opera, also pull URL + tab title via AppleScript. The AX tree of
 *      browsers does include rendered DOM text, but URL/title via
 *      AppleScript is cleaner + cheaper.
 *   3. AX tree dump: spawn a tiny Swift helper that calls
 *      AXUIElementCopyAttributeValue on the focused window, walks the tree,
 *      pulls AXValue / AXTitle / AXDescription out of every node, and joins.
 *      Includes AXSelectedText separately — what the user has highlighted
 *      is almost always THE relevant context for "what does this mean?".
 *
 * Hard limits: total wall-clock ≤300ms by default; total text ≤8000 chars.
 *
 * Non-darwin platforms: returns null (Windows UIA / Linux AT-SPI hooks
 * would slot in here later).
 */

import { spawn, execFile } from 'child_process';
import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { systemPreferences } from 'electron';

// ── Embedded Swift source ────────────────────────────────────

const PROBE_SWIFT_SOURCE = `
import AppKit
import ApplicationServices
import Foundation

// Per-call total budget (chars). Walk stops once we've collected this many.
let TEXT_BUDGET = 8000
// Hard cap on AX tree depth — VS Code / browsers nest very deep.
let MAX_DEPTH = 30
// Cap children per node — some panels list hundreds of siblings.
let MAX_CHILDREN_PER_NODE = 80

func axStringAttr(_ el: AXUIElement, _ name: String) -> String? {
    var v: AnyObject?
    let r = AXUIElementCopyAttributeValue(el, name as CFString, &v)
    if r != .success { return nil }
    if let s = v as? String { return s }
    return nil
}

func axChildren(_ el: AXUIElement) -> [AXUIElement] {
    var v: AnyObject?
    let r = AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &v)
    if r != .success { return [] }
    return (v as? [AXUIElement]) ?? []
}

func axElementAttr(_ el: AXUIElement, _ name: String) -> AXUIElement? {
    var v: AnyObject?
    let r = AXUIElementCopyAttributeValue(el, name as CFString, &v)
    if r != .success { return nil }
    return (v as! AXUIElement?)
}

// Best-effort "primary text" of one node — value > title > description.
func nodeText(_ el: AXUIElement) -> String? {
    if let v = axStringAttr(el, kAXValueAttribute as String), !v.isEmpty { return v }
    if let t = axStringAttr(el, kAXTitleAttribute as String), !t.isEmpty { return t }
    if let d = axStringAttr(el, kAXDescriptionAttribute as String), !d.isEmpty { return d }
    return nil
}

func walk(_ el: AXUIElement, depth: Int, budget: inout Int, out: inout [String]) {
    if budget <= 0 { return }
    if depth > MAX_DEPTH { return }

    if let txt = nodeText(el) {
        // Squeeze whitespace lightly without losing line structure.
        let squeezed = txt.replacingOccurrences(of: "\\t", with: " ")
        let take = min(squeezed.count, budget)
        if take > 0 {
            out.append(String(squeezed.prefix(take)))
            budget -= take
            if budget <= 0 { return }
        }
    }

    let children = axChildren(el)
    for (i, c) in children.enumerated() {
        if i >= MAX_CHILDREN_PER_NODE { break }
        walk(c, depth: depth + 1, budget: &budget, out: &out)
        if budget <= 0 { return }
    }
}

func jsonEscape(_ s: String) -> String {
    var out = ""
    for ch in s.unicodeScalars {
        switch ch {
        case "\\\\": out += "\\\\\\\\"
        case "\\"":  out += "\\\\\\""
        case "\\n":  out += "\\\\n"
        case "\\r":  out += "\\\\r"
        case "\\t":  out += "\\\\t"
        case let c where c.value < 0x20:
            out += String(format: "\\\\u%04x", c.value)
        default:
            out.unicodeScalars.append(ch)
        }
    }
    return out
}

// Argv: probe <pid>
guard CommandLine.arguments.count > 1, let pid = pid_t(CommandLine.arguments[1]) else {
    fputs("usage: probe <pid>\\n", stderr)
    exit(2)
}

let appEl = AXUIElementCreateApplication(pid)

// Focused window of that app
guard let window = axElementAttr(appEl, kAXFocusedWindowAttribute as String) else {
    print("{\\"ok\\":false,\\"reason\\":\\"no_focused_window\\"}")
    exit(0)
}

let windowTitle = axStringAttr(window, kAXTitleAttribute as String) ?? ""

// Selected text (if a focused element has one)
var selectedText = ""
if let focused = axElementAttr(window, kAXFocusedUIElementAttribute as String) {
    if let s = axStringAttr(focused, kAXSelectedTextAttribute as String), !s.isEmpty {
        selectedText = s
    }
}

var budget = TEXT_BUDGET
var lines: [String] = []
walk(window, depth: 0, budget: &budget, out: &lines)
let truncated = budget <= 0
let text = lines.joined(separator: "\\n")

// Output
print("{\\"ok\\":true,\\"windowTitle\\":\\"" + jsonEscape(windowTitle) +
      "\\",\\"selectedText\\":\\"" + jsonEscape(selectedText) +
      "\\",\\"text\\":\\"" + jsonEscape(text) +
      "\\",\\"truncated\\":" + (truncated ? "true" : "false") + "}")
`;

// ── Browser AppleScript helpers (same set as activityRecorderService) ───

const CHROMIUM_TAB_SCRIPT = (appName: string): string => `
tell application "${appName}"
    if it is running then
        try
            set activeTab to active tab of front window
            set tabUrl to URL of activeTab
            set tabTitle to title of activeTab
            return tabUrl & tab & tabTitle
        on error
            return ""
        end try
    end if
end tell
return ""
`;

const SAFARI_TAB_SCRIPT = `
tell application "Safari"
    if it is running then
        try
            set currentTab to current tab of front window
            return (URL of currentTab) & tab & (name of currentTab)
        on error
            return ""
        end try
    end if
end tell
return ""
`;

function browserScriptFor(bundleId: string): string | null {
    switch (bundleId) {
        case 'com.google.Chrome':
            return CHROMIUM_TAB_SCRIPT('Google Chrome');
        case 'com.google.Chrome.canary':
            return CHROMIUM_TAB_SCRIPT('Google Chrome Canary');
        case 'com.google.Chrome.beta':
            return CHROMIUM_TAB_SCRIPT('Google Chrome Beta');
        case 'com.microsoft.edgemac':
            return CHROMIUM_TAB_SCRIPT('Microsoft Edge');
        case 'com.brave.Browser':
            return CHROMIUM_TAB_SCRIPT('Brave Browser');
        case 'com.brave.Browser.beta':
            return CHROMIUM_TAB_SCRIPT('Brave Browser Beta');
        case 'company.thebrowser.Browser':
            return CHROMIUM_TAB_SCRIPT('Arc');
        case 'com.thebrowser.dia':
            return CHROMIUM_TAB_SCRIPT('Dia');
        case 'com.vivaldi.Vivaldi':
            return CHROMIUM_TAB_SCRIPT('Vivaldi');
        case 'com.operasoftware.Opera':
            return CHROMIUM_TAB_SCRIPT('Opera');
        case 'com.apple.Safari':
            return SAFARI_TAB_SCRIPT;
        default:
            return null;
    }
}

const FRONTMOST_SCRIPT = `
tell application "System Events"
    set frontApp to first application process whose frontmost is true
    set appName to name of frontApp
    set appPid to unix id of frontApp
    set appBundle to bundle identifier of frontApp
end tell
return (appPid as text) & tab & appBundle & tab & appName
`;

// ── Helper: spawn with timeout ──────────────────────────────

function spawnWithTimeout(
    cmd: string,
    args: string[],
    stdin: string | null,
    timeoutMs: number
): Promise<{ code: number; stdout: string; stderr: string; timedOut: boolean }> {
    return new Promise(resolve => {
        const child = spawn(cmd, args);
        let stdout = '';
        let stderr = '';
        let timedOut = false;
        const timer = setTimeout(() => {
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
        child.on('error', () => {
            clearTimeout(timer);
            resolve({ code: -1, stdout, stderr, timedOut });
        });
        child.on('close', code => {
            clearTimeout(timer);
            resolve({ code: code ?? -1, stdout, stderr, timedOut });
        });
        if (stdin != null) {
            try {
                child.stdin?.write(stdin);
                child.stdin?.end();
            } catch {
                /* ignore broken pipe */
            }
        }
    });
}

function runOsascript(script: string, timeoutMs: number): Promise<string> {
    return spawnWithTimeout('/usr/bin/osascript', ['-e', script], null, timeoutMs).then(r => {
        if (r.code === 0 && !r.timedOut) return r.stdout.trim();
        return '';
    });
}

// ── Lazy Swift compilation ──────────────────────────────────

let cachedBinaryPath: string | null = null;
let compilingPromise: Promise<string | null> | null = null;

function probeBinaryPath(): string {
    return path.join(os.homedir(), '.alma', 'cache', 'focused-window-probe', 'probe');
}

async function ensureProbeBinary(): Promise<string | null> {
    if (process.platform !== 'darwin') return null;
    if (cachedBinaryPath && fs.existsSync(cachedBinaryPath)) return cachedBinaryPath;

    if (compilingPromise) return compilingPromise;
    compilingPromise = (async () => {
        const target = probeBinaryPath();
        try {
            fs.mkdirSync(path.dirname(target), { recursive: true });
            const sourcePath = path.join(path.dirname(target), 'probe.swift');
            // Only rewrite source if missing or stale.
            let needsCompile = !fs.existsSync(target);
            if (!fs.existsSync(sourcePath) || fs.readFileSync(sourcePath, 'utf8') !== PROBE_SWIFT_SOURCE) {
                fs.writeFileSync(sourcePath, PROBE_SWIFT_SOURCE);
                needsCompile = true;
            }
            if (!needsCompile) {
                cachedBinaryPath = target;
                return target;
            }
            await new Promise<void>((resolve, reject) => {
                execFile('/usr/bin/swiftc', ['-O', '-o', target, sourcePath], { timeout: 30_000 }, (err, _stdout, stderr) => {
                    if (err) {
                        console.error('[focusedWindowProbe] swiftc failed:', stderr);
                        reject(err);
                    } else resolve();
                });
            });
            cachedBinaryPath = target;
            return target;
        } catch (err) {
            console.error('[focusedWindowProbe] compile failed:', err);
            return null;
        } finally {
            compilingPromise = null;
        }
    })();
    return compilingPromise;
}

// ── Public API ──────────────────────────────────────────────

export interface ProbeOptions {
    /** Total wall-clock budget. Default 300ms. */
    timeoutMs?: number;
    /** Maximum chars in the rendered markdown snippet. Default 5000. */
    maxChars?: number;
}

export interface ProbeResult {
    app: { name: string | null; bundleId: string | null; pid: number | null };
    windowTitle: string | null;
    /** Browser tab URL (only when frontmost is a known browser). */
    url: string | null;
    /** Selected text in the focused window (if any). */
    selectedText: string;
    /** Joined AX-tree text dump (already capped Swift-side). */
    text: string;
    /** True if Swift hit its budget cap. */
    truncated: boolean;
    /** Where the data came from. */
    source: 'ax' | 'browser' | 'partial' | 'empty';
    /** True iff macOS reports Alma is NOT trusted for AX. The probe still runs
     *  (browser AppleScript path can succeed independently) — this just tells
     *  callers "if you wanted AX content and got nothing, this is why". */
    permissionDenied: boolean;
    /** Time spent in the probe pipeline. */
    durationMs: number;
}

/**
 * Live-capture the focused window's content. Returns null on non-macOS.
 * Always resolves within ~timeoutMs; never throws.
 */
export async function probeFocusedWindow(opts: ProbeOptions = {}): Promise<ProbeResult | null> {
    if (process.platform !== 'darwin') return null;

    const timeoutMs = opts.timeoutMs ?? 300;
    const start = Date.now();
    const remaining = (): number => Math.max(20, timeoutMs - (Date.now() - start));

    // Trust check is sub-millisecond and never prompts.
    let permissionDenied = false;
    try {
        permissionDenied = !systemPreferences.isTrustedAccessibilityClient(false);
    } catch {
        /* ignore on non-macOS / older Electron */
    }

    // 1. Frontmost via System Events
    let pid: number | null = null;
    let bundleId: string | null = null;
    let appName: string | null = null;
    try {
        const frontmost = await runOsascript(FRONTMOST_SCRIPT, Math.min(150, remaining()));
        if (frontmost) {
            const parts = frontmost.split('\t');
            const p = parseInt(parts[0] ?? '', 10);
            if (!Number.isNaN(p)) pid = p;
            bundleId = (parts[1] ?? '').trim() || null;
            appName = (parts[2] ?? '').trim() || null;
        }
    } catch {
        /* fall through with nulls */
    }

    if (pid == null) {
        return {
            app: { name: appName, bundleId, pid: null },
            windowTitle: null,
            url: null,
            selectedText: '',
            text: '',
            truncated: false,
            source: 'empty',
            permissionDenied,
            durationMs: Date.now() - start,
        };
    }

    // 2. In parallel: Swift AX dump + (if browser) tab URL via AppleScript.
    const browserScript = bundleId ? browserScriptFor(bundleId) : null;
    const probeBinary = await ensureProbeBinary();

    const tasks: Array<Promise<unknown>> = [];

    let axJson: string = '';
    if (probeBinary) {
        tasks.push(
            spawnWithTimeout(probeBinary, [String(pid)], null, remaining()).then(r => {
                if (r.code === 0 && !r.timedOut) axJson = r.stdout.trim();
            })
        );
    }

    let url: string | null = null;
    let browserTitle: string | null = null;
    if (browserScript) {
        tasks.push(
            runOsascript(browserScript, Math.min(200, remaining())).then(out => {
                if (!out) return;
                const tab = (out.split('\n')[0] ?? '').trim();
                const sep = tab.indexOf('\t');
                const u = sep >= 0 ? tab.slice(0, sep).trim() : tab.trim();
                const t = sep >= 0 ? tab.slice(sep + 1).trim() : '';
                if (u && /^https?:\/\//.test(u)) {
                    url = u;
                    browserTitle = t || null;
                }
            })
        );
    }

    await Promise.all(tasks);

    // 3. Parse Swift JSON output
    let windowTitle: string | null = null;
    let selectedText = '';
    let text = '';
    let truncated = false;
    let axOk = false;
    if (axJson) {
        try {
            const obj = JSON.parse(axJson) as { ok: boolean; windowTitle?: string; selectedText?: string; text?: string; truncated?: boolean };
            if (obj.ok) {
                axOk = true;
                windowTitle = (obj.windowTitle ?? '').trim() || null;
                selectedText = (obj.selectedText ?? '').trim();
                text = (obj.text ?? '').trim();
                truncated = !!obj.truncated;
            }
        } catch {
            /* malformed JSON — leave defaults */
        }
    }

    // Browser title is usually richer than AXTitle of the window.
    if (browserTitle) windowTitle = browserTitle;

    let source: ProbeResult['source'];
    if (axOk && text.length > 0) source = url ? 'browser' : 'ax';
    else if (url) source = 'browser';
    else if (axOk) source = 'partial';
    else source = 'empty';

    // Cap final rendered length conservatively. The Swift side already caps
    // at 8k; renderer's job is to cap the markdown that hits the model.
    const maxChars = opts.maxChars ?? 5000;
    if (text.length > maxChars) {
        text = text.slice(0, maxChars) + '\n…[truncated]';
        truncated = true;
    }

    return {
        app: { name: appName, bundleId, pid },
        windowTitle,
        url,
        selectedText,
        text,
        truncated,
        source,
        permissionDenied,
        durationMs: Date.now() - start,
    };
}

/**
 * Render the probe result into the markdown block we prepend to the user
 * message. Returns null when the probe carried no useful signal — caller
 * should skip injection in that case.
 */
export function renderProbeAsMarkdown(probe: ProbeResult): string | null {
    if (probe.source === 'empty' && !probe.app.name) return null;

    const lines: string[] = [];
    lines.push('## Right now (live from focused window)');
    if (probe.app.name) {
        lines.push(`- **App**: ${probe.app.name}${probe.app.bundleId ? ` \`(${probe.app.bundleId})\`` : ''}`);
    }
    if (probe.windowTitle) lines.push(`- **Window**: ${probe.windowTitle}`);
    if (probe.url) lines.push(`- **URL**: ${probe.url}`);
    if (probe.selectedText) {
        const sel = probe.selectedText.slice(0, 800).replace(/\s+/g, ' ');
        lines.push(`- **Selected text**: ${sel}${probe.selectedText.length > 800 ? '…' : ''}`);
    }
    if (probe.text) {
        lines.push('', '### Visible content', '```text', probe.text, '```');
    }
    if (probe.source === 'empty') return null;

    lines.push('');
    lines.push("_(Captured live at message send. Use only when relevant to the user's question; don't echo it back unnecessarily.)_");
    return lines.join('\n');
}
