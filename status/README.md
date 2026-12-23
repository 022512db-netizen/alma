# status.alma.now

A Cloudflare Worker that checks Alma's public services every minute and shows
the result, with 90 days of history and the incidents of the past 14 days.

| Service | Probe | Down when |
| --- | --- | --- |
| Remote access relay | `relay.alma.now/healthz`, plus a request for an unregistered connect code that must come back `502` + `x-alma-tunnel-offline` (proves the Durable Object routing, not only the Worker) | either fails |
| Live view relay (TURN) | mints a short-lived credential from Cloudflare Realtime TURN with the relay's TURN key, as the relay does for each live view | the key is refused or the answer has no TURN servers (counts as *degraded* in the headline: live views fall back to other paths) |
| Updates & downloads | the four `latest*.yml` feeds and a `HEAD` of each feed's first file (size must match) | no feed readable; a missing feed or file is *degraded*. Feeds on different versions (a release publishing) are only noted |
| Website & docs | `alma.now/`, `alma.now/docs/` | home fails (docs failing is *degraded*) |
| Accounts & community | `community.alma.now/` serves the Alma Community page | it doesn't |

A failing service is probed again 3 s later in the same run. A failure in two
runs in a row opens an incident (starting at the first); the next good run
closes it. Answers slower than 5 s count as degraded.

The page also checks the relay from the visitor's own browser, so someone who
can't connect sees whether the relay is down or their route to it is.

`GET /api/status` returns the same as JSON (CORS open).

## Develop

```sh
cd status
npm test                       # node:test, no dependencies
npm run dev                    # wrangler dev; trigger a run with
curl 'http://localhost:8787/__scheduled?cron=*+*+*+*+*'
```

## Deploy

```sh
cd status && npm run deploy    # wrangler deploy; custom domain status.alma.now
```

The TURN probe needs the relay's Cloudflare TURN key as two secrets:
`npx wrangler@4 secret put TURN_KEY_ID` and `… TURN_KEY_API_TOKEN`.

Results live in one SQLite Durable Object (`StatusStore`): raw runs for two
days, per-day run counts and incidents for about 100 days.
