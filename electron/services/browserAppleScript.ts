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
import ApplicationServices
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

// ── Front window over Accessibility ──
// For browsers AppleScript can't read (Kaze and other Electron browsers,
// Firefox, Zen) and for every other app's window title: the focused
// window's title and, in a browser, the URL + title of its page.

func axValue(_ el: AXUIElement, _ name: String) -> AnyObject? {
    var v: AnyObject?
    guard AXUIElementCopyAttributeValue(el, name as CFString, &v) == .success else { return nil }
    return v
}

func axString(_ el: AXUIElement, _ name: String) -> String {
    guard let v = axValue(el, name) else { return "" }
    if let s = v as? String { return s }
    if let u = v as? URL { return u.absoluteString }
    return ""
}

func axElement(_ el: AXUIElement, _ name: String) -> AXUIElement? {
    guard let v = axValue(el, name), CFGetTypeID(v) == AXUIElementGetTypeID() else { return nil }
    return (v as! AXUIElement)
}

func axArea(_ el: AXUIElement) -> Double {
    guard let v = axValue(el, kAXSizeAttribute as String), CFGetTypeID(v) == AXValueGetTypeID() else { return 0 }
    var size = CGSize.zero
    AXValueGetValue(v as! AXValue, .cgSize, &size)
    return Double(size.width * size.height)
}

// A browser is an app that opens https links: Kaze, Firefox and Zen are,
// Slack and VS Code (web views with https pages) are not. Asking
// LaunchServices for those apps can take a minute on a cold or busy Mac,
// far past a request's budget: asked on the request path, every request
// timed out, Alma restarted the helper and the next one asked again, for
// ever. So it is asked here, off the main thread, once at launch and every
// half hour after; until the first answer no app counts as a browser (its
// window title is still read).
let webAppsLock = NSLock()
var webApps: Set<String>? = nil
func refreshWebApps() {
    DispatchQueue.global(qos: .utility).async {
        var found = Set<String>()
        if #available(macOS 12.0, *), let probe = URL(string: "https://example.com") {
            for url in NSWorkspace.shared.urlsForApplications(toOpen: probe) {
                if let id = Bundle(url: url)?.bundleIdentifier { found.insert(id) }
            }
        }
        webAppsLock.lock()
        webApps = found
        webAppsLock.unlock()
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 1800) { refreshWebApps() }
    }
}
refreshWebApps()
func isBrowser(_ bundleId: String) -> Bool {
    webAppsLock.lock()
    defer { webAppsLock.unlock() }
    return webApps?.contains(bundleId) ?? false
}

// One front-window read gets frontWindowBudget in all; each Accessibility
// call axCallTimeout (an app that does not answer is not waited on).
let axCallTimeout: Float = 0.5
let frontWindowBudget: TimeInterval = 1.5
var readDeadline = Date.distantFuture
func pastDeadline() -> Bool { Date() >= readDeadline }

// The page areas of a window, without walking into any page.
func webAreas(_ window: AXUIElement) -> [AXUIElement] {
    var found: [AXUIElement] = []
    var queue: [(AXUIElement, Int)] = [(window, 0)]
    var i = 0
    while i < queue.count && i < 800 && !pastDeadline() {
        let (el, depth) = queue[i]
        i += 1
        if axString(el, kAXRoleAttribute as String) == "AXWebArea" {
            found.append(el)
            continue
        }
        if depth >= 30 { continue }
        for c in (axValue(el, kAXChildrenAttribute as String) as? [AXUIElement]) ?? [] {
            queue.append((c, depth + 1))
        }
    }
    return found
}

func axBool(_ el: AXUIElement, _ name: String) -> Bool {
    (axValue(el, name) as? Bool) ?? false
}

func isPage(_ web: AXUIElement) -> Bool {
    let url = axString(web, "AXURL")
    return url.hasPrefix("http://") || url.hasPrefix("https://")
}

// The web page holding the focused element, when the focus is in one: the
// tab the user is on, whatever else the window keeps in its tree.
func focusedPage(_ app: AXUIElement) -> AXUIElement? {
    var el = axElement(app, kAXFocusedUIElementAttribute as String)
    var depth = 0
    while let cur = el, depth < 60, !pastDeadline() {
        if axString(cur, kAXRoleAttribute as String) == "AXWebArea" {
            return isPage(cur) && axArea(cur) > 0 ? cur : nil
        }
        el = axElement(cur, kAXParentAttribute as String)
        depth += 1
    }
    return nil
}

// Electron and Chromium build their accessibility tree only once asked to.
var askedForTree = Set<pid_t>()

