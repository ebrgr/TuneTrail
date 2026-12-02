package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/enrichment"
)

type enrichmentReasonKey struct {
	profile          int32
	occurrence       int64
	source, instance string
}

// reviewEntities resolves only entities supported by the selected profile's own listens.
func reviewEntities(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, profile int32, item db.EnrichmentAbsenceRef) ([]db.EnrichmentAbsenceRef, error) {
	if profile <= 0 || !item.Kind.Valid() || item.ID <= 0 {
		return nil, db.ErrInvalidInput
	}
	var visible bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM listens l WHERE l.profile_id=? AND `+absenceEntityCondition(item.Kind)+`)`, profile, item.ID).Scan(&visible); err != nil {
		return nil, err
	}
	if !visible {
		return nil, db.ErrNotFound
	}
	out := []db.EnrichmentAbsenceRef{item}
	if item.Kind != db.EnrichmentAbsenceTrack {
		return out, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT 'release',release_id FROM occurrences WHERE id=?1 AND release_id IS NOT NULL
 UNION SELECT 'artist',artist_id FROM occurrence_credits WHERE occurrence_id=?1 AND artist_id IS NOT NULL
 UNION SELECT 'artist',artist_id FROM artist_tracks WHERE track_id=?1 ORDER BY 1,2`, item.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref db.EnrichmentAbsenceRef
		if err := rows.Scan(&ref.Kind, &ref.ID); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}

// reviewKinds is the schema's editable descriptive subset for each entity level.
func reviewKinds(kind db.EnrichmentAbsenceKind) []string {
	switch kind {
	case db.EnrichmentAbsenceTrack:
		return []string{"genre", "tag", "recording_year", "first_recording_date"}
	case db.EnrichmentAbsenceRelease:
		return []string{"genre", "tag", "release_date", "first_release_date"}
	case db.EnrichmentAbsenceArtist:
		return []string{"genre", "tag", "artist_origin_country"}
	}
	return nil
}

