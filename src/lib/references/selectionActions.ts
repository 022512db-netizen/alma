import type { AppSettings } from '@/types';

export type SelectionAction = { label: string; prompt: string };

export const MAX_SELECTION_ACTIONS = 3;
export const MAX_SELECTION_ACTION_LABEL = 24;
export const MAX_SELECTION_ACTION_PROMPT = 500;

/**
 * Settings arrive from the store and over the settings socket un-normalized
 * (see the React #31 history): only well-formed, non-empty rows count, capped
 * so the floating toolbar stays a short strip. The settings page keeps blank
 * rows while the user is typing; this is what the toolbar actually shows.
 */
export function normalizeSelectionActions(raw: AppSettings['chat']['selectionActions'] | unknown): SelectionAction[] {
    if (!Array.isArray(raw)) return [];
    const out: SelectionAction[] = [];
    for (const item of raw) {
        if (!item || typeof item !== 'object') continue;
        const { label, prompt } = item as Partial<SelectionAction>;
        if (typeof label !== 'string' || typeof prompt !== 'string') continue;
        const cleanLabel = label.trim().slice(0, MAX_SELECTION_ACTION_LABEL);
        const cleanPrompt = prompt.trim().slice(0, MAX_SELECTION_ACTION_PROMPT);
        if (!cleanLabel || !cleanPrompt || out.some(a => a.label === cleanLabel)) continue;
        out.push({ label: cleanLabel, prompt: cleanPrompt });
        if (out.length >= MAX_SELECTION_ACTIONS) break;
    }
    return out;
}

/**
 * What a quick action sends: the prompt, then the selection as a blockquote
 * — the whole question in one message, with nothing captured or attached.
 */
export function quickAskMessage(prompt: string, selection: string): string {
    const quote = selection
        .trim()
        .split('\n')
        .map(line => `> ${line}`)
        .join('\n');
    return `${prompt.trim()}\n\n${quote}`;
}
