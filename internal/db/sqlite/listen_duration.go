package sqlite

// listenDurationMS projects the accepted event's reported duration, including standalone
// occurrences without a legacy track. Duplicate deliveries cannot replace its metadata.
// Both callers bind l (listen) and o (occurrence); older events retain catalog fallback.
// The unary plus keeps SQLite on the (profile_id,event_id) lookup: sorting by the
// received_at index instead visits every event of the profile for each row.
const listenDurationMS = `COALESCE((
 SELECT CASE WHEN json_type(e.original_snapshot,'$.duration_ms')='integer'
                  AND json_extract(e.original_snapshot,'$.duration_ms')>0
             THEN json_extract(e.original_snapshot,'$.duration_ms') END
 FROM ingest_events e WHERE e.profile_id=l.profile_id AND e.event_id=l.event_id AND e.state='accepted'
 ORDER BY +e.received_at,e.receipt_id LIMIT 1
), (SELECT nullif(duration,0)*1000 FROM tracks WHERE id=o.legacy_track_id))`
