# Alma Relay Server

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

## Run

```bash
# bare node (>= 18)
cd relay-server && npm install && node index.mjs

# docker
docker build -t alma-relay . && docker run -p 8787:8787 alma-relay
```

Put it behind any TLS-terminating proxy (Caddy, nginx, Cloudflare) and use the
`https://` URL in Alma's **Settings → Remote Access**.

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
| `RELAY_REGISTRATION_KEY` | _(none)_  | If set, desktops must present this key to register (multi-user) |

## Security model

- The connect code is a 256-bit random secret generated on the desktop. Anyone
  who has it has full access to that desktop's Alma backend — treat it like a
  password. Regenerate it from the desktop Settings at any time to revoke.
- The relay routes by `sha256(code)`; codes are never persisted or logged.
- Always deploy behind TLS. The relay itself speaks plain HTTP/WS.
- One relay can serve many desktops; each desktop has its own code.

## Endpoints

- `GET /healthz` — liveness + connected agent count
- `GET /agent` (WebSocket) — desktop agents register here
- `ANY /c/<code>/…` — tunneled HTTP/WebSocket traffic for one desktop
