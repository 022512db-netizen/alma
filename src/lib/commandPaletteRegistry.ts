import type { LucideIcon } from 'lucide-react';
import type { AppSettings } from '@/types';

// ---------------------------------------------------------------------------
// Command item types
// ---------------------------------------------------------------------------

export interface SettingsNavItem {
    type: 'settings-nav';
    id: string; // settings tab id, e.g. "general"
    labelKey: string; // i18n key for display label
    keywords: string[]; // extra search terms (English)
    icon: LucideIcon;
}

export interface SettingsToggleItem {
    type: 'settings-toggle';
    id: string; // unique id, e.g. "toggle:chat.streamResponse"
    labelKey: string; // i18n key for display label
    descriptionKey?: string; // i18n key for description
    keywords: string[]; // extra search terms
    icon: LucideIcon;
    /** Dot-separated path into AppSettings, e.g. "chat.streamResponse" */
    path: string;
    /** For non-boolean toggles (e.g. theme cycling) */
    mode?: 'boolean' | 'cycle';
    /** Values to cycle through when mode='cycle' */
    cycleValues?: string[];
    /** i18n keys for cycle value labels */
    cycleLabelKeys?: Record<string, string>;
}

export interface SettingsDeepItem {
    type: 'settings-deep';
    /** Unique id, e.g. "deep:chat.temperature" */
    id: string;
    /** i18n key for the item label */
    labelKey: string;
    /** Extra search terms (always English so both EN and localized queries match) */
    keywords: string[];
    /** Settings tab to open */
    tab: string;
    /** Element ID to scroll to after opening the tab */
    anchor: string;
}

/** Everything an action's `run` may need from the host component. */
export interface ActionRunContext {
    navigate: (path: string) => void;
    /** Restore the default sidebar / artifact-panel widths (hooks/useResetLayout). */
    resetLayout: () => void;
}

/** Environment facts used to gate action visibility. */
export interface ActionVisibilityContext {
    isWin98: boolean;
}

/**
 * A directly-invocable feature — the Raycast-style "everything reachable
 * from one input" entries (open the capture dialog, gallery, quick chat, …).
 * Unlike settings items these run an arbitrary effect and close the palette.
 */
export interface PaletteActionItem {
    type: 'action';
    /** Unique id, e.g. "action:capture-window" */
    id: string;
    labelKey: string;
    /** Fallback English label when the i18n key is missing */
    fallbackLabel: string;
    /** Extra search terms (always English so both EN and localized queries match) */
    keywords: string[];
    icon: LucideIcon;
    /** Gate visibility (e.g. theme-specific easter eggs). Defaults to visible. */
    when?: (ctx: ActionVisibilityContext) => boolean;
    run: (ctx: ActionRunContext) => void | Promise<unknown>;
}

export type CommandPaletteItem = SettingsNavItem | SettingsToggleItem | SettingsDeepItem | PaletteActionItem;

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

/** Read a nested value from settings by dot-path */
export function getNestedValue(obj: Record<string, unknown>, path: string): unknown {
    const keys = path.split('.');
    let current: unknown = obj;
    for (const key of keys) {
        if (current === null || current === undefined || typeof current !== 'object') return undefined;
        current = (current as Record<string, unknown>)[key];
    }
    return current;
}

/** Build a partial settings update for a nested dot-path */
export function buildNestedUpdate(settings: AppSettings, path: string, newValue: unknown): Partial<AppSettings> {
    const keys = path.split('.');
    if (keys.length === 1) {
        return { [keys[0]]: newValue } as Partial<AppSettings>;
    }
    if (keys.length === 2) {
        const [section, field] = keys;
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const sectionObj = (settings as any)[section];
        return {
            [section]: { ...sectionObj, [field]: newValue },
        } as Partial<AppSettings>;
    }
    if (keys.length === 3) {
        const [section, sub, field] = keys;
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const sectionObj = (settings as any)[section];
        const subObj = sectionObj?.[sub];
        return {
            [section]: {
                ...sectionObj,
                [sub]: { ...subObj, [field]: newValue },
            },
        } as Partial<AppSettings>;
    }
    return {};
}
