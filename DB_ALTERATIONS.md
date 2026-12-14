# Database alterations from Koito schema v2 to the TuneTrail schema (version 3)

TuneTrail started from Koito's SQLite database. A Koito 0.3 database sits at schema version 2. This file describes the single step from there to the TuneTrail schema, what happens to existing data, and what the resulting tables mean.

The schema is built by three files in `db/migrations_sqlite/`, run with goose: `001_initial_schema.sql` and `002_unique_mbid.sql` (Koito's own), and `003_consolidated_schema.sql`. A new database runs all three. A Koito database runs only the third.

## Which databases open

| Database | What happens |
| --- | --- |
| Koito schema 2 (`koito.db`) | A backup is taken, a copy is upgraded in one step and published as `tunetrail.db`. `koito.db` is not modified. |
| No database | A new `tunetrail.db` is created. |
| TuneTrail schema 3 with its mark | Opened as it is. |
| A development version of TuneTrail (schema 3 to 33) | **Refused at startup. The files are left unchanged.** |
| A newer schema than the binary knows | Refused. |

The development versions used the numbers 3 to 33 with other layouts, and an old database stopped at version 3 has the same version history as the final schema. They are told apart by `PRAGMA application_id`, which `003_consolidated_schema.sql` sets to `0x54545331`. Future migrations (004 onwards) keep the mark, so an old database is still refused when its number repeats a new one. A database rebuilt from a text dump (`sqlite3 .dump` or `.recover`) loses the mark and is refused too; restore a file copy or a `VACUUM INTO` backup instead.

There is no upgrade path from a development version. To keep its history, export every profile as JSON with the TuneTrail version that last opened it, move all database files (`tunetrail.db`, `koito.db` and their sidecar files) out of the data directory, start the new version and import each export into its profile.

## How the upgrade runs

- The server takes a consistent snapshot of the source first, including committed WAL pages, with permission `0600` (`koito.db.pre-tunetrail-*.bak`, or `tunetrail.db.pre-profiles-*.bak` when a schema 2 file already carries the new name).
- `003_consolidated_schema.sql` runs in **one transaction, with foreign keys enforced**. A failure at any statement, or a killed process, leaves the version 2 database as it was; the next start tries again.
- Data is copied before any trigger exists, so nothing is computed twice.
- The server then checks integrity, foreign keys, the account and profile pairing and the layout of every object against the embedded files.
- Going back is not supported by the migrations: the `Down` section aborts on purpose. Restore the backup.

The upgrade needs free disk space of about six times the size of `koito.db`. It does not run `VACUUM`: on synthetic histories the resulting file has no free pages left to give back.

## Where schema v2 starts

Version 2 is Koito's own layout. It has no concept of people, profiles or receipts.

- `artists`, `releases` and `tracks` hold the catalog. Each has a unique `musicbrainz_id` and one alias table: `artist_aliases`, `release_aliases`, `track_aliases`. An alias row has the name, a `source` and an `is_primary` flag. The primary alias is the display name, exposed through the views `artists_with_name`, `releases_with_title` and `tracks_with_title`.
- `artist_releases` and `artist_tracks` link artists to releases and tracks, each with `is_primary`.
- A track belongs to one release (`tracks.release_id`) and has a `duration` in seconds. Orphaned releases are deleted by a trigger.
- `users` has `username`, `role` (`admin` or `user`) and a password hash. `sessions` stores login sessions with an expiry. `api_keys` stores the keys that submit listens.
- `listens` has `track_id`, `listened_at` (Unix seconds), `user_id` and `client`. Its primary key is `(track_id, listened_at)`.

Koito databases created before upstream pull request 257 (April 2026) reached version 2 without two indexes, `idx_artist_aliases_artist_id` and `idx_listens_track_id_listened_at`. The upgrade creates them.

## What happens to existing data

| Data | Result |
| --- | --- |
| Accounts | Kept, with the same ID, name, role and password hash, and `status = 'active'`. An account without a password stops the upgrade. Sessions are kept. |
| Profiles | One new profile per account, **with the account's ID**. A single account gets the slug `default`, several get `user-<id>`. The display name is the user name. |
| API keys | Same IDs, secrets, labels and dates. `profile_id` is the owner's profile and `user_id` stays as attribution. IDs are never reused afterwards. |
| Catalog | Artists, releases, tracks, aliases and links are not changed. |
| Tracks | Each `tracks.id` becomes the `occurrences.id` of the same value. Recordings are numbered 1, 2, 3… in track order and take the track's MusicBrainz ID. |
| Listens | Same track, time, client and user, under the owner's profile. Each gets a random `event_id`, the origin `legacy` and an `export_sequence` that follows the order of the old rows. |
| Relay | Koito configured it with environment variables, not in the database. The first start associates it with the profile when there is exactly one, as an approved destination checked against the network policy. |

A row that points to a missing account or release stops the upgrade, and the database stays at version 2.

## Seeded rows

- `archive_identity`: one row with a random namespace for this database.
- `enrichment_providers`: `navidrome-subsonic` (priority 100, unavailable until configured) and `listenbrainz` (priority 200, through the profile's relay). The server adds the other providers at startup.

## Profiles and accounts

### listening_profiles

A profile is the owner of a listening history: `id`, a unique `slug` used in URLs, `display_name`, `avatar_image_id` or `avatar_icon`, `avatar_color`, `created_at`, `user_id`, `require_login` and `ingest_review`.

- `slug` is lowercase letters, digits and hyphens, 1 to 64 characters, with no hyphen at either end. A check constraint refuses reserved route names such as `admin`, `apis`, `image` and `chart`.
- `user_id` points to the owning account and is unique, so accounts and profiles are one to one. Triggers refuse a profile without an owner and a change of owner.
- `require_login` hides the listens from visitors who are not signed in.
- `avatar_color` is `NULL` (the theme colour) or a lower-case `#rrggbb` from the application's palette.
- `ingest_review` turns the duplicate review of the profile on (default) or off.

### Users, tokens and keys

`users.status` is `active` or `pending`. A pending account has an empty password and cannot sign in until the owner redeems a token. Triggers refuse deleting or demoting the last active administrator.

`account_tokens` holds at most one token per user: a SHA-256 hash of the secret (never the secret), `purpose` (`activation` or `reset`) and `expires_at`.

`api_keys.profile_id` says where a key submits listens. A trigger forbids moving a key to another profile.

## Identity: recordings, occurrences and events

- A **recording** is the song itself: `recordings` has an `id`, a unique `musicbrainz_id` and `mbid_source` (`legacy_declared` for an identifier a client sent, `validated` after MusicBrainz confirmed it).
- An **occurrence** is that song as it appears on a release, or on none: `recording_id`, optional `release_id`, `disc_number`, `track_number`, a unique `track_mbid` and `presented_title`. `legacy_track_id` links an occurrence to its `tracks` row; triggers keep the two in step.
- An **event** is one listen.

`occurrence_credits` stores the artist credit as the source gave it: `occurrence_id`, `position`, `name` and an optional `artist_id` when the name matched exactly one artist.

`recording_moves` remembers merges of recordings so they can be undone for 30 days.

### listens

| Field | Meaning |
| --- | --- |
| `export_sequence` | Row key. Never reused, even after the newest listen is deleted, so an export can resume without skipping or repeating rows. |
| `event_id` | Unique random hex string. Immutable. |
| `profile_id` | The profile that owns the listen. Cascade delete. |
| `track_id` | The occurrence. The name is historical. |
| `listened_at` | Unix seconds. |
| `user_id` | Attribution kept from before profiles. Not a foreign key. |
| `client` | The client name as submitted. |
| `origin` | Which writer created the row, from a fixed set: `legacy`, `listenbrainz_api`, `listenbrainz_import`, `lastfm_import`, `spotify_import`, `maloja_import`, `native_import`, `archive_restore`, `manual`. Immutable. |
| `duration_played` | Whole seconds actually played, or `NULL` when unknown. |

### Restoring exports

`archive_identity`, `archive_catalog` and `archive_events` support restoring an exported TuneTrail history. `archive_catalog` maps artists, releases and tracks of a file to local rows (`trusted` marks a mapping safe to reuse), and `archive_events` maps each restored listen to its source event, so restoring the same file twice adds nothing.

## Receipts: how a submission becomes a listen

Every submission from the API or an import file first becomes a receipt in `ingest_events`.

| Group | Columns | Meaning |
| --- | --- | --- |
| Identity of the receipt | `receipt_id`, `profile_id`, `source_instance_id`, `batch_id`, `item_ordinal`, `operation`, `received_at` | Which profile, which source (a row in `integrations`), which batch and position, and when it arrived. |
| Deduplication keys | `external_namespace`, `external_event_id`, `external_id_trusted`, `client_idempotency_key`, `batch_digest`, `file_digest`, `file_format`, `format_version` | Three unique partial indexes use these. |
| Time | `listened_at`, `original_time`, `original_offset`, `time_precision`, `time_semantics` | Whole Unix seconds, the time as the source stated it, its precision and whether it marks the start or the end of the play. |
| Source description | `source_type`, `adapter_version`, `schema_version`, `api_key_id` | Which adapter parsed it and which key sent it. The key has no foreign key, so removing it keeps the attribution. |
| Content | `original_snapshot`, `snapshot_digest`, `digest_version` | The submitted fields as JSON. Immutable, with the one exception below. |
| Decision | `state`, `identity_status`, `duplicate_decision`, `resolution_version`, `resolved_at`, `stored_reason_codes`, `stored_evidence`, `stored_rule_version` and the generated `reason_codes`, `evidence`, `rule_version` | An accepted receipt of the normal path stores no reason, evidence or rule: the generated columns derive them. |
| Result | `event_id`, `occurrence_id`, `recording_id` | What the receipt resolved to. |
| Work queue | `attempt_count`, `next_attempt_at`, `lease_owner`, `lease_until`, `work_version`, `parked_at`, `park_reason`, `retry_attempt_base`, `claim_attempt_base`, `reprocessed_at`, `reprocessed_by` | Leases, retries, parking and manual reprocessing. |
| Relay and views | `relay_admission_generation`, `health_source`, `health_client`, `inbox_key`, `inbox_metadata` | The relay destination generation at admission, and generated columns for the health pages. |

`state` is `received`, `pending_identity`, `pending_duplicate`, `retryable`, `invalid`, `accepted` or `duplicate`. `event_id` is set exactly when the state is `accepted` or `duplicate`, and the foreign key to `listens` cascades on delete.

`inbox_metadata` is `0` (complete), `1` (title or artist missing) or `2` (release, MusicBrainz IDs or duration missing).

### Retention of the received content

Two parts of the schema prepare the optional cleanup of old content (not implemented yet, so nothing clears content today):

- `trg_ingest_snapshot_immutable` allows exactly one change of `original_snapshot`: on an `accepted` or `duplicate` receipt, keeping its state, from content without a `cleared` key to content with an integer `cleared` key. The identity and the digests never change.
- `inbox_metadata` returns `$.cleared` when present, so the daily totals do not move when content is cleared.

### Tables around a receipt

- `integrations`: one row per source of a profile.
- `ingest_observations`: further variants received for a receipt, immutable. Variants of old invalid receipts can be purged.
- `ingest_revisions`: the history of decisions. An accepted receipt of the normal path is its own record.
- `ingest_normalizations`: what the profile's rules changed in a received listen.
- `ingest_discards`: the audit of receipts removed by hand. It outlives the receipt.
- `ingest_source_summary` and `ingest_inbox_daily`: caches kept by triggers for the health pages.
- `metadata_rules`: literal replacements, or removal of a prefix or suffix, per profile, applied to new player listens. New rules start inactive.

## Enrichment and metadata

- `enrichment_providers`: the registry of sources, with `enabled`, `available`, `priority`, the chains it serves and its eligibility.
- `enrichment_jobs` and `enrichment_provider_runs`: the work queue per receipt and the answers that changed something.
- `enrichment_received_artist_credits`: artist names that arrived with identifiers, kept by triggers.
- `metadata_values`: identifiers and declarations tied to the listen that supports them.
- `metadata_sources`, `descriptive_metadata`, `metadata_retries`: genres, tags, years, dates, country, ISRC and BPM per entity and source.
- `enrichment_absences` and `identity_absences`: definitive empty answers, so a source is not asked again.

## Relay: sending listens elsewhere

- `relay_destinations`: one row per profile with `url` and `token` (both `NULL` when no relay is configured) and the queue state: `generation`, `config_version`, `open_count`, pause and backoff fields, the worker lease and `awaiting_approval`, which is 1 only for a relay turned off (`pause_class` is `disabled`).
- `relay_allowlist`: exceptions to the network policy per host and port, saved by earlier versions; the settings pages no longer edit them.
- `outbox`: the delivery queue, one row per `(profile, destination, event, operation)`.
- `legacy_relay_binding`: one row that remembers which profile received the environment relay.

## Guard triggers worth knowing

The database enforces many rules itself:

- A profile always has an owner, which cannot change. A key cannot move to another profile.
- The last active administrator cannot be deleted or demoted.
- The identity and content of a receipt, a listen's event ID and its origin cannot be edited.
- A resolved listen cannot be moved to another occurrence, and an accepted receipt only changes its decision with a newer resolution version.
- Moving an occurrence to another recording adds a revision to every affected receipt in the same transaction.
- A shared or validated recording cannot change its MusicBrainz ID through a track.
- Descriptive metadata exists only while a listen of the profile supports it. Four of these triggers name indexes with `INDEXED BY`; a test fails if one of those indexes changes.

## How the tables connect

```
users 1 ── 1 listening_profiles 1 ── * api_keys
   │                 │
   │                 ├── 1 relay_destinations, * relay_allowlist
   │                 ├── * integrations ── * ingest_events ── * ingest_revisions, ingest_observations
   │                 │        │                 │               ingest_normalizations, enrichment_jobs
   │                 │        └── * outbox      ├──> occurrences, recordings
   │                 │                          └──> listens (event_id)
   │                 ├── * listens ──> occurrences ──> recordings
   │                 │                      ├──> releases ── * tracks
   │                 │                      └── * occurrence_credits ──> artists
   │                 ├── metadata_rules, ingest_discards, ingest_inbox_daily, ingest_source_summary
   │                 ├── metadata_values, descriptive_metadata, enrichment_absences, identity_absences
   │                 └── archive_catalog, archive_events
   └── 1 account_tokens, * sessions

artists ── * artist_aliases        releases ── * release_aliases        tracks ── * track_aliases
artists ── * artist_releases ── releases           artists ── * artist_tracks ── tracks
```

## From submission to a row in listens

1. A client posts a listen with an API key, or a file is imported. The key identifies the profile.
2. The server stores a receipt with state `received` and answers the client.
3. The resolver takes a lease, applies the profile's rules, matches artist, release and recording, and decides whether the listen is new.
4. A clear match becomes `accepted` and a row appears in `listens`; a repeat becomes `duplicate`; an unclear case waits for a person; repeated failures park the receipt.
5. If the profile has a relay that is on, an `outbox` row is created and delivered.

## Changing the schema from here

A change to the schema is a new file (`004_…`) on top of `003_consolidated_schema.sql`. The consolidated file is not edited after release. The development migrations 003 to 033 that it replaced remain in Git history. Tests now use the fixed manifests in `internal/db/sqlite/testdata/frozen_migrations.json` and `frozen_schema.json` to guard the approved schema; minimal unmarked fixtures verify harmless refusal of development databases without replaying the historical chain. Updating a schema reference requires explicit authorization for that schema change.
