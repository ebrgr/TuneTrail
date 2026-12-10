# External collectors: test results

Source material for the website, from tests run on 10 December 2026 (ISSUE-085).
The setup guide is `docs/src/content/docs/guides/collectors.md`.

## What was tested

| Software | Version |
| --- | --- |
| TuneTrail | 0.0.172 |
| multi-scrobbler | 0.21.6, commit `9838aef`, run from source |
| Scrobblet | v0.11.1 plus 6 commits, commit `15c5157` |

The tests used temporary servers and made-up listening data. Scrobblet read from a
simulated WiiM device.

Three server setups were tried: one public profile, two profiles, and one profile
that requires sign-in.

## multi-scrobbler

multi-scrobbler can send to TuneTrail through its `koito` client or its
`listenbrainz` client. Which one works depends on the server.

| Server | `koito` | `listenbrainz` | `listenbrainz` with `refreshEnabled: false` |
| --- | --- | --- | --- |
| One public profile | Plays recorded | Refused at start | Refused at start |
| Two profiles | Fails to start (409) | Starts, records nothing (404) | Plays recorded |
| One profile with sign-in | Fails to start (404) | Not tested | Plays recorded |

The `koito` client reads the history through two addresses that do not name a
profile, so TuneTrail cannot tell which one it means when there are several. A
working `koito` setup therefore stops working after a second profile is added, at
the latest on the next start of multi-scrobbler.

With `refreshEnabled: false`, multi-scrobbler does not compare new plays with the
history already in TuneTrail. TuneTrail still checks for duplicates when a play
arrives, and sending the same play twice kept a single entry in the test.

## Scrobblet

Scrobblet recorded plays with both its `koito` and `listenbrainz` targets, with one
profile and with two. With two profiles, the plays went to the profile that owns
the API key. The time stored for each play is when Scrobblet saw the track end.

## Deezer and TIDAL

TuneTrail has no source of its own for either service. None of the options below
were tested with a Deezer or TIDAL account.

- Pano Scrobbler reads what the Deezer or TIDAL app is playing on the same Android
  or desktop device.
- multi-scrobbler has a Deezer source that reads the account history through an
  unofficial method. Its documentation warns that this likely breaks Deezer's
  terms and requires Premium.
- TIDAL Hi-Fi, an unofficial desktop app, can send ListenBrainz plays by itself.

## Not tested

A real WiiM device, Spotify, Deezer, TIDAL, TIDAL Hi-Fi, Pano Scrobbler on a
device, and multi-scrobbler in Docker or through its web panel.
