import { describe, expect, it } from 'vitest';
import { platformSkillOffered } from './skillsManager';

describe('platformSkillOffered', () => {
    it('offers the Mac-only skills on an Apple silicon Mac', () => {
        expect(platformSkillOffered('darwin', 'arm64')).toEqual({ screenshot: true, 'computer-use': true, voice: true });
    });
    it('holds voice back on an Intel Mac', () => {
        expect(platformSkillOffered('darwin', 'x64')).toEqual({ screenshot: true, 'computer-use': true, voice: false });
    });
    it('offers none of them on Windows or Linux', () => {
        for (const p of ['win32', 'linux']) {
            expect(platformSkillOffered(p, 'x64')).toEqual({ screenshot: false, 'computer-use': false, voice: false });
        }
    });
});
