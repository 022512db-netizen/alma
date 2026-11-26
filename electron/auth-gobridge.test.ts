import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';

const dataDir = path.join(os.tmpdir(), `alma-auth-gobridge-${process.pid}`);
const netFetch = vi.fn(async () => {
    throw new Error('network must not be used while the Go server owns the store');
});

vi.mock('./headless/electron-shim', () => ({
    app: { getPath: () => dataDir },
    safeStorage: { isEncryptionAvailable: () => false },
    shell: { openExternal: vi.fn() },
    net: { fetch: netFetch },
}));
vi.mock('./claude-cli-model', () => ({ findClaudeBinary: () => null }));
vi.mock('./network', () => ({ networkFetch: netFetch }));

const { claudeSubscriptionService } = await import('./claude-subscription-service');
const { copilotService } = await import('./copilot-service');
const { authEndpoint, authTesting } = await import('./auth-endpoint');

function bridge(answer: (body: any) => unknown = () => ({ value: null })) {
    const bodies: any[] = [];
    const post = vi.fn(async (body: any) => {
        bodies.push(body);
        return answer(body);
    });
    return { post, bodies };
}

describe('claude subscription through the Go bridge', () => {
    it('sends each call as an op and returns its value', async () => {
        const { post, bodies } = bridge((b) => {
            switch (b.op) {
                case 'getAccessToken':
                    return { value: 'tok' };
                case 'isAuthenticated':
                    return { value: true };
                case 'fetchAvailableModels':
                    return { value: [{ id: 'claude-x' }] };
                default:
                    return {};
            }
        });
        claudeSubscriptionService.useGoServer(post);
        const tokens = { accessToken: 'a', refreshToken: 'r', expiresAt: 1 } as any;

        expect(await claudeSubscriptionService.getAccessToken()).toBe('tok');
        expect(await claudeSubscriptionService.isAuthenticated()).toBe(true);
        expect(await claudeSubscriptionService.fetchAvailableModels()).toEqual([{ id: 'claude-x' }]);
        await claudeSubscriptionService.fetchAvailableModels({ force: true });
        await claudeSubscriptionService.importTokens(tokens);
        await claudeSubscriptionService.logout();
        expect(await claudeSubscriptionService.getUserProfile()).toBeUndefined();

        expect(bodies).toEqual([
            { op: 'getAccessToken' },
            { op: 'isAuthenticated' },
            { op: 'fetchAvailableModels', force: false },
            { op: 'fetchAvailableModels', force: true },
            { op: 'saveTokens', tokens },
            { op: 'logout' },
            { op: 'getUserProfile' },
        ]);
        expect(netFetch).not.toHaveBeenCalled();
    });

    it('turns {error} into the service error', async () => {
        const { post } = bridge(() => ({ error: 'No refresh token available' }));
        claudeSubscriptionService.useGoServer(post);
        const err = await claudeSubscriptionService.refreshTokens().catch((e) => e);
        expect(err).toBeInstanceOf(Error);
        expect(err.name).toBe('ClaudeSubscriptionServiceError');
        expect(err.message).toBe('No refresh token available');
    });
});

describe('copilot through the Go bridge', () => {
    it('sends each call as an op, with custom headers in their order', async () => {
        const { post, bodies } = bridge((b) => (b.op === 'listAccounts' ? { value: [{ id: 'acc1' }] } : { value: 'ct' }));
        copilotService.useGoServer(post);

        expect(await copilotService.listAccounts()).toEqual([{ id: 'acc1' }]);
        expect(await copilotService.getTokenForAccount('acc1', { 'X-B': '2', 'X-A': '1' })).toBe('ct');
        await copilotService.getToken();
        await copilotService.getModels();
        await copilotService.fetchModels('acc1');
        await copilotService.logout();
        await copilotService.saveCopilotToken('gho_x');

        expect(bodies).toEqual([
            { op: 'listAccounts' },
            { op: 'getTokenForAccount', accountId: 'acc1', customHeaders: { 'X-B': '2', 'X-A': '1' }, headerOrder: ['X-B', 'X-A'] },
            { op: 'getToken' },
            { op: 'getModels', accountId: '' },
            { op: 'fetchModels', accountId: 'acc1' },
            { op: 'logout', accountId: '' },
            { op: 'saveCopilotToken', accessToken: 'gho_x', accountId: '' },
        ]);
        expect(netFetch).not.toHaveBeenCalled();
    });

    it('turns {error} into the service error', async () => {
        const { post } = bridge(() => ({ error: 'Account not found: nope' }));
        copilotService.useGoServer(post);
        const err = await copilotService.getTokenForAccount('nope').catch((e) => e);
        expect(err.name).toBe('CopilotServiceError');
        expect(err.message).toBe('Account not found: nope');
    });
});

describe('authEndpoint', () => {
    afterEach(() => {
        vi.unstubAllEnvs();
    });

    it('leaves URLs alone without a test base', () => {
        vi.stubEnv('ALMA_TEST_AUTH_BASE', '');
        expect(authEndpoint('https://api.github.com/user')).toBe('https://api.github.com/user');
        expect(authTesting()).toBe(false);
    });

    it('routes https URLs to the test base, as Go does', () => {
        vi.stubEnv('ALMA_TEST_AUTH_BASE', 'http://127.0.0.1:9/');
        expect(authEndpoint('https://api.github.com/user?x=1')).toBe('http://127.0.0.1:9/api.github.com/user?x=1');
        expect(authEndpoint('http://plain/x')).toBe('http://plain/x');
        expect(authTesting()).toBe(true);
    });
});
