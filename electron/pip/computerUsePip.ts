/**
 * Computer-Use → PIP bridge.
 *
 * Codex publishes a Computer-Use presentation for the duration of a CUA session
 * and retires it when the session ends. Alma's Computer Use has no explicit
 * "session" object — the agent just issues actions through the daemon — so the
 * session is inferred: the first action opens the presentation, and a quiet
 * period (no action) closes it with the completion effect.
 *
 * The desktop frames themselves come from `pipFrameSources.ensureComputerPump`,
 * which only runs while this presentation is live.
 */

import { upsertPresentation, invalidatePresentation, getPipItem } from './pipStack';
import { stopComputerPump } from './pipFrameSources';
import { markComputerUseAction } from './computerUseActivityClock';
import { databaseService } from '../database-sqlite';

export const COMPUTER_PIP_ITEM_ID = 'computer:desktop';

/**
 * How long after the last action a Computer-Use session is considered over.
 * Generous on purpose: the agent thinks between desktop actions, and a slow or
 * timing-out action must not retire the panel mid-task (at 25s a single stalled
 * `get_app_state` tore the session down and lost the app scoping).
 */
const IDLE_CLOSE_MS = 90_000;

let idleTimer: NodeJS.Timeout | null = null;
/** The app the agent is currently working in — the mirror's scope. */
let lastTarget: { bundle?: string; pid?: number } | null = null;

/** "com.apple.finder" → "Finder": a readable name for the panel's switcher chip. */
function appLabel(bundle?: string): string | undefined {
    if (!bundle) return undefined;
    const leaf = bundle.split('.').pop();
    if (!leaf) return undefined;
    return leaf
        .replace(/[-_]+/g, ' ')
        .replace(/([a-z])([A-Z])/g, '$1 $2')
        .replace(/^./, c => c.toUpperCase());
}

/**
 * User switch, read live from settings (Codex's `alwaysHidePictureInPicture`).
 *
 * `computerUsePipEnabled` already existed as a Settings toggle, but nothing read
 * it and it POSTed to `/api/computer-use/pip/*` — routes deleted along with the
 * old broken CU PIP, so the switch had been inert. It is now the real switch.
 *
 * Unset means ON: watching the agent is the point of desktop automation, and
 * every existing install has it unset. Read per call rather than cached so a
 * toggle takes effect immediately (the settings WS broadcast bypasses
 * in-process caches — see the settings-normalization postmortem).
 */
export function isComputerUsePipEnabled(): boolean {
    try {
        const s = databaseService.getSettings();
        if (!s?.settingsData) return true;
        return JSON.parse(s.settingsData)?.computerUsePipEnabled !== false;
    } catch {
        return true;
    }
}

/**
 * Called on every Computer-Use action. Opens the presentation on the first one
 * and keeps it alive; the panel starts mirroring the desktop immediately, so the
 * user watches the agent work even while another app is focused.
 */
export function noteComputerUseActivity(opts: { threadId?: string; label?: string; displayId?: number; bundle?: string; pid?: number } = {}): void {
    // G164: the Go server keeps the PIP stack, and notes every action itself.
    if (process.env.ALMA_GO_PIP === '1') return;
    markComputerUseAction();
    if (!isComputerUsePipEnabled()) return;
    // Remember the app across actions: only some calls name a target (a click by
    // `ref` carries neither bundle nor pid), but the agent is still inside that
    // app, so the mirror must stay on it rather than flapping back to the screen.
    if (opts.bundle || typeof opts.pid === 'number') {
        lastTarget = { bundle: opts.bundle, pid: opts.pid };
    }
    try {
        upsertPresentation({
            auto: true,
            id: COMPUTER_PIP_ITEM_ID,
            kind: 'computer',
            label: opts.label || appLabel(lastTarget?.bundle) || 'Screen',
            threadId: opts.threadId,
            displayId: opts.displayId,
            targetBundle: lastTarget?.bundle,
            targetPid: lastTarget?.pid,
        });
    } catch {
        // The PIP is a nicety — never let it break an action.
        return;
    }
    if (idleTimer) clearTimeout(idleTimer);
    idleTimer = setTimeout(() => {
        endComputerUsePipSession();
    }, IDLE_CLOSE_MS);
}

/** Retire the Computer-Use presentation (session ended / feature switched off). */
export function endComputerUsePipSession(): void {
    if (idleTimer) {
        clearTimeout(idleTimer);
        idleTimer = null;
    }
    // The next session starts unscoped — it may drive a different app entirely.
    lastTarget = null;
    if (!getPipItem(COMPUTER_PIP_ITEM_ID)) return;
    stopComputerPump(COMPUTER_PIP_ITEM_ID);
    invalidatePresentation(COMPUTER_PIP_ITEM_ID);
}
