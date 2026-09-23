// Reading the frontmost browser's tab URL + title over AppleScript (macOS).

import { spawn } from 'node:child_process';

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
            return tabUrl & tab & tabTitle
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
            return tabUrl & tab & tabTitle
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
    'com.microsoft.edgemac',
    'com.brave.Browser',
    'com.brave.Browser.beta',
    'company.thebrowser.Browser',
    'com.thebrowser.dia',
    'com.vivaldi.Vivaldi',
    'com.operasoftware.Opera',
]);

const SAFARI_BUNDLE_IDS = new Set(['com.apple.Safari', 'com.apple.SafariTechnologyPreview']);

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

export function runAppleScript(script: string, timeoutMs: number): Promise<string> {
    return new Promise((resolve, reject) => {
        const child = spawn('/usr/bin/osascript', ['-e', script]);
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
