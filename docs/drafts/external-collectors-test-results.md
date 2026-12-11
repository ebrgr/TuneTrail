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

The ISSUE-085 results below describe TuneTrail 0.0.172, before decision-025:

| Server | `koito` | `listenbrainz` with `refreshEnabled: false` |
| --- | --- | --- |
| One public profile | Plays recorded | Refused at start |
| Two profiles | Fails to start (409) | Plays recorded |
| One profile with sign-in | Fails to start (404) | Plays recorded |

ISSUE-317 changes the two slugless Koito history reads (`/apis/web/v1/stats`
and `/apis/web/v1/listens`) to select the profile belonging to the player key.
This supports public and private profiles regardless of the number of profiles.
Use `koito.json` with the server root URL for all of these setups. Replace the
previous `listenbrainz.json` workaround and remove `refreshEnabled: false`.
The key can read its own history, but it grants no access to other profiles or
management routes. Invalid and revoked credentials are denied even with a valid
session cookie.

The ISSUE-317 tests used the same multi-scrobbler commit against the v0.0.179
base plus the issue change, with history refresh enabled:

| Server | `koito` | Final history after existing + new + repeated new play |
| --- | --- | --- |
| One public profile | Starts and preloads history | 2 listens |
| One private profile | Starts and preloads history | 2 listens |
| Two private profiles | Starts and preloads selected history | Selected: 2; other: 1 |

Each profile started with one fictional listen. The client skipped that existing
listen, submitted the new one once, and the source detected the repeated new
play as a duplicate.

The repeatable collector test and duplicate comparisons for ISSUE-317 are in
`backlog/evidencias/issue-317/`; all data is fictional. The ListenBrainz namespace
is unchanged by ISSUE-317, and these Koito reads do not establish ListenBrainz
API parity.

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
