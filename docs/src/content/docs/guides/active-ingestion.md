---
title: Listening history ingestion
description: How TuneTrail admits, resolves, reviews, and relays listens.
---

TuneTrail uses occurrence ingestion for ListenBrainz submissions and history
imports. Manual additions use the selected occurrence and report when a listen
already exists for the same profile, occurrence, and second.

For historical submissions, HTTP 200 means TuneTrail has saved the submission
for processing. The listen may take time to appear in the history. For a 503
response, respect `Retry-After` before resending. The import summary shows
**Pending** for submissions waiting on processing and **Duplicates** for
completed submissions the importer recognized. Duplicate review is on by
default. With review off, an indistinguishable repeat of the same track or
occurrence in the same second links to the existing listen. The occurrence
resolver keeps possible matches up to two seconds apart as separate listens.
In either mode it preserves distinct trusted event IDs from the same source
and identical rows at different positions in the same file.

For a non-file submission with the same trusted event ID and payload, the
original receipt keeps ownership of the key. When review is on and the
original already links to a listen, the first replay opens one review
receipt. Further replays reuse it.

## Review possible duplicates

In **Health → Pending reviews**, the profile owner or root can turn duplicate review on or off and open **View evidence** on a receipt.
Choose an existing listen and select **Accept as duplicate** to link the
receipt to it. **Keep as a separate listen** adds a listen at the submitted
time and queues relay delivery when eligible. Pending receipts do not count
toward listening statistics. Each decision records the signed-in account's ID
in the revision history.

At the top of **Health**, the counter shows the number of pending receipts for
the selected profile. **Accept all as duplicates** processes only receipts with
one recorded candidate that still exists. **Keep all as separate listens**
processes only receipts with a resolved occurrence and a valid submitted time.
Each action processes up to 25 eligible receipts in a single transaction. If
the batch changes while the page is open, refresh before submitting again.

Turning review off changes how new decisions are made. Receipts already in
the queue remain available. A submission conflict without a resolved track or
an existing candidate remains visible without decision buttons.

## Playback time

ListenBrainz submissions and imports can report playback time in
`track_metadata.additional_info`. TuneTrail uses `duration_played` (seconds)
if valid and otherwise converts `duration_played_ms` (milliseconds) to
seconds. The ListenBrainz fields accept JSON numbers and numeric strings.
TuneTrail ignores invalid values and still accepts the listen. Spotify imports
read `ms_played` for completed tracks. TuneTrail rounds down to whole seconds
and caps the stored value at the catalog track length when known.

A playback time of zero, or less than one second, is treated as unknown: some
clients send zero when they do not know the time, so the listen counts the whole
track in listening statistics and Rewind. The same applies when neither field
provides a valid measurement, a value is negative or not a number, or an older
export carries a zero: the stored value is `NULL` and the totals use the catalog
track length. If `duration_played` is zero and `duration_played_ms` has a valid
value, the milliseconds are used.

TuneTrail exports preserve the stored value for reimport. ListenBrainz relay
forwards the reported time in whole seconds so the destination can apply its
own catalog limit.

## Upgrade to schema 21

Set aside a 10-minute maintenance window. Pause submitting clients, finish import
jobs, and stop TuneTrail before creating a backup on the same host. Production
upgrades from Koito schema 2 directly to the current schema.

Use the current database filename in these commands. Keep the backup private
and keep the previous binary available until you have verified the upgrade.

```sh
umask 077
sqlite3 /path/to/koito.db ".backup /private/path/tunetrail-before-upgrade.db"
sqlite3 -readonly /private/path/tunetrail-before-upgrade.db "PRAGMA quick_check;"
```

Expect `ok`. Start the new binary and confirm that existing history and totals
are visible. Submit one test listen and confirm it reaches the history. Resume
writers once the checks pass. For development databases, resolve open v9
receipts and clear unlinked shadow receipts with the previous release before
retrying an upgrade that reports those receipts.

To roll back, stop TuneTrail and keep the upgraded database and its sidecars
together in a separate directory. Restore the verified backup to the original
filename in a clean directory without old WAL or SHM files. Run
`PRAGMA quick_check;` on the restored copy, start the previous binary, and
check the profile totals before allowing writes. Listens received after the
backup belong to the upgraded database.

## Upgrade to schema 28

