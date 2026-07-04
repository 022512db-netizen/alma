// Anti-forgery state manager for the desktop "Sign in with Google" relay flow.
//
// The desktop opens the community web app in the system browser; after sign-in
// the browser is navigated back to a loopback callback on this desktop with the
// minted relay token. Because that callback is a bare GET that a malicious page
// could also trigger, every flow carries an unguessable single-use `state` that
// must have been issued by begin() on THIS desktop and not yet consumed/expired.

import { randomBytes } from 'crypto';

const STATE_TTL_MS = 10 * 60 * 1000;

export class MobileRelayOAuthFlow {
    /** state → expiry epoch ms */
    private states = new Map<string, number>();

    constructor(
        private readonly communityUrl: string,
        private readonly now: () => number = () => Date.now()
    ) {}

    /** Start a flow: issue a state and the community URL to open in the browser. */
    begin(loopbackPort: number): { state: string; url: string } {
        this.sweep();
        const state = randomBytes(16).toString('base64url');
        this.states.set(state, this.now() + STATE_TTL_MS);
        const url = `${this.communityUrl.replace(/\/+$/, '')}/connect-desktop?redirect_port=${loopbackPort}&state=${state}`;
        return { state, url };
    }

    /** Validate + consume a state (single-use). Returns false if unknown/expired. */
    consume(state: string): boolean {
        this.sweep();
        const expiry = this.states.get(state);
        if (expiry === undefined) return false;
        this.states.delete(state);
        return expiry >= this.now();
    }

    private sweep(): void {
        const t = this.now();
        for (const [state, expiry] of this.states) {
            if (expiry < t) this.states.delete(state);
        }
    }
}

/** A relay token is a JWT — reject anything that isn't three dot-separated parts. */
export function looksLikeRelayToken(token: unknown): token is string {
    return typeof token === 'string' && token.split('.').length === 3 && token.length > 20;
}
