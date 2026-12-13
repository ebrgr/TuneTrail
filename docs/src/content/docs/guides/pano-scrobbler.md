---
title: Setting up Pano Scrobbler
description: Use Pano Scrobbler (Android and desktop) as a TuneTrail player, and its known limitations.
---

## Server-side address and key

Pano Scrobbler accepts a custom ListenBrainz server, but its login screen adds the
trailing slash to the root and the adapter appends `1/` to every route. Configure
it with the base URL **without** the final `1`:

```text
https://your-tunetrail.example/apis/listenbrainz/
```

Use a person's TuneTrail API key as the token. Create and copy the key in
**My account → API keys**, or select the profile in the administration; see
[Setting up the Scrobbler](/guides/scrobbler) and [Listening profiles](/guides/profiles).
Each key sends to exactly one profile, so different people and devices stay separate.

## What the server accepts

This setup has **not yet been tried with the Pano Scrobbler app on a device**.
The behavior below was checked on the TuneTrail server with requests shaped like
the ones Pano sends.

- **Login** calls `GET /apis/listenbrainz/1/validate-token` and requires a
  `user_name` in the response. TuneTrail returns the profile slug there for a
  valid key. A revoked key still answers HTTP 200 with `"valid": false` and no
  `user_name`, so Pano reports an invalid token, and every submission with it
  receives 401 immediately.
- **Now playing** posts `listen_type: "playing_now"` with `?return_msid=true`
  and no timestamp. TuneTrail answers `{"status": "ok", "recording_msid": "…"}`
  (a [derived MSID](/reference/recording-msid)), shows the track in the
  profile's now-playing view, and stores nothing in history.
- **Single listens** and **import batches** from the offline queue are accepted
  with their original timestamps. Resending the same listen never creates a
  duplicate in history: the repeat is decided as a duplicate or waits in the
  review queue, depending on the profile's duplicate-review setting. A repeated
  request with the same `Idempotency-Key` header replays the original receipt.
- **Profile isolation** is enforced by the key: the same music sent with two
  keys lands in two independent histories.

## Known limitations

- Love/unlove uses `feedback/recording-feedback` with `score: 1` or `0` and
  a recording MBID or TuneTrail's [derived MSID](/reference/recording-msid).
  If a heard MSID has an MBID, the preference is saved by MBID; otherwise it
  remains an MSID preference. Metadata edits can change a derived MSID.
- Deleting a listen through the ListenBrainz `delete-listen` route remains unavailable.
- With the same key, the server answers the listen count
  (`user/{user}/listen-count`) and the top artists and tracks
  (`stats/user/{user}/artists` and `recordings`) of that key's own profile.
- History (`user/{user}/listens`), playing-now (`user/{user}/playing-now`),
  releases and listening activity (`stats/user/{user}/releases` and
  `listening-activity`) are available through the ListenBrainz API. See the
  [dashboard API reference](/reference/dashboard-api/) for shapes and limitations.
- These routes remain unavailable (404): `delete-listen`, `user/{user}/following` and `metadata/lookup`.
- The ISRC sent by Pano is currently ignored by the server; the listen is still
  recorded normally.
