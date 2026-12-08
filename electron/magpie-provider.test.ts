import { describe, expect, it } from 'vitest';
import { magpieConnectTarget } from './magpie-provider';

describe('magpieConnectTarget', () => {
    const gw = 'http://127.0.0.1:3425/v1';
    it("lands Magpie's connector on the built-in card's record (Discord: Lifesign)", () => {
        expect(magpieConnectTarget({ type: 'openai', baseURL: gw }, () => true)).toEqual({ id: 'magpie', existing: true });
        expect(magpieConnectTarget({ type: 'openai', baseURL: gw }, () => false)).toEqual({ id: 'magpie', existing: false });
        expect(magpieConnectTarget({ type: 'custom', baseURL: 'http://localhost:3425/v1' }, () => false)?.id).toBe('magpie');
    });
    it('leaves every other create alone', () => {
        expect(magpieConnectTarget({ id: 'mine', type: 'openai', baseURL: gw }, () => true)).toBeNull();
        expect(magpieConnectTarget({ type: 'anthropic', baseURL: gw }, () => true)).toBeNull();
        expect(magpieConnectTarget({ type: 'openai', baseURL: 'http://192.168.1.9:3425/v1' }, () => true)).toBeNull();
        expect(magpieConnectTarget({ type: 'openai', baseURL: 'https://api.openai.com/v1' }, () => true)).toBeNull();
    });
});
