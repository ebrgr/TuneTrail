---
title: Now-playing API
description: Read a listening profile's active track and estimated playback start.
---

`GET /apis/web/v1/profiles/{slug}/now-playing` returns the active track for a
listening profile. It follows the profile's listening visibility: public profiles
can be read without signing in; protected profiles require an authorized session.
`GET /apis/web/v1/now-playing` is the legacy form for a server with one profile;
with multiple profiles, use the explicit slug (the legacy form returns HTTP 409).

When a track is playing, HTTP 200 includes the existing `currently_playing` and
`track` fields, plus `started_at`, an integer Unix timestamp in **seconds**:

```json
{
  "currently_playing": true,
  "started_at": 1795860000,
  "track": {
    "id": 42,
    "title": "Example track",
    "duration": 180
  }
}
```

The example shortens `track`; its other existing metadata fields are unchanged.
When nothing is playing, `currently_playing` is `false` and **`started_at` is
omitted**. The existing empty `track` object remains in the response.

## How the start is chosen

Players submit `playing_now` to `/apis/listenbrainz/1/submit-listens` with the
profile's API key. The optional `listened_at` supplies the playback start in Unix
seconds. TuneTrail accepts it only if it is no more than **5 seconds ahead of
receipt time**, and no older than the track's duration. When duration is unknown,
the maximum age is **10 minutes**. An implausible value falls back to receipt time.

Without `listened_at`, a new track starts at receipt time. A repeated notification
for the **same resolved track in the same profile**, while its cache entry is
still live, keeps the stored start. A plausible explicit `listened_at` replaces
the start even for a repeated track. Changing tracks starts a new playback;
returning to a previous track also starts a new playback. A notification received
after expiration starts a new playback even if the track is the same.

The entry expires at **start plus track duration**, or start plus **10 minutes**
when duration is unknown. Repeated timestamp-free notifications do not extend
that deadline. Playback state is isolated per profile and stored only in memory;
a server restart clears it. Missing or deleted tracks are cleared on read.

## Estimating progress

A client can estimate elapsed playback as `current Unix seconds - started_at`,
clamped between zero and the known duration. This is an **estimate**: a
`playing_now` notification does not report pauses, seeks or playback speed. A
clock difference can also affect the estimate. This API does not provide live
progress updates or add a progress bar to TuneTrail.

`playing_now` updates the catalog and temporary playback state, **without creating
a historical listen**. Finalized `single` and `import` submissions continue through
the existing durable listening-history ingestion process.
