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

The exchange below is verified against the TuneTrail server with Pano-shaped
requests and dummy data. Device checks are pending; see the next section.

- **Login** calls `GET /apis/listenbrainz/1/validate-token` and requires a
  `user_name` in the response. TuneTrail returns the profile slug there for a
  valid key. A revoked key still answers HTTP 200 with `"valid": false` and no
  `user_name`, so Pano reports an invalid token, and every submission with it
  receives 401 immediately.
- **Now playing** posts `listen_type: "playing_now"` with `?return_msid=true`
  and no timestamp. TuneTrail answers `{"status": "ok"}`, shows the track in the
  profile's now-playing view, and stores nothing in history.
- **Single listens** and **import batches** from the offline queue are accepted
  with their original timestamps. Resending the same listen never creates a
  duplicate in history: the repeat is decided as a duplicate or waits in the
  review queue, depending on the profile's duplicate-review setting. A repeated
  request with the same `Idempotency-Key` header replays the original receipt.
- **Profile isolation** is enforced by the key: the same music sent with two
  keys lands in two independent histories.

## Check before you rely on it

The following still needs a real Pano Scrobbler on a device; the server side
above was verified with tests only. Run it once on Android and once on a
desktop build, then record the Pano version and the results in the issue.

1. Add your TuneTrail server as **ListenBrainz (custom server)** with the base
   URL above and a fresh profile key. Confirm the account registers (a `user_name`
   is required; if the login fails, check the server debug log for the requested
   path — it never contains your token).
2. Play a track. Confirm the track appears in **TuneTrail's** now-playing view
   for that profile, then let it finish and confirm exactly one listen in the
   profile history with the time it was actually played.
3. Stop the network (airplane mode or a firewall rule) for a couple of tracks,
   reconnect, and confirm the batch arrives as one `import` with the original
   timestamps and no duplicates.
4. Revoke the key in TuneTrail while Pano is still running. Confirm Pano rejects
   the next submission and a new login with the same key reports an invalid
   token; other profiles' keys keep working.
5. Open Pano's history, charts, loved tracks and delete actions against the
   custom server. They use routes TuneTrail does not serve and should show an
   error or stay empty. Confirm the app still records new listens afterwards.

## Known limitations

- TuneTrail never returns a `recording_msid`, even when `return_msid=true` is
  requested. Pano tolerates the missing field for submission, but features that
  need an msid degrade: deleting a listen is ignored and love/unlove is skipped
  when the track has no MusicBrainz ID. Supporting msids would require storing
  them per listen; it is proposed separately and not implemented yet.
- The browsing surfaces Pano uses outside submission are unavailable (404):
  `user/{user}/listens`, `user/{user}/playing-now`,
  `stats/user/{user}/releases`, `stats/user/{user}/listening-activity`,
  `feedback/recording-feedback`, `delete-listen`, `user/{user}/following` and
  `metadata/lookup`. Pano works as a sender; use the TuneTrail web pages for
  history, charts and statistics.
- The ISRC sent by Pano is currently ignored by the server; the listen is still
  recorded normally.
