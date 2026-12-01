import { describe, expect, it } from 'vitest';
import { windowsSsh } from './remoteHostService';

// Windows 10's own OpenSSH 7.7p1 spends ~10s on every connection; Git's ssh
// is used in its place when it can sign in the same way (Discord: signalhill).
describe('windowsSsh', () => {
    const git = 'C:\\Program Files\\Git\\usr\\bin\\ssh.exe';
    it("takes Git's ssh over Windows' own 7.7p1", () => {
        expect(windowsSsh({ version: 'OpenSSH_for_Windows_7.7p1, LibreSSL 2.6.5', agentHasKeys: false, gitSsh: git })).toBe(git);
    });
    it("keeps Windows' ssh when its agent holds the keys", () => {
        expect(windowsSsh({ version: 'OpenSSH_for_Windows_7.7p1, LibreSSL 2.6.5', agentHasKeys: true, gitSsh: git })).toBe('ssh');
    });
    it("keeps a newer Windows ssh, and the only ssh there is", () => {
        expect(windowsSsh({ version: 'OpenSSH_for_Windows_9.5p1, LibreSSL 3.8.2', agentHasKeys: false, gitSsh: git })).toBe('ssh');
        expect(windowsSsh({ version: 'OpenSSH_for_Windows_7.7p1, LibreSSL 2.6.5', agentHasKeys: false })).toBe('ssh');
    });
});
