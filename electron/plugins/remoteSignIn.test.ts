import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
    __resetRemoteSignInForTests,
    cancelPrompt,
    completeCallback,
    listPrompts,
    offerCallback,
    offerLink,
    parseCallbackInput,
    runSignIn,
} from './remoteSignIn';

const AUTH_URL = 'https://auth.openai.com/oauth/authorize?client_id=x&state=abc123&code_challenge=y';
const CALLBACK = 'http://localhost:1455/auth/callback';

describe('remoteSignIn', () => {
    beforeEach(() => {
        __resetRemoteSignInForTests();
        vi.stubEnv('ALMA_HEADLESS', '1');
        vi.spyOn(console, 'log').mockImplementation(() => {});
    });
    afterEach(() => {
        vi.unstubAllEnvs();
        vi.restoreAllMocks();
    });

    it('offers links only while a sign-in is running, and only headless', async () => {
        expect(offerLink('cursor-auth', 'https://cursor.com/loginDeepControl?x=1')).toBe(false);

        let seen: number | undefined;
        await runSignIn(
            'cursor-auth',
            async () => {
                expect(offerLink('other-plugin', 'https://example.com')).toBe(false);
                expect(offerLink('cursor-auth', 'https://cursor.com/loginDeepControl?x=1')).toBe(true);
                seen = listPrompts().length;
            },
            () => undefined
        );
        expect(seen).toBe(1);
        expect(listPrompts()).toEqual([]);

        vi.stubEnv('ALMA_HEADLESS', '');
        await runSignIn(
            'cursor-auth',
            async () => {
                expect(offerLink('cursor-auth', 'https://cursor.com/x')).toBe(false);
            },
            () => undefined
        );
    });

    it('cancelling a link ends a sign-in that is still polling', async () => {
        const neverSignsIn = new Promise<string>(() => {});
        const running = runSignIn(
            'cursor-auth',
            () => {
                offerLink('cursor-auth', 'https://cursor.com/loginDeepControl?x=1');
                return neverSignsIn;
            },
            () => 'cancelled'
        );
        expect(cancelPrompt(listPrompts()[0].id)).toBe(true);
        await expect(running).resolves.toBe('cancelled');
        expect(listPrompts()).toEqual([]);
    });

    it('cancelling a callback reports a cancel, not the plugin failure', async () => {
        const running = runSignIn(
            'openai-codex-auth',
            () =>
                new Promise<string>(resolve => {
                    offerCallback('openai-codex-auth', AUTH_URL, CALLBACK, value => resolve(value ? 'signed-in' : 'plugin-failed'));
                }),
            () => 'cancelled'
        );
        cancelPrompt(listPrompts()[0].id);
        await expect(running).resolves.toBe('cancelled');
    });

    it('completes a callback from the pasted redirect address', () => {
        const resolve = vi.fn();
        offerCallback('openai-codex-auth', AUTH_URL, CALLBACK, resolve);
        const [prompt] = listPrompts();
        expect(prompt).toMatchObject({ kind: 'callback', url: AUTH_URL, callbackUrl: CALLBACK });

        expect(completeCallback(prompt.id, `${CALLBACK}?code=the-code&scope=openid&state=abc123`)).toEqual({ ok: true });
        expect(resolve).toHaveBeenCalledWith({ code: 'the-code', state: 'abc123' });
        expect(listPrompts()).toEqual([]);
        expect(completeCallback(prompt.id, `${CALLBACK}?code=again&state=abc123`).ok).toBe(false);
    });

    it('rejects an address from another sign-in and keeps waiting', () => {
        const resolve = vi.fn();
        offerCallback('openai-codex-auth', AUTH_URL, CALLBACK, resolve);
        const [prompt] = listPrompts();

        expect(completeCallback(prompt.id, `${CALLBACK}?code=c&state=other`).ok).toBe(false);
        expect(completeCallback(prompt.id, 'hello').ok).toBe(false);
        expect(resolve).not.toHaveBeenCalled();
        expect(listPrompts()).toHaveLength(1);
    });

    it('ends the flow on an OAuth error or a cancel', () => {
        const refused = vi.fn();
        offerCallback('openai-codex-auth', AUTH_URL, CALLBACK, refused);
        expect(completeCallback(listPrompts()[0].id, `${CALLBACK}?error=access_denied&state=abc123`).ok).toBe(false);
        expect(refused).toHaveBeenCalledWith(null);

        const cancelled = vi.fn();
        offerCallback('openai-codex-auth', AUTH_URL, CALLBACK, cancelled);
        expect(cancelPrompt(listPrompts()[0].id)).toBe(true);
        expect(cancelled).toHaveBeenCalledWith(null);
    });

    it('withdraws a callback when the flow ends another way', () => {
        const withdraw = offerCallback('openai-codex-auth', AUTH_URL, CALLBACK, vi.fn());
        withdraw();
        expect(listPrompts()).toEqual([]);
    });

    it('parses a full address, a query string or a bare pasted query', () => {
        expect(parseCallbackInput(`  ${CALLBACK}?code=a&state=b \n`)).toEqual({ code: 'a', state: 'b', error: undefined });
        expect(parseCallbackInput('localhost:1455/auth/callback?code=a&state=b')).toMatchObject({ code: 'a', state: 'b' });
        expect(parseCallbackInput('?code=a')).toMatchObject({ code: 'a' });
        expect(parseCallbackInput('code=a&state=b')).toMatchObject({ code: 'a', state: 'b' });
        expect(parseCallbackInput('')).toBeNull();
    });
});
