# relay.alma.now

The relay that Alma's desktop and mobile apps use by default. It runs
**[alma-relay](https://github.com/yetone/alma-relay)**, the open-source relay,
unchanged. This directory holds only the deployment: the pinned version
(`package.json`) and the Cloudflare config (`cloudflare/wrangler.jsonc`).

Protocol, editions, self-hosting, E2E and the security model are documented
in that repo. Changes to the relay itself land there first, then get pinned here.

## Deploy

```sh
cd relay-server
npm ci
npm run deploy        # wrangler deploy, from cloudflare/
```

To upgrade, bump the tag in `package.json`, run `npm install`, run Alma's relay
tests (below), and deploy.

What relay.alma.now sets on top of the defaults:

- `LOCATION_HINT=auto` (`DEFAULT_LOCATION_HINT=apac`): each desktop's tunnel lives in its nearest macro-region (`apac`, `enam`, `wnam`, `weur`), with parallel cross-region discovery and `apac:<hash>` backward compatibility. Roll back to single-region by setting `LOCATION_HINT=apac`.
- `LEGACY_FALLBACK=0`: skips probing legacy un-hinted `<hash>` Durable Objects (all desktops have migrated under hinted tunnels since `v1.1.0`), reducing cross-region fallback/evict calls by 25%. Roll back with `LEGACY_FALLBACK=1`.
- `FLOW_STREAM_WINDOW_KB=16384`: raises the protocol-3 per-stream window from `1 MiB` to `16 MiB` (`16×` high-RTT BDP ceiling; auto-scales `ack` eager threshold from `64 KiB` to `512 KiB` = `8×` fewer `ack` frames, and Cloudflare `QUEUE_MARK` to `1 MiB` = `4×` fewer `pull()` wakeups). Roll back with `FLOW_STREAM_WINDOW_KB=1024`.
- `FLOW_BODY_WINDOW_KB=16384`: raises the protocol-2/3 streamed upload body window from `4 MiB` to `16 MiB` (`4×` high-RTT upload BDP ceiling). Roll back with `FLOW_BODY_WINDOW_KB=4096`.
- `RELAY_TOKEN_SECRET`: the community-account gate (below).
- APNs, FCM and TURN, for iPhone and Android notifications and the live browser view.

## Community-account gate

The same `RELAY_TOKEN_SECRET` is set on this relay and on the Alma
account service (alma.now). It works like this:

1. A signed-in user mints a relay token at `/connect-desktop`
   (`POST /relay/token`).
2. They paste it into desktop Alma (**Settings → Remote Access → Alma account
   token**), and the desktop presents it when registering.
3. The relay verifies the token: HS256, audience `alma-relay`, unexpired,
   with a `sub`. Only then does it allow the tunnel.

So only community accounts can use the public relay, and each tunnel carries a
user id for metering and revocation. A desktop without a valid token is told
`RELAY_TOKEN_MESSAGE` and closed with `4401`.

## Tests

From the repo root, these run Alma's real `MobileRelayClient` against this
relay:

- `node scripts/relay-e2e.mjs`: tunnel, Node edition.
- `node scripts/relay-e2e-crypto.mjs`: E2E; asserts that no plaintext reaches the relay.
- `node scripts/relay-auth-e2e.mjs`: account gate, under `wrangler dev`.
