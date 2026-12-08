---
title: Setting up the Scrobbler
description: Configure per-profile player API keys and optional ListenBrainz forwarding.
---

## Create a profile and get its key

Open Settings using the sidebar button or `\`, then open **Administration** and
sign in as the administrator. Use the credentials configured at installation;
change the initial password if you used the defaults.

Select a person in **Manage profile**, or create a profile with a display name,
URL name and optional photo/icon. Each new profile receives an initial API key.
The **API keys** section lets the administrator copy, label, create and revoke
keys for that profile. A phone and music server can use different keys belonging
to the same person. Revoking a key preserves existing history.

Configure the player with the base URL `{your_tunetrail_address}/apis/listenbrainz/1`
and that person's TuneTrail API key as its ListenBrainz token. The submission endpoint
is `/apis/listenbrainz/1/submit-listens`; requests use
`Authorization: Token YOUR_KEY`. The key determines the destination profile.
Each request is limited to 1,000 listens and a 16 MiB HTTP body. Split larger
batches into smaller requests; oversized bodies receive HTTP 413.

Listeners browse public profiles without signing in. The root `/` shows profile
selection; `/<slug>` opens a particular profile. See [Listening profiles](/guides/profiles)
for administration and upgrade details.

## Forward a profile to another server

Open **My account → Relay** (an administrator opens the profile in the administration):

1. Enter the destination base URL, such as `https://api.listenbrainz.org/1` or
   `https://another-server.example/apis/listenbrainz/1`. Do not append `/submit-listens`.
2. Enter that person's token from the destination server. This is a separate
   credential from the key supplied to the player; the tab shows it to the profile
   owner and to administrators.
3. Use **Test** to check the address and the token. The test does not save or submit a listen.
4. Choose **Save** to store both values and turn the relay on.

The tab shows whether the relay is on, off or not configured. Each profile forwards only
its own incoming player submissions. Different people can use the same server
with different external tokens; reusing one external token sends their listens
to the same external account. Do not configure a loop between TuneTrail instances.

To stop forwarding, choose **Turn off**, which keeps the configuration, or
**Delete**, which removes the saved URL and token. Both preserve local history and
discard deliveries still in the queue. Save to turn the relay on again.
Forwarding is asynchronous. Eligible listens use a persistent delivery queue;
playing-now notices are sent once on a best-effort basis. Historical imports,
edits and deletions are not synchronized to the destination.

Relays are configured only in the administration, one destination per profile. The
two network policies for all destinations are in the `[relay]` section of `conf.toml`;
see the [configuration reference](/reference/configuration). The former
`ENABLE_LBZ_RELAY`, `LBZ_RELAY_URL` and `LBZ_RELAY_TOKEN` variables, with either
prefix, were removed: the server ignores them and warns at startup. Relays already
saved keep working. After upgrading from a Koito that used them, save the address and
token on the profile before reconnecting players; listens received before that are
not forwarded.

## Fill in missing MusicBrainz IDs

TuneTrail can look up missing recording and artist IDs for new player submissions.
After the player, catalog and configured Subsonic library, it searches MusicBrainz
for an unambiguous recording matching the artist, album and available duration.
This search works without a forwarding account and can be disabled with
`TUNETRAIL_DISABLE_MUSICBRAINZ`. It sends only artist, track and album names to
MusicBrainz; duration is checked locally. If an ID is still missing, approved
forwarding to `https://api.listenbrainz.org/1` enables a ListenBrainz lookup.

The ListenBrainz lookup uses the profile's forwarding token and sends the artist credit,
track title, and album title when available. A missing recording ID requires
the album title as matching evidence. For tracks with multiple artists,
TuneTrail matches each missing ID to a named credit.

Lookup happens after TuneTrail accepts the listen. TuneTrail leaves unresolved
IDs blank and retains matched IDs as ListenBrainz declarations with their
observation time in v2 exports. Stop forwarding for the profile to disable
this lookup. Custom forwarding servers do not enable this feature.

## NaviBeat statistics (first delivery)

Your existing player key can also read **its own profile's statistics, including
when the profile is private**. New keys work the same way; there is no separate
read permission or token format. Keep every key safe like a password. Revoke a
lost device's key in **API keys**; that immediately stops both reading and sending.
Other profiles' private statistics remain inaccessible to that key.

To try it on your device:

1. Copy your existing profile key, or create another in **My account → API keys**
   (an administrator can select the profile under Administration).
2. In NaviBeat, open **Settings → Scrobbling & stats → Use my own server**.
   For the address, try `https://your-tunetrail.example/apis/listenbrainz`
   (include a deployment subpath before `/apis` if needed). Use your full key as
   the token, and the profile's URL name (slug) as the username, for example
   `maria` from `/maria`. A server display name can be `TuneTrail`.
3. Connect and enable **Your ListenBrainz shelf**. Check the listen count,
   top artists and top tracks against the same profile in TuneTrail. Try a private
   profile too; its own key should still work.
4. If it fails, inspect the server's debug log for `ListenBrainz request` and the
   requested `path`. This log excludes headers and query strings. Never share the
   token. Tell the maintainer the NaviBeat version and paths requested.

The address above assumes NaviBeat appends `/1`: its closed-source client does
not publish the exact URL contract. If logs show a duplicated or missing `/1`,
try the base ending in `/apis/listenbrainz/1` or adjust the entered base to obtain
`/apis/listenbrainz/1/validate-token`. Device compatibility remains unconfirmed;
no new key format is introduced. See the [NaviBeat own-server guide](https://navibeat.app/wiki/use-my-own-server).

This delivery implements only `GET /1/user/{slug}/listen-count`,
`GET /1/stats/user/{slug}/artists` and `/recordings`, in addition to the existing
submission and token-validation routes. The mapping of NaviBeat's shelf to these
three routes is an assumption based on its documentation, pending the device
check. Feedback, recommendations, history, playing-now reads, releases,
listening activity and deletion are unavailable (404, with no effect).

Statistics accept `range` (`all_time` by default), `count` (25 by default,
0–1000), and `offset` (0 by default, 0–10000). Invalid or excessive values return
400. Following ListenBrainz, `week`, `month`, `year`, `quarter` and `half_yearly`
mean the previous complete calendar period in UTC; `this_week`, `this_month`
and `this_year` select the current calendar period. Empty results are JSON arrays,
since TuneTrail computes statistics on demand. All-time includes undated
listens; its `from_ts: 0` is a sentinel, not a date assigned to them.

Public profiles allow anonymous statistics reads. A supplied Authorization header
must contain a valid key for the requested profile; invalid or cross-profile
credentials never fall back to public access or a browser session. Private and
missing profiles both return 404 when access is denied. Responses use
`Cache-Control: private, no-store`. Token validation uses an Authorization header
and returns HTTP 200 with `valid: false` for an invalid/revoked key, HTTP 400
without a token; submission still returns 401 for an invalid key. This follows
the [ListenBrainz validation contract](https://listenbrainz.readthedocs.io/en/latest/users/api/core.html#get--1-validate-token),
except that query-string tokens are deliberately unsupported.
