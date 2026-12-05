import { describe, expect, it } from 'vitest';
import { buildInviteLink, parseInviteLink } from './teamInvite';

const relay = 'https://alma-relay.yetoneful.workers.dev/c/abc123';

describe('parseInviteLink', () => {
    it('reads a bare relay link', () => {
        expect(parseInviteLink(`${relay}#Ab_c-9`)).toEqual({ hostUrl: relay, code: 'Ab_c-9', lan: [] });
    });

    it('reads the LAN hints behind the code', () => {
        expect(parseInviteLink(`${relay}#code,192.168.1.5:23111,10.0.0.3:23111`)).toEqual({
            hostUrl: relay,
            code: 'code',
            lan: ['http://192.168.1.5:23111', 'http://10.0.0.3:23111'],
        });
    });

    it('accepts a LAN address as the primary', () => {
        expect(parseInviteLink('http://192.168.1.5:23111#code,10.0.0.3:23111')).toEqual({
            hostUrl: 'http://192.168.1.5:23111',
            code: 'code',
            lan: ['http://10.0.0.3:23111'],
        });
    });

    it('finds the link inside a pasted chat message', () => {
        const pasted = `大佬，这是链接：${relay}#code,192.168.1.5:23111 。\n进不去的话告诉我`;
        expect(parseInviteLink(pasted)).toEqual({ hostUrl: relay, code: 'code', lan: ['http://192.168.1.5:23111'] });
    });

    it('survives full-width punctuation and line wraps at the commas', () => {
        const pasted = `${relay}＃code，\n192.168.1.5：23111， 10.0.0.3:23111`;
        expect(parseInviteLink(pasted)).toEqual({
            hostUrl: relay,
            code: 'code',
            lan: ['http://192.168.1.5:23111', 'http://10.0.0.3:23111'],
        });
    });

    it('ignores what is not a link', () => {
        expect(parseInviteLink('code')).toBeNull();
        expect(parseInviteLink('http://host#')).toBeNull();
        expect(parseInviteLink('')).toBeNull();
    });

    it('round-trips what buildInviteLink makes', () => {
        const link = buildInviteLink([relay, 'http://192.168.1.5:23111/', 'http://10.0.0.3:23111'], 'code')!;
        expect(link).toBe(`${relay}#code,192.168.1.5:23111,10.0.0.3:23111`);
        expect(parseInviteLink(link)).toEqual({ hostUrl: relay, code: 'code', lan: ['http://192.168.1.5:23111', 'http://10.0.0.3:23111'] });
    });
});

describe('buildInviteLink', () => {
    it('is null without an address and caps the hints', () => {
        expect(buildInviteLink([], 'code')).toBeNull();
        const many = ['http://a:1', 'http://b:2', 'http://c:3', 'http://d:4', 'http://e:5'];
        expect(buildInviteLink(many, 'code')).toBe('http://a:1#code,b:2,c:3,d:4');
    });
});
