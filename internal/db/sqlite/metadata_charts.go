package sqlite

import (
	"context"
	"fmt"
	"github.com/ebrgr/TuneTrail/internal/db"
)

// MetadataCharts weights distinct metadata values by the profile's listens in the interval.
func (s *Sqlite) MetadataCharts(ctx context.Context, tf db.Timeframe) ([]db.MetadataChartRow, error) {
	if db.ProfileID(ctx) <= 0 {
		return nil, fmt.Errorf("metadata charts: profile required")
	}
	from, to := db.TimeframeToTimeRange(tf)
	rows, err := s.db.QueryContext(ctx, `WITH
 heard AS MATERIALIZED (SELECT track_id,count(*) n FROM listens WHERE profile_id=? AND listened_at BETWEEN ? AND ? GROUP BY track_id),
 candidates AS (
 SELECT h.track_id,h.n,m.kind,m.value,src.source,0 level,0 artist FROM heard h JOIN descriptive_metadata m ON m.occurrence_id=h.track_id AND m.profile_id=? JOIN metadata_sources src ON src.id=m.source_id
 UNION ALL
 SELECT h.track_id,h.n,m.kind,m.value,src.source,1,0 FROM heard h JOIN occurrences o ON o.id=h.track_id JOIN descriptive_metadata m ON m.release_id=o.release_id AND m.profile_id=? JOIN metadata_sources src ON src.id=m.source_id
 UNION ALL
 SELECT h.track_id,h.n,m.kind,m.value,src.source,2,a.artist_id FROM heard h JOIN (SELECT track_id,artist_id FROM artist_tracks UNION SELECT occurrence_id,artist_id FROM occurrence_credits WHERE artist_id IS NOT NULL) a ON a.track_id=h.track_id JOIN descriptive_metadata m ON m.artist_id=a.artist_id AND m.profile_id=? JOIN metadata_sources src ON src.id=m.source_id
 ), ranked AS (
 SELECT *,dense_rank() OVER(PARTITION BY track_id,kind,CASE WHEN kind='artist_origin_country' THEN artist ELSE 0 END ORDER BY CASE WHEN source='manual' THEN 0 ELSE 1 END,level) preference FROM candidates
 ), valueset AS (
 SELECT track_id,n,'genres' chart,lower(trim(value)) value FROM ranked WHERE kind='genre' AND preference=1
 UNION
 SELECT track_id,n,'countries',upper(trim(value)) FROM ranked WHERE kind='artist_origin_country' AND preference=1
 UNION
 SELECT track_id,n,'decades',CASE WHEN CAST(substr(value,1,4) AS INTEGER)<1960 THEN 'Pre-1960' ELSE printf('%ds',CAST(substr(value,1,4) AS INTEGER)/10*10) END FROM (
 SELECT *,row_number() OVER(PARTITION BY track_id ORDER BY CASE WHEN source='manual' THEN 0 ELSE 1 END,CASE kind WHEN 'first_recording_date' THEN 0 WHEN 'recording_year' THEN 1 WHEN 'first_release_date' THEN 2 ELSE 3 END,value) date_choice FROM ranked WHERE preference=1 AND kind IN ('first_recording_date','recording_year','first_release_date','release_date') AND substr(value,1,4) GLOB '[0-9][0-9][0-9][0-9]' AND CAST(substr(value,1,4) AS INTEGER)>0
 ) WHERE date_choice=1
 ) SELECT v.chart,v.value,sum(v.n),(SELECT sum(n) FROM (SELECT DISTINCT track_id,n FROM valueset c WHERE c.chart=v.chart)) FROM valueset v GROUP BY v.chart,v.value ORDER BY v.chart,sum(v.n) DESC,v.value`, db.ProfileID(ctx), from.Unix(), to.Unix(), db.ProfileID(ctx), db.ProfileID(ctx), db.ProfileID(ctx))
	if err != nil {
		return nil, fmt.Errorf("metadata charts: %w", err)
	}
	defer rows.Close()
	var result []db.MetadataChartRow
	for rows.Next() {
		var v db.MetadataChartRow
		if err := rows.Scan(&v.Chart, &v.Value, &v.Count, &v.Covered); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
