/**
 * Test-only (server-go/PLAN.md "B16"): with ALMA_TEST_AUTH_BASE set
 * (contract.sh sets it for both servers), a subscription-auth request to
 * https://<host><path> goes to <base>/<host><path> instead, so the contract
 * suite's mock serves Anthropic's OAuth endpoints and GitHub's Copilot
 * endpoints, and the macOS keychain is not read. Mirrored by Go's
 * internal/authbase.
 */
export function authEndpoint(url: string): string {
    const base = process.env.ALMA_TEST_AUTH_BASE;
    if (!base || !url.startsWith('https://')) return url;
    return `${base.replace(/\/+$/, '')}/${url.slice('https://'.length)}`;
}

/** Whether the auth endpoints are redirected to a test mock. */
export function authTesting(): boolean {
    return !!process.env.ALMA_TEST_AUTH_BASE;
}

/** A Go bridge post (goBridgePost bound to one path). */
export type GoBridgePost = (body: unknown) => Promise<any>;
