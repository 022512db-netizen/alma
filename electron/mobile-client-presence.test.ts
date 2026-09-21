import { describe, expect, it } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { MobileClientPresence, isPhoneRequest } from './mobile-client-presence';

describe('isPhoneRequest', () => {
    it('recognises the iOS URLSession default user agent', () => {
        expect(isPhoneRequest({ 'user-agent': 'Alma/1 CFNetwork/3826.600.41 Darwin/25.6.0' })).toBe(true);
    });
    it('recognises an explicit client header', () => {
        expect(isPhoneRequest({ 'x-alma-client': 'ios/1.16 iPhone', 'user-agent': 'anything' })).toBe(true);
    });
    it('ignores the desktop renderer, browsers and curl', () => {
        expect(isPhoneRequest({ 'user-agent': 'Mozilla/5.0 (Macintosh) AppleWebKit/537.36 alma/0.4.90 Chrome/130 Electron/33 Safari/537.36' })).toBe(false);
        expect(isPhoneRequest({ 'user-agent': 'curl/8.7.1' })).toBe(false);
        expect(isPhoneRequest({})).toBe(false);
    });
});

describe('MobileClientPresence', () => {
    it('tracks last-seen and live sockets and survives a restart', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-presence-'));
        const file = path.join(dir, 'mobile-clients.json');
        let clock = 1_000_000;
        const presence = new MobileClientPresence(file, () => clock);
        expect(presence.snapshot()).toEqual({ lastSeenAt: null, liveSockets: 0 });

        presence.touch();
        const close = presence.socketOpened();
        expect(presence.snapshot()).toEqual({ lastSeenAt: 1_000_000, liveSockets: 1 });
        clock += 5_000;
        close();
        close(); // idempotent
        expect(presence.snapshot()).toEqual({ lastSeenAt: 1_005_000, liveSockets: 0 });

        // The first touch was persisted; the later ones fell inside the throttle window.
        const reloaded = new MobileClientPresence(file, () => clock);
        expect(reloaded.snapshot().lastSeenAt).toBe(1_000_000);
        fs.rmSync(dir, { recursive: true, force: true });
    });

    it('works without a file', () => {
        const presence = new MobileClientPresence(null, () => 42);
        presence.touch();
        expect(presence.snapshot()).toEqual({ lastSeenAt: 42, liveSockets: 0 });
    });
});
