import i18n from '@/lib/i18n';
import type { TeamMessage } from '@/services/teamApiClient';

/** The plain text of a channel post — what members typed, or Alma's answer without its tool parts. */
export function textOf(m: TeamMessage): string {
    const text = (m.parts || [])
        .filter((p): p is { type: 'text'; text: string } => p?.type === 'text' && typeof (p as { text?: unknown }).text === 'string')
        .map(p => p.text)
        .join('\n')
        .trim();
    if (text || m.role !== 'assistant') return text;
    // A turn that ends with AttemptCompletion hands its answer over in `result`
    // with no text part — without this the reply renders blank.
    const done = (m.parts || []).find(p => p?.type === 'tool-AttemptCompletion') as { output?: { result?: unknown } } | undefined;
    return typeof done?.output?.result === 'string' ? done.output.result.trim() : '';
}

export function authorOf(m: TeamMessage): string {
    return m.role === 'assistant' ? 'Alma' : (m.metadata.teamAuthor?.name ?? i18n.t('team.common.someone'));
}

/** Images attached to a post (`/api/team/files/<name>` on every machine; resolve before use in an `<img>`). */
export function imagesOf(m: TeamMessage): Array<{ url: string; mediaType: string; filename?: string }> {
    return (m.parts || [])
        .filter(
            (p): p is { type: 'file'; url: string; mediaType: string; filename?: string } =>
                p?.type === 'file' &&
                typeof (p as { url?: unknown }).url === 'string' &&
                typeof (p as { mediaType?: unknown }).mediaType === 'string' &&
                (p as { mediaType: string }).mediaType.startsWith('image/')
        )
        .map(p => ({ url: p.url, mediaType: p.mediaType, filename: p.filename }));
}