This upgrade removes unused database structures. It also discards ingestion
receipts written by development versions that predate the current writer,
together with their diagnostics and queued relay items. Listens, the catalog and
profiles are kept. A database upgraded straight from Koito has none of these
receipts.

The upgrade rewrites every receipt. Keep free space for the automatic backup,
the write-ahead log and SQLite's temporary files before starting it. The
database file keeps the released space for later writes. To roll back, restore
the automatic `.pre-ingest-*.bak` copy as described above. Earlier versions
refuse to open the upgraded database.

## Occurrence-based ingestion

The occurrence resolver preserves the album and track position supplied by the
source when there is enough evidence to identify the occurrence. It supports
ListenBrainz submissions and ZIP archives, Last.fm, Spotify, Maloja, and
TuneTrail/Koito imports.

With occurrence writing, a listen with an artist and track title can be accepted
without an album. It counts toward the recording and the profile total and
appears under **Unknown release** when tracks are grouped by release. Occurrence
writing leaves the release empty even when the recording has a known album.
Linked artist credits also count in that profile's artist rankings, statistics,
activity, discovery dates, and artist history, once per artist for each listen.
Track pages and history show all received credits; an unlinked name is displayed
without an artist link and does not count as a catalog artist. Reading these
credits does not create artists or link unresolved names.
When accepting a listen without an album, an unknown artist name creates
an artist and subsequent listens reuse it. Exact names shared by multiple artists
remain unlinked. Merging those artists links exact unresolved credits in the same
transaction when the remaining artist is unique for every listening profile;
owner-import aliases remain scoped to their profile. Other unresolved credits can
be linked by a catalog manager from the track's **Edit** page: search for the
artist, then enter its ID beside the received credit and select **Link**. The form
also works without JavaScript. TuneTrail archive restoration follows the same
name rules for credits exported without an artist ID.
A matching title or exact alias and the same ordered artist credits reuse an
existing release-less occurrence. An explicit recording MusicBrainz ID
identifies the recording, and multiple matching occurrences stay pending.
The Inbox reports the missing album as incomplete metadata. Accepted listens
are eligible for relay, and v2 history archives preserve the empty release.
An artist and track title are required.

Identity conflicts remain pending. With duplicate review enabled, a possible
duplicate can also wait for a decision. Pending items are excluded from totals.

## Ingestion health

**Health** shows what ingestion has done for one profile. Open it from the
**+** menu: root finds it under **Administration**, above **Server
configuration**, and profile owners find it with their account links. The page
is also at `/admin/health?profile=<id>`. Only the profile's owner and root can
open it, always signed in, even when the profile is public.

- **Pending reviews** shows submissions awaiting a duplicate decision and
  lets you turn review on or off for the active profile.
- **Sources and last submission** lists the latest submission for each
  integration, source format and declared client, with the received time, time
  precision, and current relay delivery state. Use the next page to see older
  sources when the list spans multiple pages.
- **Relay queue and failures** shows the number of queued deliveries, the pause
  reason when the destination is paused, and the most recent open or failed
  deliveries with their attempt count and reason code.
- **Recent deduplication decisions** lists the latest 25 decisions with the
  mode, decision, reason code, rule version, time precision, and the recorded
  evidence: candidate count, time difference, matching recording ID, trusted
  external ID, and whether the album title differs from MusicBrainz.

The management page of a listen adds **Why is this listen here?** with its
source, received time, time precision, rule, reason code, and delivery state.
Listens saved before receipts existed show only their recorded origin, and the
missing fields read **Not recorded**. Times are shown in UTC.

The pages never show API keys, relay URLs or tokens, raw request bodies, or the
stored evidence documents. Deliveries and decisions of one profile never appear
on another profile's page.

## Durable ListenBrainz relay

The submission acknowledgement means the local receipts are committed. Only
eligible ListenBrainz API listens received after a relay destination is approved
can create delivery intents. Pending, invalid and duplicate decisions, file
imports, integrated sources, and playing-now updates do not create relay work.

The worker sends up to 100 events at a time. A destination that is unavailable
or rate-limited pauses independently. Shutdown preserves queued work for the
next run. Delivery is at least once, so a remote service can receive the same
event twice. This can happen after a crash following remote acceptance, a
failed local commit of the 2xx result, or cancellation while the remote
outcome is unknown. TuneTrail still tries to record a 2xx observed before
cancellation.

