import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { relayLog, setMobileRelayLogDir } from './mobile-relay-log';

describe('relayLog', () => {
    afterEach(() => setMobileRelayLogDir(null));

    it('writes the relay link to a file a packaged app keeps (Discord: kano458)', () => {
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        const dir = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'relaylog-')), 'logs');
        setMobileRelayLogDir(dir);
        relayLog('warn', 'state connecting', new Error('Relay connection closed (1006)'));
        const text = fs.readFileSync(path.join(dir, 'mobile-relay.log'), 'utf8');
        expect(text).toMatch(/^\d{4}-\d\d-\d\dT.* WARN state connecting Relay connection closed \(1006\)\n$/);
    });

    it('only logs to the console before a directory is set', () => {
        const spy = vi.spyOn(console, 'log').mockImplementation(() => {});
        relayLog('log', 'hello');
        expect(spy).toHaveBeenCalledWith('[MobileRelay]', 'hello');
    });
});
