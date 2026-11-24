import { describe, expect, it, vi } from 'vitest';

// Only the pure data-URL check is under test; core's imports reach the database.
vi.mock('../database-sqlite', () => ({ databaseService: {} }));
vi.mock('./service', () => ({}));
vi.mock('./host', () => ({ TeamHostListener: class {} }));

import { inlineBase64Payload, TeamCore } from './core';

describe('TeamCore.teamName', () => {
    const teamName = (deps: object) => TeamCore.prototype.teamName.call({ deps } as unknown as TeamCore);
    it('is the custom team name, else the organizer name', () => {
        expect(teamName({ hostName: () => 'Org', teamName: () => 'Night Shift' })).toBe('Night Shift');
        expect(teamName({ hostName: () => 'Org', teamName: () => '' })).toBe('Org');
        expect(teamName({ hostName: () => 'Org' })).toBe('Org');
    });
});

describe('inlineBase64Payload', () => {
    it('matches /^data:([^;,]+);base64,([A-Za-z0-9+/=]+)$/', () => {
        const re = /^data:([^;,]+);base64,([A-Za-z0-9+/=]+)$/;
        for (const url of [
            'data:image/png;base64,iVBORw0KGgo=',
            'data:image/png;base64,',
            'data:image/png;base64,iVBOR w0=',
            'data:image/png;base64,iVBOR\nw0=',
            'data:;base64,AA',
            'data:a;b;base64,AA',
            'data:a,b;base64,AA',
            'data:text/plain,hello',
            'http://x/y.png',
            'data:image/png;base64,AA-_',
        ]) {
            const m = re.exec(url);
            expect(inlineBase64Payload(url), url).toBe(m ? m[2].length : null);
        }
    });

    it('takes an over-limit image without a deep regex', () => {
        const n = Math.floor((8 * 1024 * 1024 * 4) / 3) + 4;
        expect(inlineBase64Payload('data:image/png;base64,' + 'A'.repeat(n))).toBe(n);
        expect(inlineBase64Payload('data:image/png;base64,' + 'A'.repeat(n) + '!')).toBe(null);
    });
});