| Destination | Duplicate handling for an exact re-delivery |
| --- | --- |
| ListenBrainz | Unique combination of user, track, and `listened_at`. |
| Koito | Primary key on `track_id` and `listened_at`. |
| TuneTrail | A possible duplicate can be held for review. |
| Maloja and multi-scrobbler | To be confirmed in the relay trial. |

These keys describe receiver behavior. TuneTrail cannot guarantee that an
individual destination will suppress a re-delivery.
Changing the URL stops eligibility for the former destination. A response to
an old URL that arrives after the change leaves the item failed as
`destination_changed`, even if the old server accepted it. Explicit retry
can send it to the new destination.

Save the URL and token to create a draft. In the profile's relay settings or
**Server → Relay exceptions by destination**, an instance administrator chooses
**Allow this relay** and confirms the destination. The draft has no relay network
traffic and creates no outbox entries. Only listens received after approval will
be sent, including when older receipts are still awaiting resolution. Probe the
destination with **Test approved relay** after approval.

Loopback and link-local addresses need destination exceptions. A literal IP
can be reviewed with the specific exceptions shown on the confirmation page.
For named destinations, confirmation resolves the host and verifies all
addresses against the existing policy. Add any required HTTP or private CIDR
permissions for that host and port through the root relay permissions API before
approving. Cloud metadata and other forbidden ranges stay blocked.

**Upgrading from v11:** By default, HTTP and LAN relays on non-administrator
profiles stop delivering until an instance administrator grants the required
permissions. The upgrade can seed eligible exceptions for administrator
profiles only. A DNS lookup failure at startup postpones delivery briefly and
does not seed an exception. The next attempt applies the current network policy.
If an existing administrator relay on the LAN needed a seeded exception, root
must add it when the next attempt reports `private_network_not_allowed`.

Larger databases need more free disk space and may take longer to upgrade.
Budget for the live database, WAL, and physical backup to coexist, and plan a
maintenance window before serving requests.

The **Relay** section above the exceptions offers two instance-wide permissions.
Each defaults to false and requires restart. The saved and running values and
their origins are displayed in the panel. The file equivalent is:

```toml
[relay]
allow_http = false
allow_private_network = false
```

Both flags apply to **every profile, including non-root owners**. With
`allow_private_network` enabled, any profile owner can reach LAN services
via GET `{base}/validate-token` and POST `{base}/submit-listens`. Prefer
destination exceptions. Loopback and link-local addresses still need
per-destination exceptions. Permanently forbidden ranges remain blocked.

The dialer checks permissions in this order:

1. Forbidden endpoints and ranges always stay blocked, including cloud metadata
   and the blocked IPv6 translation ranges.
2. A global permission applies to its corresponding restriction, except that loopback and link-local access always needs a destination exception.
3. A matching host:port exception can allow HTTP or a specific reserved CIDR.
4. Without permission, cleartext and reserved networks stay blocked.

The API also supports changing exceptions and resuming a saved, approved relay
under `/apis/web/v1/profiles/{slug}/relay`.

Relay warnings include the configured scheme, host and port, a stable reason,
and the range category when applicable. They omit DNS answers, paths, queries
and credentials. The root panel shows the last pause reason and an instruction
after failed revalidation. Non-root users receive only the policy or network
class.

The saved token is omitted from the admin response and from the HTML field.
Leave it blank to keep the same credential for the displayed URL, or supply a
new token when changing the URL.

Every physical SQLite backup or full database copy is as sensitive as the
live database. It preserves password hashes, API keys, and any configured
relay token in plaintext, where present in the source schema. TuneTrail creates
automatic backups alongside the database with owner-only permissions
(`0600`), including `.pre-relay-delivery-*.bak`, `.pre-occurrence-ingest-*.bak`,
and `koito.db.pre-tunetrail-*.bak`. Preserve those permissions on copies. Keep
backups out of shared locations, do not send them to third parties, and protect
or delete them using the same procedures as the live database. History exports,
the administrative relay GET, and relay diagnostics omit the token.

Deleting history removes the relay work for those events, including the record
that a listen was sent.

Shutdown stops new delivery claims and gives in-flight HTTP a bounded grace
period. The supplied Compose deployment allows 30 seconds for shutdown.
Outside Compose, Docker's default 10-second stop can interrupt shutdown if the
host is slow. Configure a longer stop timeout when deploying that way.

