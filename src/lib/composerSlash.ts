/**
 * The composer's "/" trigger: the word at the end of the draft that starts
 * with "/" (at the start of the text or after whitespace).
 *
 * The picker's state is not derived from the text alone: a picker the
 * reader closed (Esc, a click outside) stays closed while the same "/"
 * begins the word being typed, and opens again only for a fresh "/" — the
 * old "/" deleted, or a new one typed later in the draft. Deriving it from
 * the text alone reopened the list on the next keystroke, so it could only
 * be got rid of by deleting the "/" (Discord: flyingcrp).
 */
export interface SlashTrigger {
    /** Index of the "/" in the text. */
    start: number;
    /** What follows the "/". */
    query: string;
}

export function findSlashTrigger(text: string): SlashTrigger | null {
    const match = /(?:^|\s)\/(\S*)$/.exec(text);
    if (!match) return null;
    const query = match[1] ?? '';
    return { start: text.length - query.length - 1, query };
}

/**
 * The trigger to show for `text`, given the "/" the reader closed
 * (`closedAt`), and what to remember as closed from now on.
 */
export function openSlashTrigger(text: string, closedAt: number | null): { trigger: SlashTrigger | null; closedAt: number | null } {
    const trigger = findSlashTrigger(text);
    if (!trigger) return { trigger: null, closedAt: null };
    if (trigger.start === closedAt) return { trigger: null, closedAt };
    return { trigger, closedAt: null };
}
