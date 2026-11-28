package sqlite

// occurrenceArtistRelations gives each linked artist one contribution per occurrence,
// even when a legacy relation and repeated occurrence credits coexist.
// This is a statement-local expression; it does not change the schema or link artists.
const occurrenceArtistRelations = `(SELECT artist_id,track_id FROM artist_tracks
 UNION SELECT artist_id,occurrence_id AS track_id FROM occurrence_credits WHERE artist_id IS NOT NULL)`

// occurrenceArtistCredits preserves unlinked names and the first received credit order.
// Linked credits use the current catalog name; an unlinked credit has ID zero for display only.
const occurrenceArtistCredits = `WITH credits AS (
 SELECT a.artist_id,n.name,a.is_primary,0 AS position FROM artist_tracks a
 JOIN artists_with_name n ON n.id=a.artist_id WHERE a.track_id=?
 UNION ALL
 SELECT c.artist_id,COALESCE(n.name,c.name),c.position=0,c.position FROM occurrence_credits c
 LEFT JOIN artists_with_name n ON n.id=c.artist_id WHERE c.occurrence_id=?
)
SELECT COALESCE(artist_id,0) AS id,name,MAX(is_primary) AS is_primary
FROM credits GROUP BY artist_id,CASE WHEN artist_id IS NULL THEN name ELSE '' END
ORDER BY MAX(is_primary) DESC,MIN(position),name`

// occurrenceArtistNames compares the full credit set, including names without catalog links.
const occurrenceArtistNames = `(SELECT a.artist_id,a.track_id,n.name FROM artist_tracks a
 JOIN artists_with_name n ON n.id=a.artist_id
 UNION SELECT c.artist_id,c.occurrence_id,COALESCE(n.name,c.name) FROM occurrence_credits c
 LEFT JOIN artists_with_name n ON n.id=c.artist_id)`

// occurrenceTitles includes standalone entries in name-based personal history deletion.
const occurrenceTitles = `(SELECT o.id,COALESCE(o.presented_title,t.title,'') AS title
 FROM occurrences o LEFT JOIN tracks_with_title t ON t.id=o.legacy_track_id)`
