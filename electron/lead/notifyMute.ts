/**
 * Settings → Notifications → "Mute Lead child threads" (X: @liukaybee).
 * A lead runs many children at once and reports each one's stop to its
 * lead, so a notification for every child's finished round is noise. The
 * relation is read when a notification is decided (leads.json, or a chat's
 * metadata.leadParentId), so children attached later are covered with
 * nothing written per thread. The top lead is never muted, and only the
 * notification is: the child runs and reports as before.
 *
 * Mirrors server-go/internal/server/lead_mute.go and desktop-native
 * lead_mute.go.
 */
import { isUrgentPush, type MobilePushContent } from '../mobile-push';
import { almaRef, herdrRef, parseRef } from './core';

/** settings.ui keys; both on unless set false. */
export const LEAD_MUTE_KEY = 'muteLeadChildNotifications';
/** A muted child still notifies when it waits on the user (approval, question, a blocked or failed agent). */
export const LEAD_NEEDS_YOU_KEY = 'notifyLeadChildNeedsYou';

export interface LeadMutePrefs {
    mute: boolean;
    needsYou: boolean;
}

/** The two settings, defaults applied, from the whole settings object. */
export function leadMutePrefsOf(settings: unknown): LeadMutePrefs {
    const ui = settings && typeof settings === 'object' ? (settings as { ui?: unknown }).ui : undefined;
    const u = ui && typeof ui === 'object' ? (ui as Record<string, unknown>) : {};
    return {
        mute: typeof u[LEAD_MUTE_KEY] === 'boolean' ? (u[LEAD_MUTE_KEY] as boolean) : true,
        needsYou: typeof u[LEAD_NEEDS_YOU_KEY] === 'boolean' ? (u[LEAD_NEEDS_YOU_KEY] as boolean) : true,
    };
}

/** A lead child's notification is dropped unless it waits on the user and those are kept. */
export function leadChildNotificationMuted(prefs: LeadMutePrefs, child: boolean, needsYou: boolean): boolean {
    return prefs.mute && child && !(needsYou && prefs.needsYou);
}

/** ref in the one spelling parseRef reads it as ('' when it is not a ref). */
export function canonicalRef(ref: unknown): string {
    const p = parseRef(ref);
    if (!p) return '';
    return p.kind === 'alma' ? almaRef(p.threadId) : herdrRef(p.pane, p.computerId);
}

/**
 * Whether ref is a child of any lead in a leads.json store ({leads: {key:
 * {ref, children: [{ref}]}}}), archived or not, but not of itself. Nested
 * leads count: a lead that is another lead's child is a child too.
 */
export function isChildRefIn(leads: unknown, ref: string): boolean {
    const target = canonicalRef(ref);
    if (!target || !leads || typeof leads !== 'object') return false;
    for (const [key, l] of Object.entries(leads as Record<string, { ref?: unknown; children?: unknown }>)) {
        if (!l || typeof l !== 'object') continue;
        if (canonicalRef(typeof l.ref === 'string' && l.ref ? l.ref : key) === target) continue;
        if (!Array.isArray(l.children)) continue;
        for (const c of l.children as { ref?: unknown }[]) {
            if (canonicalRef(c?.ref) === target) return true;
        }
    }
    return false;
}

/**
 * MobilePushTransport.mute: every phone push (reply, question/approval,
 * herdr agent) of a Lead child, by the settings above. Legion's own pushes
 * speak for the lead and are never muted. isChild takes the push's thread
 * id: an Alma chat's, or herdr:<pane> for a terminal agent here.
 */
export function leadChildPushMute(opts: { settings: () => unknown; isChild: (threadId: string) => boolean }): (content: MobilePushContent) => boolean {
    return content => {
        if (content.kind === 'legion' || !content.threadId) return false;
        const prefs = leadMutePrefsOf(opts.settings());
        if (!prefs.mute) return false;
        const needsYou = isUrgentPush(content);
        if (needsYou && prefs.needsYou) return false;
        return leadChildNotificationMuted(prefs, opts.isChild(content.threadId), needsYou);
    };
}
