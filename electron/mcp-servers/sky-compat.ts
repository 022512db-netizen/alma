/**
 * Codex-compatible Computer Use surface ("sky" parity).
 *
 * ChatGPT ships the exact contract its model sees: `@oai/sky`, the package that
 * fronts `SkyComputerUseService`, inside
 * Resources/cua_node/lib/node_modules/@oai/sky (docs/sky-window-api.md plus
 * unminified sources under dist/.../targets/mac/). This module reproduces that
 * surface on top of Alma's daemon so a model written against Codex's Computer
 * Use works here unchanged.
 *
 * What "the same surface" means, taken from those sources rather than guessed:
 *
 *  - Nine verbs: list_apps, get_app_state, click, press_key, type_text, scroll,
 *    set_value, drag, perform_secondary_action, select_text.
 *  - Targeting is `app`, a loose AppIdentifier: bundle id, display name or
 *    process name (`list_apps` returns `id` = bundleIdentifier ?? displayName).
 *  - Elements are addressed by `element_index`, a number from the latest
 *    `get_app_state` text — not by Alma's opaque `e*` refs.
 *  - Coordinates are in APP-WINDOW screenshot space, not screen space.
 *  - `get_app_state` returns `{ app, screenshot: {url} | null, text }`, where
 *    the screenshot is a data URL and `text` is the accessibility rendering,
 *    prefixed ONCE per app with app-specific instructions when the app has a
 *    playbook (window_result.js keeps a per-session "already sent" set).
 *  - Keys are X keysym-style chords: `Return`, `Tab`, `Control_L+a`, `Super_L+d`,
 *    with `Control`/`Ctrl`/`Alt`/`Shift` accepted as aliases and whitespace
 *    around `+` ignored.
 *
 * Everything here funnels into the same daemon calls Alma already uses, so the
 * focus guarantees (no activation, no cursor movement) are identical.
 */

export type SkyMouseButton = 'left' | 'right' | 'middle' | 'l' | 'r' | 'm';
export type SkyDirection = 'up' | 'down' | 'left' | 'right' | 'u' | 'd' | 'l' | 'r';
export type SkySelectionType = 'text' | 'cursor_before' | 'cursor_after';

/** Codex's short forms are accepted everywhere its API takes a button. */
export function normalizeMouseButton(b: SkyMouseButton | undefined): 'left' | 'right' | 'middle' {
    switch (b) {
        case 'r':
        case 'right':
            return 'right';
        case 'm':
        case 'middle':
            return 'middle';
        default:
            return 'left';
    }
}

export function normalizeDirection(d: SkyDirection): 'up' | 'down' | 'left' | 'right' {
    switch (d) {
        case 'u':
        case 'up':
            return 'up';
        case 'd':
        case 'down':
            return 'down';
        case 'l':
        case 'left':
            return 'left';
        default:
            return 'right';
    }
}

/**
 * X keysym-style chord → Alma's chord syntax.
 *
 * Codex documents keys as "keysym-style names, such as `a`, `space`, `Return`,
 * `Tab`, `Control_L+a`, or `Super_L+d`; whitespace around `+` is ignored, and
 * common aliases such as `Control`, `Ctrl`, `Alt`, and `Shift` are accepted."
 * A model carrying that habit must not silently no-op here.
 */
const KEYSYM_TO_ALMA: Record<string, string> = {
    control_l: 'ctrl',
    control_r: 'ctrl',
    control: 'ctrl',
    ctrl: 'ctrl',
    alt_l: 'opt',
    alt_r: 'opt',
    alt: 'opt',
    option: 'opt',
    opt: 'opt',
    meta_l: 'cmd',
    meta_r: 'cmd',
    super_l: 'cmd',
    super_r: 'cmd',
    super: 'cmd',
    command: 'cmd',
    cmd: 'cmd',
    shift_l: 'shift',
    shift_r: 'shift',
    shift: 'shift',
    return: 'return',
    enter: 'return',
    tab: 'tab',
    escape: 'esc',
    esc: 'esc',
    space: 'space',
    backspace: 'delete',
    delete: 'delete',
    prior: 'pageup',
    next: 'pagedown',
    page_up: 'pageup',
    page_down: 'pagedown',
    home: 'home',
    end: 'end',
    up: 'up',
    down: 'down',
    left: 'left',
    right: 'right',
};

