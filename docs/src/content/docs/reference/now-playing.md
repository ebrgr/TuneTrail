---
title: Now-playing API
description: Read a listening profile's active track through ListenBrainz.
---

`GET /apis/listenbrainz/1/user/{slug}/playing-now` returns the active track.
Public profiles need no key; protected profiles require
`Authorization: Token YOUR_PROFILE_KEY`. A browser session does not authorize
this ListenBrainz read.

Both legacy routes, `/apis/web/v1/profiles/{slug}/now-playing` and
`/apis/web/v1/now-playing`, return **404 without redirects**.

HTTP 200 uses the ListenBrainz envelope:

```json
{
  "payload": {
    "count": 1,
    "user_id": "casa",
    "playing_now": true,
    "listens": [{
      "user_name": "casa",
      "playing_now": true,
      "track_metadata": {
        "artist_name": "Example artist",
        "track_name": "Example track",
        "additional_info": {"duration_ms": 180000}
      }
    }]
  }
}
```

When nothing is playing, `payload.count` is zero and `payload.listens` is empty.
Check the count rather than the envelope's `playing_now`, which is always true.
The upstream shape has no `started_at`, local catalog ID or playback progress.
See [dashboard API compatibility](/reference/dashboard-api/).

## Internal playback lifetime

Players submit `playing_now` to `/apis/listenbrainz/1/submit-listens` with the
profile's API key. The optional `listened_at` supplies the playback start in Unix
seconds. TuneTrail accepts it only if it is no more than **5 seconds ahead of
receipt time**, and no older than the track's duration. When duration is unknown,
the maximum age is **10 minutes**. An implausible value falls back to receipt time.

Without `listened_at`, a new track starts at receipt time. A repeated notification
for the same resolved track in the same profile, while its cache entry is
still live, keeps the stored start. A plausible explicit `listened_at` replaces
the start even for a repeated track. Changing tracks starts a new playback;
returning to a previous track also starts a new playback. A notification received
after expiration starts a new playback even if the track is the same.

The entry expires at **start plus track duration**, or start plus **10 minutes**
when duration is unknown. Repeated timestamp-free notifications do not extend
that deadline. Playback state is isolated per profile and stored only in memory;
a server restart clears it. Missing or deleted tracks are cleared on read.

The internal start controls cache expiry and the browser's playback state;
it is not exposed by the ListenBrainz response. Clients cannot estimate progress
from this read. Notifications do not report pauses, seeks or playback speed.

`playing_now` updates the catalog and temporary playback state, without creating
a historical listen. Finalized `single` and `import` submissions continue through
the existing durable listening-history ingestion process.
