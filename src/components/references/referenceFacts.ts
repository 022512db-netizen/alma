import { stripInlineReferences, type ResolvedReference } from '@/lib/references/core';

type Translate = (key: string, options?: Record<string, unknown>) => string;

/**
 * The line under an object's name, for a person.
 *
 * A resolver's `subtitle` is whatever it had to hand — for a thread that is
 * the raw `provider:model` id — and its `summary` is written for the model.
 * A thread gets a few facts instead: the model as people call it, how long
 * the conversation is, when it last moved. Other kinds keep their subtitle,
 * which is already a human line (a path, a status, a role).
 */
export function referenceFacts(resolved: ResolvedReference | undefined, t: Translate, locale: string): string[] {
    if (!resolved) return [];
    if (resolved.kind !== 'thread') return resolved.subtitle ? [stripInlineReferences(resolved.subtitle)] : [];
    const payload = resolved.payload ?? {};
    const model = typeof payload.model === 'string' ? payload.model.split(':').pop() : null;
    const messageCount = typeof payload.messageCount === 'number' ? payload.messageCount : null;
    const updatedAt = typeof payload.updatedAt === 'string' ? new Date(payload.updatedAt) : null;
    return [
        model,
        messageCount !== null ? t('mentions.thread.messages', { count: messageCount }) : null,
        updatedAt && !Number.isNaN(updatedAt.getTime()) ? updatedAt.toLocaleDateString(locale, { month: 'short', day: 'numeric' }) : null,
    ].filter((f): f is string => !!f);
}

/**
 * The words under the facts. A thread's summary is model prose whose contents
 * (opening question, latest reply, workspace) are shown as their own lines
 * instead; every other kind's summary is the description a person wants too.
 */
export function referenceExcerpt(resolved: ResolvedReference | undefined): string | null {
    if (!resolved?.summary || resolved.kind === 'thread') return null;
    return stripInlineReferences(resolved.summary);
}

export interface ThreadGlimpse {
    workspacePath: string | null;
    opening: string | null;
    latest: string | null;
}

/** What a thread is about, in its own words: where it ran, how it opened, where it stands. */
export function threadGlimpse(resolved: ResolvedReference | undefined): ThreadGlimpse | null {
    if (resolved?.kind !== 'thread') return null;
    const payload = resolved.payload ?? {};
    const str = (v: unknown) => (typeof v === 'string' && v.trim() ? v.trim() : null);
    return { workspacePath: str(payload.workspacePath), opening: str(payload.opening), latest: str(payload.latest) };
}
