package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"strings"

	"github.com/ebrgr/TuneTrail/internal/enrichment"
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/google/uuid"
)

// metadataIdentityEvidence captures the per-profile identifier declarations used by a lookup.
func metadataIdentityEvidence(ctx context.Context, q enrichmentReader, c enrichmentClaim) (string, error) {
	var evidence string
	err := q.QueryRowContext(ctx, `SELECT coalesce(json_group_array(json_array(recording_id,artist_id,value,source,instance)), '[]') FROM (
 SELECT recording_id,artist_id,value,source,instance FROM metadata_values
 WHERE profile_id=? AND kind='mbid' AND recording_id=?
 UNION ALL
 SELECT recording_id,artist_id,value,source,instance FROM metadata_values
 WHERE profile_id=? AND kind='mbid' AND artist_id IN (
 SELECT artist_id FROM occurrence_credits WHERE occurrence_id=? AND artist_id IS NOT NULL
 UNION SELECT artist_id FROM artist_tracks WHERE track_id=?)
 ORDER BY recording_id,artist_id,value,source,instance)`, c.profile, c.recording, c.profile, c.occurrence, c.occurrence).Scan(&evidence)
	return evidence, err
}

// metadataLookupKey binds a negative answer to every known identifier in the request.
func metadataLookupKey(target enrichment.MetadataTarget) ([]byte, error) {
	id, err := uuid.Parse(target.MBID)
	if err != nil || id == uuid.Nil {
		return nil, fmt.Errorf("invalid metadata MBID")
	}
	if target.Entity != "release" || target.GroupMBID == "" {
		return id[:], nil
	}
	group, err := uuid.Parse(target.GroupMBID)
	if err != nil || group == uuid.Nil {
		return nil, fmt.Errorf("invalid release group MBID")
	}
	hash := sha256.Sum256(append(id[:], group[:]...))
	return hash[:16], nil
}

// metadataTargets selects only bound entities that this source has not answered conclusively.
func (s *Sqlite) metadataTargets(ctx context.Context, c enrichmentClaim, snap ingest.Snapshot, prior []enrichment.Declaration, source, instance string) ([]enrichment.MetadataTarget, error) {
	var targets []enrichment.MetadataTarget
	seen := map[string]bool{}
	uniquePrior := func(entity, name string) uuid.UUID {
		var found uuid.UUID
		for _, d := range prior {
			if d.Entity != entity || d.Field != "musicbrainz_id" || (entity == "artist" && !strings.EqualFold(d.Name, name)) {
				continue
			}
			id := uuidFromSnapshot(d.Value)
			if id == uuid.Nil {
				continue
			}
			if found != uuid.Nil && found != id {
				return uuid.Nil
			}
			found = id
		}
		return found
	}
	add := func(entity, name string, entityID int64, mbid string) error {
		id, err := uuid.Parse(mbid)
		if err != nil || id == uuid.Nil || entityID == 0 {
			return nil
		}
		column := map[string]string{"recording": "occurrence_id", "release": "release_id", "release-group": "release_id", "artist": "artist_id"}[entity]
		if column == "" {
			return fmt.Errorf("unknown metadata entity %q", entity)
		}
		target := enrichment.MetadataTarget{Entity: entity, Name: name, MBID: id.String()}
		if entity == "release" {
			if group := uuidFromSnapshot(snap.ReleaseGroupMBID); group != uuid.Nil {
				target.GroupMBID = group.String()
			}
		}
		key, err := metadataLookupKey(target)
		if err != nil {
			return err
		}
		var complete bool
		kindFilter := ""
		if entity == "release" {
			kindFilter = ` AND m.kind<>'first_release_date'`
		} else if entity == "release-group" {
			kindFilter = ` AND m.kind='first_release_date'`
		}
		query := `SELECT EXISTS(SELECT 1 FROM metadata_sources s WHERE s.source=? AND s.instance=? AND (
 (EXISTS(SELECT 1 FROM descriptive_metadata m WHERE m.profile_id=? AND m.source_id=s.id AND m.` + column + `=?` + kindFilter + `)
 AND NOT EXISTS(SELECT 1 FROM enrichment_absences a WHERE a.profile_id=? AND a.source_id=s.id AND a.` + column + `=? AND a.mbid IS NOT ?)) OR
 EXISTS(SELECT 1 FROM enrichment_absences a WHERE a.profile_id=? AND a.source_id=s.id AND a.` + column + `=? AND a.mbid=?)))`
		if err := s.db.QueryRowContext(ctx, query, source, instance, c.profile, entityID, c.profile, entityID, key, c.profile, entityID, key).Scan(&complete); err != nil {
			return err
		}
		if !complete {
			key := fmt.Sprintf("%s:%d:%s", entity, entityID, id.String())
			if !seen[key] {
				targets = append(targets, target)
				seen[key] = true
			}
		}
		return nil
	}
	recording := uuidFromSnapshot(snap.Recording, snap.MappedRecording)
	if recording == uuid.Nil {
		recording = uniquePrior("recording", "")
	}
	if err := add("recording", "", c.occurrence, recording.String()); err != nil {
		return nil, err
	}
	var releaseID sql.NullInt64
	var releaseMBID sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT o.release_id,r.musicbrainz_id FROM occurrences o LEFT JOIN releases r ON r.id=o.release_id WHERE o.id=?`, c.occurrence).Scan(&releaseID, &releaseMBID); err != nil {
		return nil, err
	}
	if !releaseMBID.Valid || uuidFromSnapshot(releaseMBID.String) == uuid.Nil {
		releaseMBID.String = uuidFromSnapshot(snap.ReleaseMBID, snap.MappedReleaseMBID).String()
	}
	if releaseID.Valid {
		entity, id := "release", releaseMBID.String
		if uuidFromSnapshot(id) == uuid.Nil {
			entity, id = "release-group", snap.ReleaseGroupMBID
		}
		if err := add(entity, "", releaseID.Int64, id); err != nil {
			return nil, err
		}
	}
	for i, name := range snap.ArtistCreditNames() {
		entityID := c.artists[name]
		if entityID == 0 {
			continue
		}
		var stored sql.NullString
		if err := s.db.QueryRowContext(ctx, `SELECT musicbrainz_id FROM artists WHERE id=?`, entityID).Scan(&stored); err != nil {
			return nil, err
		}
		id := uuidFromSnapshot(stored.String)
		for _, mapping := range snap.ArtistMbidMappings {
			if id == uuid.Nil && strings.EqualFold(mapping.Name, name) {
				id = uuidFromSnapshot(mapping.MBID)
			}
		}
		if id == uuid.Nil && len(snap.ArtistMBIDs) == len(snap.ArtistCreditNames()) {
			id = uuidFromSnapshot(snap.ArtistMBIDs[i])
		}
		if id == uuid.Nil && len(snap.MappedArtistMBIDs) == len(snap.ArtistCreditNames()) {
			id = uuidFromSnapshot(snap.MappedArtistMBIDs[i])
		}
		if id == uuid.Nil {
			id = uniquePrior("artist", name)
		}
		if err := add("artist", name, entityID, id.String()); err != nil {
			return nil, err
		}
	}
	return targets, nil
}

// storeEnrichmentAbsence stores a source-specific empty answer for one bound entity.
func storeEnrichmentAbsence(ctx context.Context, tx *sql.Conn, c enrichmentClaim, source, instance string, target enrichment.MetadataTarget, withMBID bool) error {
	if source == "" || instance == "" {
		return nil
	}
	var mbid any
	if withMBID {
		key, err := metadataLookupKey(target)
		if err != nil {
			return err
		}
		mbid = key
	}
	var column string
	var entityID int64
	switch target.Entity {
	case "recording":
		column, entityID = "occurrence_id", c.occurrence
	case "artist":
		column, entityID = "artist_id", c.artists[target.Name]
	case "release", "release-group":
		column = "release_id"
		var id sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT release_id FROM occurrences WHERE id=?`, c.occurrence).Scan(&id); err != nil {
			return err
		}
		entityID = id.Int64
	default:
		return nil
	}
	if entityID == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO metadata_sources(source,instance) VALUES(?,?)`, source, instance); err != nil {
		return err
	}
	// Replace the old MBID-specific answer atomically when the identifier changes.
	_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO enrichment_absences(profile_id,source_id,`+column+`,mbid) SELECT ?,id,?,? FROM metadata_sources WHERE source=? AND instance=?`, c.profile, entityID, mbid, source, instance)
	return err
}

