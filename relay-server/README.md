# Alma Relay Server

> **Self-hosting?** Use the open-source edition at
> [github.com/yetone/alma-relay](https://github.com/yetone/alma-relay), with
> Docker + automatic HTTPS, a Deploy-to-Cloudflare button, and docs. This
> directory is the production deployment of `relay.alma.now` (community-account
> gate, Asia-Pacific tunnel migration). Protocol changes must land in both.

A tiny self-hostable reverse tunnel that lets the **Alma mobile app** control a
**desktop Alma** from anywhere — no port forwarding, no VPN.

```
desktop Alma ──outbound WSS──▶ relay ◀──HTTPS/WSS── phone
```

The desktop dials **out** to the relay and registers with the SHA-256 hash of a
connect code it generated locally. The phone talks to
`https://relay.host/c/<code>/…` exactly as if it were the desktop backend; the
relay matches the hashed code and tunnels HTTP, SSE streams, and WebSockets
over the desktop's connection. The relay stores nothing on disk and only ever
sees code **hashes** in memory.

Two interchangeable editions speak the same wire protocol — pick one:

| Edition | Where it runs | Best for |
| ------- | ------------- | -------- |
| `index.mjs` (Node) | Any box you own | VPS / homelab, full control |
| `cloudflare/` (Workers + Durable Objects) | Cloudflare's edge | Zero servers, free tier, TLS included |

## Run — Node edition

```bash
# bare node (>= 18)
cd relay-server && npm install && node index.mjs

# docker
docker build -t alma-relay . && docker run -p 8787:8787 alma-relay
```

Put it behind any TLS-terminating proxy (Caddy, nginx, Cloudflare) and use the
`https://` URL in Alma's **Settings → Remote Access**.

## Run — Cloudflare edition

One Durable Object per desktop (named by the sha256 of the connect code) holds
the agent WebSocket via the Hibernation API, so an idle pairing consumes
almost nothing. Works on the **Workers Free plan** (SQLite-backed DO); TLS and
a `*.workers.dev` URL come for free.

```bash
cd relay-server/cloudflare
npx wrangler deploy                 # prints https://alma-relay.<your-subdomain>.workers.dev
# optional: gate agent registration
npx wrangler secret put RELAY_REGISTRATION_KEY
```

Then put the `https://alma-relay.<subdomain>.workers.dev` URL into
**Settings → Remote Access**. Local development / testing:

```bash
npx wrangler dev --port 18790 --local
pnpm tsx ../../scripts/relay-e2e.mjs http://127.0.0.1:18790
```

Caveat: Durable Object WebSocket messages are capped at 32 MiB, so the
Cloudflare edition rejects request bodies over 24 MB (the Node edition allows
128 MB).

### Caddy example

```
relay.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

## Environment

| Variable                 | Default   | Meaning                                                        |
| ------------------------ | --------- | -------------------------------------------------------------- |
| `PORT`                   | `8787`    | Listen port                                                     |
| `HOST`                   | `0.0.0.0` | Bind address                                                    |
| `RELAY_REGISTRATION_KEY` | _(none)_  | If set, desktops must present this shared key to register       |
| `RELAY_TOKEN_SECRET`     | _(none)_  | If set (Cloudflare edition), desktops must present a per-user relay token signed by the community API with this same secret. Gates the public relay by Alma account and enables per-user metering. Takes precedence over `RELAY_REGISTRATION_KEY`. Set via `wrangler secret put RELAY_TOKEN_SECRET` on both the relay and `community-api`. |
| `APNS_KEY_FILE` / `APNS_KEY` | _(none)_ | APNs auth key (`.p8`, PEM) — turns on phone notifications (see below). Cloudflare: `wrangler secret put APNS_KEY < AuthKey.p8`. |
| `APNS_KEY_ID`            | _(none)_  | The APNs key's id (10 characters)                              |
| `APNS_TEAM_ID`           | _(none)_  | Apple developer team id                                        |
| `APNS_TOPIC`             | `me.yetone.alma` | Bundle id the notifications are addressed to             |

### Phone notifications (APNs)

The iOS app's WebSocket dies the moment the phone locks, so "a reply finished" or "Alma has a question" can only reach a pocketed phone through Apple Push. The desktop never holds the APNs key: it sends the relay a `push` frame (one entry per registered device token, with the ready-made APNs payload), the relay signs a provider token with the `.p8` key and forwards each entry to `api.push.apple.com` (or the sandbox host for `environment: "development"` tokens), and answers `pushed` with per-token results so the desktop can forget tokens Apple reports as dead (`410`, `BadDeviceToken`, `Unregistered`). Without an APNs key the relay answers `unsupported` and the desktop stays quiet. The phone registers its token with the desktop over the normal tunnel (`POST /api/mobile/push-devices`), so a self-hosted relay with its own key works exactly like the public one.

### Community-account gate (public relay)

To run the relay as a shared service for all Alma users, set the same
`RELAY_TOKEN_SECRET` on both this relay and the `community-api` worker. A
signed-in user mints a relay token at `/connect-desktop`
(POST `/relay/token`), pastes it into desktop Alma (**Settings → Remote
Access → Alma account token**), and the desktop presents it when registering.
The relay verifies the token (HS256, audience `alma-relay`, unexpired) before
allowing the tunnel — so only community accounts can use the public relay, and
each tunnel carries a user id for metering/revocation. Self-hosters who leave
`RELAY_TOKEN_SECRET` unset keep an open (or `RELAY_REGISTRATION_KEY`-gated)
relay.

## End-to-end encryption

With E2E on (default for new pairings, toggle in **Settings → Remote Access**),
the relay is a blind pipe — it only ever forwards ciphertext:

- Phone and desktop run an **authenticated ECDH handshake** over one bridged
  socket and derive an AES-256-GCM session. The connect code is mixed into the
  key derivation, so an active man-in-the-middle (including the relay operator)
  who doesn't know the code cannot establish a session — the key-confirmation
  step fails and both sides abort.
- **Forward secrecy**: ephemeral keys per session; a later code leak doesn't
  decrypt past captured traffic.
- The relay routes by `sha256(routingToken)` where `routingToken` is a one-way
  derivation of the code — so the relay never even sees the code, let alone the
  keys. The code travels only inside the pairing QR/deep link, desktop→phone.

The relay code (both editions) is unchanged by this: E2E rides entirely inside
the existing bridged-WebSocket forwarding, which is what makes "the relay can't
read it" verifiable. See `scripts/relay-e2e-crypto.mjs` — it asserts no
plaintext marker ever appears in the bytes sent to the relay.

## Security model

- The connect code is a 256-bit random secret generated on the desktop. Anyone
  who has it has full access to that desktop's Alma backend — treat it like a
  password. Regenerate it from the desktop Settings at any time to revoke.
- The relay routes by `sha256(routingToken)` (E2E) or `sha256(code)`
  (plaintext); codes/tokens are never persisted or logged.
- Always deploy behind TLS. The relay itself speaks plain HTTP/WS. (With E2E the
  payload is encrypted regardless, but TLS still protects routing metadata.)
- One relay can serve many desktops; each desktop has its own code.

## Endpoints

- `GET /healthz` — liveness + connected agent count
- `GET /agent` (WebSocket) — desktop agents register here
- `ANY /c/<code>/…` — tunneled HTTP/WebSocket traffic for one desktop
