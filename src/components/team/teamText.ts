import type { TeamMessage } from '@/services/teamApiClient';

/** The plain text of a channel post — what members typed, or Alma's answer without its tool parts. */
export function textOf(m: TeamMessage): string {
    return (m.parts || [])
        .filter((p): p is { type: 'text'; text: string } => p?.type === 'text' && typeof (p as { text?: unknown }).text === 'string')
        .map(p => p.text)
        .join('\n')
        .trim();
}

export function authorOf(m: TeamMessage): string {
    return m.role === 'assistant' ? 'Alma' : (m.metadata.teamAuthor?.name ?? 'someone');
}