export function normalizeKeyChord(key: string): string {
    return key
        .split('+')
        .map(part => part.trim())
        .filter(Boolean)
        .map(part => KEYSYM_TO_ALMA[part.toLowerCase()] ?? part.toLowerCase())
        .join('+');
}

/**
 * Per-session record of which apps have already had their playbook injected.
 * Codex prefixes app-specific instructions onto the FIRST get_app_state for an
 * app and never again (window_result.js keeps exactly this set), so a long
 * session does not pay for the same guidance on every read.
 */
export class PlaybookOnce {
    private sent = new Set<string>();

    /** True the first time an app is seen, false thereafter. */
    shouldSend(appKey: string): boolean {
        if (this.sent.has(appKey)) return false;
        this.sent.add(appKey);
        return true;
    }

    reset(): void {
        this.sent.clear();
    }
}

export interface SkyAppState {
    app: string;
    screenshot: { url: string } | null;
    text: string;
}

/**
 * Render Alma's structured snapshot as Codex's flat `text` field, with each
 * actionable element numbered so `element_index` means something.
 *
 * The numbering is the contract: `click({ element_index: 3 })` must hit the
 * element printed as `[3]`. We therefore emit the index list and return the
 * ref mapping so the caller can translate an index back to Alma's ref.
 */
export function renderAppStateText(
    elements: Array<Record<string, unknown>>,
    opts: { instructions?: string; diffNote?: string; carryOver?: string[] } = {}
): { text: string; refByIndex: string[] } {
    // Indices must mean the same thing across reads. With tree diffing on, a
    // second read returns only what CHANGED — renumbering that short list would
    // silently repoint every index the model is holding, and an element_index
    // that used to be a Save button becomes whatever moved. So indices are
    // assigned per ref and CARRIED OVER: a diff updates the lines for refs it
    // contains and appends genuinely new ones, leaving every existing index
    // pointing where the model last saw it.
    const refByIndex: string[] = [...(opts.carryOver ?? [])];
    const indexOfRef = new Map<string, number>();
    refByIndex.forEach((r, i) => indexOfRef.set(r, i));
    const lines: string[] = [];

    for (const el of elements) {
        const ref = typeof el.ref === 'string' ? el.ref : undefined;
        if (!ref) continue;
        let index = indexOfRef.get(ref);
        if (index === undefined) {
            index = refByIndex.length;
            refByIndex.push(ref);
            indexOfRef.set(ref, index);
        }

        const role = String(el.role ?? 'AXUnknown').replace(/^AX/, '');
        const label = [el.title, el.description, el.value, el.role_description].map(v => (typeof v === 'string' ? v.trim() : '')).find(v => v.length > 0);
        const bounds = el.bounds as { x?: number; y?: number; w?: number; h?: number } | undefined;
        const pos = bounds ? ` @${Math.round(bounds.x ?? 0)},${Math.round(bounds.y ?? 0)} ${Math.round(bounds.w ?? 0)}x${Math.round(bounds.h ?? 0)}` : '';
        const flags = [el.focused === true ? 'focused' : '', el.enabled === false ? 'disabled' : ''].filter(Boolean).join(',');
        lines.push(`[${index}] ${role}${label ? ` "${label}"` : ''}${pos}${flags ? ` (${flags})` : ''}`);
    }

    const parts: string[] = [];
    if (opts.instructions) parts.push(`<app_specific_instructions>\n${opts.instructions}\n</app_specific_instructions>`);
    if (opts.diffNote) parts.push(opts.diffNote);
    parts.push(lines.join('\n'));
    return { text: parts.join('\n'), refByIndex };
}