// MetadataReview lists original source values and separate editable manual fields.
func (s *Sqlite) MetadataReview(ctx context.Context, profile int32, item db.EnrichmentAbsenceRef) (db.MetadataReview, error) {
	out := db.MetadataReview{Item: item}
	entities, err := reviewEntities(ctx, s.db, profile, item)
	if err != nil {
		return out, err
	}
	for _, entity := range entities {
		nameQuery := "SELECT coalesce((SELECT alias FROM artist_aliases WHERE artist_id=? AND is_primary=1),'')"
		if entity.Kind == db.EnrichmentAbsenceRelease {
			nameQuery = "SELECT coalesce((SELECT alias FROM release_aliases WHERE release_id=? AND is_primary=1),'')"
		}
		if entity.Kind == db.EnrichmentAbsenceTrack {
			nameQuery = "SELECT coalesce(nullif(presented_title,''),(SELECT min(alias) FROM track_aliases WHERE track_id=o.id AND is_primary=1),'') FROM occurrences o WHERE id=?"
		}
		var name string
		if err := s.db.QueryRowContext(ctx, nameQuery, entity.ID).Scan(&name); err != nil {
			return out, err
		}
		if entity == item {
			out.Title = name
		}
		column := absenceKindColumn[entity.Kind]
		rows, err := s.db.QueryContext(ctx, `SELECT d.kind,d.value,src.source FROM descriptive_metadata d JOIN metadata_sources src ON src.id=d.source_id WHERE d.profile_id=?1 AND d.`+column+`=?2 UNION SELECT kind,value,source FROM metadata_values WHERE profile_id=?1 AND `+column+`=?2 ORDER BY 3,1,2`, profile, entity.ID)
		if err != nil {
			return out, err
		}
		manual := map[string][]string{}
		present := map[string]bool{}
		for rows.Next() {
			value := db.MetadataReviewValue{Entity: entity, EntityName: name}
			if err := rows.Scan(&value.Kind, &value.Value, &value.Source); err != nil {
				rows.Close()
				return out, err
			}
			out.Values = append(out.Values, value)
			present[value.Kind] = true
			if value.Source == "manual" {
				manual[value.Kind] = append(manual[value.Kind], value.Value)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
		// Catalog identifiers are shared identity facts, shown only after profile support is checked.
		identityQuery := "SELECT musicbrainz_id FROM artists WHERE id=?"
		if entity.Kind == db.EnrichmentAbsenceRelease {
			identityQuery = "SELECT musicbrainz_id FROM releases WHERE id=?"
		}
		if entity.Kind == db.EnrichmentAbsenceTrack {
			identityQuery = "SELECT r.musicbrainz_id FROM occurrences o JOIN recordings r ON r.id=o.recording_id WHERE o.id=?"
		}
		var identifier sql.NullString
		if err := s.db.QueryRowContext(ctx, identityQuery, entity.ID).Scan(&identifier); err != nil {
			return out, err
		}
		if identifier.Valid && identifier.String != "" {
			out.Values = append(out.Values, db.MetadataReviewValue{Entity: entity, EntityName: name, Kind: "musicbrainz_id", Value: identifier.String, Source: "catalog"})
		}
		if (!identifier.Valid || identifier.String == "") && !present["mbid"] && !present["musicbrainz_id"] {
			out.MissingIdentity = append(out.MissingIdentity, db.MetadataReviewField{Entity: entity, EntityName: name, Kind: "musicbrainz_id"})
		}
		for _, kind := range reviewKinds(entity.Kind) {
			out.Fields = append(out.Fields, db.MetadataReviewField{Entity: entity, EntityName: name, Kind: kind, Value: strings.Join(manual[kind], "\n"), Present: present[kind]})
		}
	}
	return out, nil
}

// manualValues validates bounded text, real partial dates and ISO-shaped country codes.
func manualValues(field db.MetadataReviewField) ([]string, error) {
	if !slices.Contains(reviewKinds(field.Entity.Kind), field.Kind) || len(field.Value) > 2048 || !utf8.ValidString(field.Value) {
		return nil, db.ErrInvalidInput
	}
	var values []string
	for _, raw := range strings.Split(field.Value, "\n") {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if len(value) > 200 || strings.ContainsAny(value, "\x00\r\t") {
			return nil, db.ErrInvalidInput
		}
		switch field.Kind {
		case "artist_origin_country":
			value = strings.ToUpper(value)
			if len(value) != 2 || value[0] < 'A' || value[0] > 'Z' || value[1] < 'A' || value[1] > 'Z' {
				return nil, db.ErrInvalidInput
			}
		case "recording_year", "first_recording_date", "release_date", "first_release_date":
			layout := "2006"
			if len(value) == 7 {
				layout = "2006-01"
			}
			if len(value) == 10 {
				layout = "2006-01-02"
			}
			date, err := time.Parse(layout, value)
			if err != nil || date.Year() < 1 || (field.Kind == "recording_year" && len(value) != 4) {
				return nil, db.ErrInvalidInput
			}
		}
		if !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	if len(values) > 20 || (field.Kind != "genre" && field.Kind != "tag" && len(values) > 1) {
		return nil, db.ErrInvalidInput
	}
	return values, nil
}

// SaveManualMetadata atomically replaces only explicitly edited manual fields; automatic sources
// retain their observations and can never remove or overwrite the manual source.
func (s *Sqlite) SaveManualMetadata(ctx context.Context, profile int32, item db.EnrichmentAbsenceRef, fields []db.MetadataReviewField) error {
	if len(fields) == 0 || len(fields) > 64 {
		return db.ErrInvalidInput
	}
	return s.withIngestWriter(ctx, func(tx *sql.Conn) error {
		entities, err := reviewEntities(ctx, tx, profile, item)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO metadata_sources(source,instance) VALUES('manual','local')`); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, field := range fields {
			if !slices.Contains(entities, field.Entity) {
				return db.ErrNotFound
			}
			key := fmt.Sprintf("%s:%d:%s", field.Entity.Kind, field.Entity.ID, field.Kind)
			if seen[key] {
				return db.ErrInvalidInput
			}
			seen[key] = true
			values, err := manualValues(field)
			if err != nil {
				return err
			}
			column := absenceKindColumn[field.Entity.Kind]
			if _, err := tx.ExecContext(ctx, `DELETE FROM descriptive_metadata WHERE profile_id=? AND `+column+`=? AND kind=? AND source_id IN (SELECT id FROM metadata_sources WHERE source='manual')`, profile, field.Entity.ID, field.Kind); err != nil {
				return err
			}
			for _, value := range values {
				if _, err := tx.ExecContext(ctx, `INSERT INTO descriptive_metadata(profile_id,`+column+`,source_id,kind,value,observed_at) SELECT ?,?,id,?,?,? FROM metadata_sources WHERE source='manual' AND instance='local'`, profile, field.Entity.ID, field.Kind, value, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// absenceSourceState reports evidence rather than interpreting a missing absence as availability.
func (s *Sqlite) absenceSourceState(ctx context.Context, profile int32, item db.EnrichmentAbsenceRef, source attendingSource, marked bool, values []db.MetadataReviewValue) (string, string, error) {
	var err error
	found := false
	for _, value := range values {
		found = found || value.Source == source.source
	}
	state := "not_consulted"
	if marked {
		state = "absent"
	}
	if found {
		state = "found"
	}
	var failed, ambiguous bool
	err = s.db.QueryRowContext(ctx, `SELECT coalesce(max(r.state='failed'),0),coalesce(max(r.state='ambiguous'),0)
 FROM enrichment_provider_runs r JOIN ingest_events e ON e.receipt_id=r.receipt_id
 WHERE e.profile_id=? AND e.occurrence_id IN (SELECT l.track_id FROM listens l WHERE l.profile_id=? AND `+absenceEntityCondition(item.Kind)+`)
 AND r.provider=? AND instance_key(r.instance)=?`, profile, profile, item.ID, source.provider, enrichment.InstanceKey(source.instance)).Scan(&failed, &ambiguous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", "", err
	}
	if ambiguous && !found {
		state = "ambiguous"
	}
	if failed {
		state = "failed"
	}
	s.enrichmentMu.RLock()
	reason := s.enrichmentReasons[enrichmentReasonKey{profile, item.ID, source.source, enrichment.InstanceKey(source.instance)}]
	s.enrichmentMu.RUnlock()
	if failed {
		reason = "provider_failed"
	} else if ambiguous {
		reason = "multiple_results"
	}
	if source.source == enrichment.SubsonicDescriptor.Source && reason == "" && marked {
		reason = "not_recorded"
	}
	return state, reason, nil
}
