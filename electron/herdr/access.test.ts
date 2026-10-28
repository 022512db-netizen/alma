import { describe, expect, it } from 'vitest';
import { imagePathAllowed, phoneMayCall } from './index';

describe('phoneMayCall', () => {
    it('allows what the phone uses', () => {
        for (const m of ['agent.prompt', 'agent.start', 'pane.read', 'pane.send_keys', 'pane.send_text', 'tab.create', 'tab.move', 'workspace.create']) {
            expect(phoneMayCall(m)).toBe(true);
        }
    });

    it('allows reads', () => {
        expect(phoneMayCall('workspace.list')).toBe(true);
        expect(phoneMayCall('pane.get')).toBe(true);
    });

    it('refuses the rest, including methods herdr adds later', () => {
        for (const m of ['server.stop', 'server.live_handoff', 'integration.install', 'plugin.link', 'events.subscribe', 'server.wipe', '']) {
            expect(phoneMayCall(m)).toBe(false);
        }
    });
});

describe('imagePathAllowed', () => {
    const home = '/nonexistent-home/me';
    const tmp = '/nonexistent-tmp';

    it('allows the home folder and temporary folders', () => {
        expect(imagePathAllowed('/nonexistent-home/me/proj/shot.png', home, tmp)).toBe(true);
        expect(imagePathAllowed('/nonexistent-tmp/shot.png', home, tmp)).toBe(true);
        expect(imagePathAllowed('/private/tmp/shot.png', home, tmp)).toBe(true);
    });

    it("refuses other apps' data and the rest of the disk", () => {
        expect(imagePathAllowed('/nonexistent-home/me/Library/Messages/Attachments/a.jpg', home, tmp)).toBe(false);
        expect(imagePathAllowed('/nonexistent-home/meow/a.png', home, tmp)).toBe(false);
        expect(imagePathAllowed('/Users/other/a.png', home, tmp)).toBe(false);
        expect(imagePathAllowed('/System/Library/a.png', home, tmp)).toBe(false);
    });
});