### Relay configuration recovery on schema 12

The relay editor saves a canonical URL. Scheme and host are lowercase, the
default port is omitted, and the endpoint path is preserved. The admin GET
returns the saved form.

Use TuneTrail's relay editor to repair the saved URL or revoke the relay.
A direct update to `profile_relays` through the standalone `sqlite3` CLI or
Python can fail with `no such function: tt_relay_canonical`. The schema uses
that function to compare endpoint identities, and TuneTrail registers it on
its own SQLite connections. Keep the relay triggers in place.

If the application cannot be recovered, stop TuneTrail and restore the
SQLite-consistent `.pre-relay-delivery-*.bak` snapshot into a clean data
directory before starting the schema 11 build. Keep the newer database
separately because restoring the backup rolls back later local changes.

## Permanent failures

The active resolver makes up to five automatic attempts for transient failures,
with waits of 1, 2, 4, and 8 minutes. After the fifth failure it parks the
receipt and keeps the original submission and its idempotency key. Each
resolution attempt has a 100-second deadline within its 120-second lease.
Occurrence proof has a 20-second deadline within the attempt. A timeout follows
the same retry schedule. On worker shutdown, the lease can be recovered without
spending a retry. An unreadable listen time or snapshot is recorded as invalid
and closes without further automatic attempts.

Open **Health** in the administration menu and look under **Permanent failures**.
The heading shows the total and the list shows the 25 most recently parked
receipts. The profile owner can view their own queue, and root can select any
profile. After correcting the cause, select **Reprocess** to queue the receipt
immediately, or **Reprocess all** to queue every parked receipt for the selected
profile. Both actions grant a fresh five-attempt budget and append an audit revision with the
account ID and time. The receipt also stores these details for its latest
reprocessing.

The displayed attempt count tracks all claims for that receipt, including
recoveries after an interrupted attempt. If a receipt still needs processing
after 25 claims, the resolver parks it with the reason `lease_exhausted`.
Reprocessing a receipt parked for `lease_exhausted` allows five more claims.
Reprocessing a receipt parked for `retry_exhausted` restores the full 25-claim
budget. SQLite schema v18 starts a fresh claim budget for existing
receipts while preserving their lifetime counts and retry state. To return to
schema v17, restore the `.pre-ingest-reprocess-*.bak` backup made during the
upgrade.

### Inbox and Outbox

Open **Ingestion health** for your profile. The **Inbox** groups stored receipts
by API key and client. Use the source and time filters to see the last 24 hours,
7 days, or 30 days. File imports have their own group. Receipts recorded before
key attribution appear under **Unknown key**. If you delete a key, existing
receipts show **Removed key** with its internal ID. The Inbox displays key
labels and internal IDs.

Expand a group to see the current outcomes for receipts in the selected window.
The window uses the time TuneTrail received the record. A replay that reuses a
receipt still counts as one receipt. Requests rejected before a receipt is
created are outside these totals. Missing metadata means the title or artist
is absent. Incomplete metadata means the title and artist are present but the
album, duration, or a MusicBrainz recording, release, or artist ID is missing.
Each category can show one example with its title, artist, receipt time, and
client. Use the review and permanent failure sections to resolve pending reviews
or reprocess parked receipts.

The **Outbox** shows relay delivery status, including queued deliveries, pauses,
and failures.

### Discard receipts without a listen

Profile owners and root can use **Discard** in **Ingestion health** to remove
parked, pending, or invalid receipts that have no listen and no active resolution
lease. For a single receipt, open it and select **Confirm discard**. To
discard all eligible receipts for the profile, open **Discard all eligible
receipts**, check the displayed total, and select **Confirm discard** once.

The server deletes the confirmed set in transactions of up to 500 receipts.
If the queue changes, the operation stops and completed transactions stay
discarded. Reload the page to review the remaining receipts before confirming
again.

Discarding permanently deletes the receipt and keeps one audit entry per
discard, including for trusted replays of the same receipt ID. Each entry
contains the receipt ID, previous state and reason codes, discard time, and
acting account ID. After a successful discard, up to 500 entries older than
90 days are removed from that profile. Deleting the profile or purging all
data also removes these entries.

Use listen deletion for receipts linked to a listen. Listens already sent to
a relay remain at the destination.