func frontWindow(_ expected: String) -> [String: Any] {
    readDeadline = Date().addingTimeInterval(frontWindowBudget)
    defer { readDeadline = Date.distantFuture }
    let system = AXUIElementCreateSystemWide()
    // On the system-wide element this is every element's timeout.
    AXUIElementSetMessagingTimeout(system, axCallTimeout)
    guard let app = axElement(system, kAXFocusedApplicationAttribute as String) else {
        return ["trusted": AXIsProcessTrusted()]
    }
    AXUIElementSetMessagingTimeout(app, axCallTimeout)
    var pid: pid_t = 0
    AXUIElementGetPid(app, &pid)
    let bundleId = NSRunningApplication(processIdentifier: pid)?.bundleIdentifier ?? ""
    var out: [String: Any] = ["bundleId": bundleId]
    if bundleId != expected { return out }
    guard let window = axElement(app, kAXFocusedWindowAttribute as String) ?? axElement(app, kAXMainWindowAttribute as String) else {
        return out
    }
    out["windowTitle"] = axString(window, kAXTitleAttribute as String)
    guard isBrowser(bundleId), !pastDeadline() else { return out }
    out["browser"] = true
    if !askedForTree.contains(pid) {
        askedForTree.insert(pid)
        AXUIElementSetAttributeValue(app, "AXManualAccessibility" as CFString, kCFBooleanTrue)
    }
    func page(_ web: AXUIElement) {
        var title = axString(web, kAXTitleAttribute as String)
        if title.isEmpty { title = axString(web, kAXDescriptionAttribute as String) }
        out["url"] = axString(web, "AXURL")
        out["title"] = title
    }
    if let web = focusedPage(app) {
        page(web)
    } else {
        // The page is the largest web area (an agent sidebar or a panel is
        // smaller). Background tabs may stay in the tree as large as the
        // one on screen (Kaze hides them, AXHidden 0): the one drawn on
        // top comes last among its siblings, so a tie goes to the later.
        var bestArea = -1.0
        for web in webAreas(window) where isPage(web) {
            if axBool(web, "AXHidden") { continue }
            let area = axArea(web)
            if area < bestArea { continue }
            bestArea = area
            page(web)
        }
    }
    if out["url"] == nil {
        let doc = axString(window, kAXDocumentAttribute as String)
        if doc.hasPrefix("http://") || doc.hasPrefix("https://") { out["url"] = doc }
    }
    return out
}

// One request per line: a base64 script, or "ax:<bundle id>" for the front
// window. One JSON reply per line.
func handle(_ line: String) {
    if line.hasPrefix("ax:") {
        let info = frontWindow(String(line.dropFirst(3)))
        if let data = try? JSONSerialization.data(withJSONObject: info),
           let json = String(data: data, encoding: .utf8) {
            reply(["ok": true, "out": json])
        } else {
            reply(["ok": false, "code": 0, "error": "bad reply"])
        }
        return
    }
    guard let data = Data(base64Encoded: line),
          let source = String(data: data, encoding: .utf8),
          let script = NSAppleScript(source: source) else {
        reply(["ok": false, "code": 0, "error": "bad request"])
        return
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

// Requests are read on a thread of their own and answered on the main
// thread (NSAppleScript wants it), which runs the app's event loop. Reading
// stdin on the main thread left a process macOS knows as an app never
// answering its events: listed as not responding, for force quit (X:
// @zhangwj9991). Alma closing stdin still ends it.
Thread.detachNewThread {
    while let line = readLine() {
        DispatchQueue.main.sync { handle(line) }
    }
    exit(0)
}
NSApplication.shared.run()
`;

/**
 * How long Alma waits for one Accessibility read of the front window. The
 * helper gives a read 1.5s in all (0.5s a call), so a read still unanswered
 * at 3s means the helper itself is stuck.
 */
export const FRONT_WINDOW_TIMEOUT_MS = 3_000;

export interface FrontWindow {
    windowTitle: string;
    /** The app opens https links. */
    browser: boolean;
    /** The http(s) page a browser shows, '' when it could not be read. */
    url: string;
    /** That page's title, '' when unknown. */
    title: string;
}

/** The helper's `ax:` reply, or null when it is about another app (focus moved) or unreadable. */
export function parseFrontWindow(out: string, bundleId: string): FrontWindow | null {
    let raw: Record<string, unknown>;
    try {
        raw = JSON.parse(out);
    } catch {
        return null;
    }
    if (!raw || typeof raw !== 'object' || raw.bundleId !== bundleId) return null;
    const str = (v: unknown): string => (typeof v === 'string' ? v.replace(/\s+/g, ' ').trim() : '');
    const url = str(raw.url);
    return {
        windowTitle: str(raw.windowTitle),
        browser: raw.browser === true,
        url: /^https?:\/\//i.test(url) ? url : '',
        title: str(raw.title),
    };
}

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
        return this.send(Buffer.from(script, 'utf-8').toString('base64'), timeoutMs);
    }

    /** The front window over Accessibility, when `bundleId` is still the frontmost app. */
    async frontWindow(bundleId: string, timeoutMs: number): Promise<FrontWindow | null> {
        return parseFrontWindow(await this.send(`ax:${bundleId}`, timeoutMs), bundleId);
    }

    private send(line: string, timeoutMs: number): Promise<string> {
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
            proc.stdin.write(`${line}\n`);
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
