---
title: Metadata rules
description: Correct the title, artist and album of new listens with literal rules and a preview.
---

A metadata rule corrects text that a player sends in the same way every time,
such as ` [Official Video]` at the end of a title or ` - Topic` after an artist
name. The rules belong to the server: one list applies to every listening
profile, and only administrators can see and change it. Open **Server
configuration → Metadata rules**.

## Write a rule

| Choice | Options |
| --- | --- |
| Field | Title, artist or album |
| Action | Replace exact value, remove prefix or remove suffix |
| Origin | Empty for every player, or the exact player or client name |

The text is compared literally. Capital letters and spaces count, and there are
no wildcards or regular expressions. To remove ` [Official Video]` without
leaving a trailing space, type the space before the bracket.

Rules run from top to bottom, and each one receives the result of the previous
one. Use **Move up** and **Move down** to change the order. A change that would
leave a field empty, or with spaces only, is skipped. A rule never fills a field
the listen does not have.

An artist rule runs on the artist text and on each name of the artist list,
separately. If it would turn two artists that carry identifiers into one name,
the artist text stays as received.

The server holds up to 50 rules, with up to 200 characters in each text.

## Preview before turning it on

A new or changed rule is off. **Preview** runs the rules that are on, plus the
chosen one, over recent listens that players sent to any profile. Each listen is
compared with the history of its own profile. For each matching listen it shows the received and corrected text, the rules in order, the catalog
entry and the duplicate check, with and without the rules. The preview saves
nothing and does not consult external services, so a result that depends on
MusicBrainz can differ when the listen is processed.

## What changes and what does not

- Rules apply to listens that players send to any profile after the rule is
  turned on. Existing history, file imports and manual listens keep their text.
- The corrected text is used by the catalog, the duplicate check and metadata
  lookups. The catalog is shared, so the resulting name appears there for every
  profile.
- Identifiers such as MBID and ISRC never change and keep priority over text.
  When only the received text matches an existing entry through an identifier or
  an album position, or when the corrected text would leave the listen waiting
  for identification, TuneTrail uses the received text for that listen. The
  preview says when this happens.
- The relay forwards the text received from the player.
- TuneTrail keeps the received submission unchanged. Resending it, or retrying
  its processing, uses the result decided when it first arrived, even if the
  rules changed since.

Turning off or deleting a rule affects only later listens.

## Upgrading from per-profile rules

Before version 4 of the database each profile had its own rules. The upgrade
joins them into the server list: identical rules become one, an administrator's
copy comes first, and only rules an administrator had turned on stay on. Other
rules arrive turned off, so an administrator can preview them before turning
them on. No rule is removed.