// clearEnrichmentAbsence removes an obsolete negative answer after a successful replacement.
func clearEnrichmentAbsence(ctx context.Context, tx *sql.Conn, c enrichmentClaim, source, instance string, target enrichment.MetadataTarget) error {
	var column string
	var id int64
	switch target.Entity {
	case "recording":
		column, id = "occurrence_id", c.occurrence
	case "artist":
		column, id = "artist_id", c.artists[target.Name]
	case "release", "release-group":
		column = "release_id"
		var release sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT release_id FROM occurrences WHERE id=?`, c.occurrence).Scan(&release); err != nil {
			return err
		}
		id = release.Int64
	default:
		return nil
	}
	if id == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM enrichment_absences WHERE profile_id=? AND `+column+`=? AND source_id IN (SELECT id FROM metadata_sources WHERE source=? AND instance=?)`, c.profile, id, source, instance)
	return err
}

// metadataAnswerHasNoStoredValues recognizes a complete answer excluded by source-wide limits.
func metadataAnswerHasNoStoredValues(ctx context.Context, tx *sql.Conn, c enrichmentClaim, source, instance string, target enrichment.MetadataTarget) (bool, error) {
	var column, filter string
	var id int64
	switch target.Entity {
	case "recording":
		column, id = "occurrence_id", c.occurrence
	case "artist":
		column, id = "artist_id", c.artists[target.Name]
	case "release", "release-group":
		column = "release_id"
		if target.Entity == "release" {
			filter = ` AND m.kind<>'first_release_date'`
		} else {
			filter = ` AND m.kind='first_release_date'`
		}
		var release sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT release_id FROM occurrences WHERE id=?`, c.occurrence).Scan(&release); err != nil {
			return false, err
		}
		id = release.Int64
	default:
		return true, nil
	}
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM descriptive_metadata m JOIN metadata_sources s ON s.id=m.source_id WHERE m.profile_id=? AND m.`+column+`=? AND s.source=? AND s.instance=?`+filter+`)`, c.profile, id, source, instance).Scan(&exists)
	return !exists, err
}
