# 477 · A computer that changed relays stayed on the old one

**Date:** 2026-12-25 · **Reported by:** ianjoyce_ (Discord, #bug-report)

## What happened

A saved computer moved its Remote Access to another relay. From then on every
desktop that had it saved failed with "The computer isn't connected to the
relay. On it, turn on Remote Access in Alma…", although Remote Access was on.
Adding it again with its new pairing link looked like it did nothing; only
forgetting it first, or restarting Alma, helped.

## Why

- A saved computer's id comes from its pairing key, which stays the same when
  the relay changes. So adding it again did refresh the saved link. But
  `RemoteHosts` keeps one tunnel per id, made once with the address of that
  moment, and nobody told it the link had changed. It went on dialling the old
  relay.
- The error is a 502 from the relay that was dialled. It didn't say which relay
  that was, so nothing pointed at the move.
- With the name left empty, adding again also replaced the name the user had
  given the computer with its host name.

## Fix

- `RemoteHosts.Relink(id)`: when the saved link differs from the one the
  tunnel was made from, the old tunnel closes and a new one dials. `hdmAdd`
  calls it after saving. An unchanged link leaves a working tunnel alone.
- The error names the relay and says to add the computer again with its new
  pairing link if it uses another relay now.
- A computer added again without a name keeps the name it has.

## Lesson

A long-lived connection made from saved settings needs a way to hear that the
settings changed. When an error comes from a server in between, name that
server: "not connected to the relay" is wrong as soon as there are two.

## Tests

- `internal/herdr`: `TestRemoteHostMovesToAnotherRelay`,
  `TestRemoteClientRelayRefusesOfflineHost`.
- `internal/app` (e2e tag): `TestE2EHdmAddedAgainOnAnotherRelay`, two loopback
  relays, the same pairing key.
