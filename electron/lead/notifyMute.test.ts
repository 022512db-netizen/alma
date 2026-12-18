import { describe, expect, it } from 'vitest';
import { MobilePushService, type MobilePushContent, type MobilePushDevice, type MobilePushFrame } from '../mobile-push';
import { isChildRefIn, leadChildNotificationMuted, leadChildPushMute, leadMutePrefsOf } from './notifyMute';

// Mirrors server-go/internal/server/lead_mute_test.go: lead1 leads kid2
// (Alma) and the herdr pane p-mid, which leads p-grand in turn; kid1 is a
// child only by its metadata.leadParentId.
const LEADS = {
    'alma:lead1': { ref: 'alma:lead1', active: true, children: [{ ref: 'alma:kid2' }, { ref: 'herdr:p-mid' }, { ref: 'alma:lead1' }] },
    'herdr:p-mid': { ref: 'herdr:p-mid', active: true, children: [{ ref: 'herdr:p-grand', archived: true }] },
};
const META_CHILDREN = new Set(['kid1']);

function harness() {
    let settings: unknown = null;
    const rows = new Map<string, MobilePushDevice>();
    const sent: string[] = [];
    const store = {
        listMobilePushDevices: () => [...rows.values()],
        upsertMobilePushDevice: (d: MobilePushDevice) => void rows.set(d.token, d),
        deleteMobilePushDevice: (t: string) => void rows.delete(t),
        listRevokedMobileDevices: () => [],
        addRevokedMobileDevice: () => undefined,
    };
    const mute = leadChildPushMute({
        settings: () => settings,
        isChild: id => (id.startsWith('herdr:') ? isChildRefIn(LEADS, id) : isChildRefIn(LEADS, `alma:${id}`) || META_CHILDREN.has(id)),
    });
    const service = new MobilePushService(store, {
        send: (frame: MobilePushFrame) => {
            for (const n of frame.notifications) {
                const p = n.payload as { aps: { alert: { title: string } }; alma: { kind: string } };
                sent.push(`${p.alma.kind}|${p.aps.alert.title}`);
            }
            return true;
        },
        mute,
    });
    service.registerDevice({ token: 'a'.repeat(64), platform: 'ios' });
    const push = (c: Omit<MobilePushContent, 'body'>) => service.notify({ body: 'body', ...c });
    const take = () => sent.splice(0);
    return { push, take, setUI: (ui: Record<string, unknown>) => void (settings = { ui }) };
}

describe('Lead child notification mute', () => {
    it('mutes a child finished round by default, never the lead', () => {
        const h = harness();
        h.push({ threadId: 'lead1', title: 'Main Lead', kind: 'reply' });
        h.push({ threadId: 'solo', title: 'Solo', kind: 'reply' });
        expect(h.take()).toEqual(['reply|Main Lead', 'reply|Solo']);
        h.push({ threadId: 'kid1', title: 'kid1', kind: 'reply' }); // metadata.leadParentId
        h.push({ threadId: 'kid2', title: 'kid2', kind: 'reply' }); // leads.json
        h.push({ threadId: 'herdr:p-mid', title: 'p-mid', kind: 'agent', category: 'herdr.done' });
        h.push({ threadId: 'herdr:p-grand', title: 'p-grand', kind: 'agent', category: 'herdr.done' }); // grandchild, archived
        expect(h.take()).toEqual([]);
    });

    it('keeps a child that needs the user unless that is muted too', () => {
        const h = harness();
        h.push({ threadId: 'kid2', title: 'kid2', kind: 'question', data: { requestId: 'r' } });
        h.push({ threadId: 'herdr:p-grand', title: 'p-grand', kind: 'agent', category: 'herdr.blocked' });
        h.push({ threadId: 'herdr:p-mid', title: 'p-mid', kind: 'agent' });
        expect(h.take()).toEqual(['question|kid2', 'agent|p-grand', 'agent|p-mid']);
        h.setUI({ notifyLeadChildNeedsYou: false });
        h.push({ threadId: 'kid2', title: 'kid2', kind: 'question', data: { requestId: 'r' } });
        h.push({ threadId: 'herdr:p-grand', title: 'p-grand', kind: 'agent', category: 'herdr.blocked' });
        expect(h.take()).toEqual([]);
        h.push({ threadId: 'lead1', title: 'Main Lead', kind: 'question', data: { requestId: 'r' } });
        h.push({ threadId: 'lead1', title: 'Main Lead', kind: 'legion', data: { lead: 'alma:lead1' } });
        expect(h.take()).toEqual(['question|Main Lead', 'legion|Main Lead']);
    });

    it('notifies every child once the setting is off', () => {
        const h = harness();
        h.setUI({ muteLeadChildNotifications: false, notifyLeadChildNeedsYou: false });
        h.push({ threadId: 'kid1', title: 'kid1', kind: 'reply' });
        h.push({ threadId: 'herdr:p-grand', title: 'p-grand', kind: 'agent', category: 'herdr.done' });
        expect(h.take()).toEqual(['reply|kid1', 'agent|p-grand']);
    });

    it('reads the settings with both defaults on', () => {
        expect(leadMutePrefsOf(null)).toEqual({ mute: true, needsYou: true });
        expect(leadMutePrefsOf({ ui: { muteLeadChildNotifications: false } })).toEqual({ mute: false, needsYou: true });
        expect(leadMutePrefsOf({ ui: { muteLeadChildNotifications: 'no' } })).toEqual({ mute: true, needsYou: true });
        expect(leadChildNotificationMuted({ mute: true, needsYou: true }, false, false)).toBe(false);
        expect(leadChildNotificationMuted({ mute: true, needsYou: true }, true, false)).toBe(true);
        expect(leadChildNotificationMuted({ mute: true, needsYou: true }, true, true)).toBe(false);
        expect(leadChildNotificationMuted({ mute: true, needsYou: false }, true, true)).toBe(true);
        expect(leadChildNotificationMuted({ mute: false, needsYou: false }, true, false)).toBe(false);
    });

    it('finds children in a leads.json store', () => {
        const cases: [string, boolean][] = [
            ['alma:lead1', false],
            ['alma://thread/kid2', true],
            ['herdr:p-mid', true],
            ['herdr:p-grand', true],
            ['herdr:0123456789abcdef/p-grand', false],
            ['alma:solo', false],
            ['nonsense', false],
        ];
        for (const [ref, want] of cases) expect([ref, isChildRefIn(LEADS, ref)]).toEqual([ref, want]);
    });
});
