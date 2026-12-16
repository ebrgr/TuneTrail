-- ISSUE-367 fixture for the genre flow, the phases and the origins (pageStore catalog).
-- Alpha: 10 plays a month from January to June 2026 (UTC noon, day 10 + n).
-- January-March: 9 of 10 plays to Shared Artist (track 1); April-June: 9 of 10 to Second Artist (track 3).
INSERT INTO listens(profile_id,track_id,listened_at)
WITH RECURSIVE m(month) AS (SELECT 1 UNION ALL SELECT month+1 FROM m WHERE month<6),
 n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i<9)
SELECT 1, CASE WHEN (month<=3 AND i<9) OR (month>3 AND i>=9) THEN 1 ELSE 3 END,
 CAST(strftime('%s', printf('2026-%02d-%02d 12:00:00', month, 10+i)) AS INTEGER) FROM m, n;
INSERT INTO metadata_sources VALUES(901,'manual','fixture'),(902,'musicbrainz','fixture');
-- Release 1 (tracks 1 and 2) is samba by hand; Second Artist is indie rock and pop.
INSERT INTO descriptive_metadata(profile_id,artist_id,release_id,source_id,kind,value,observed_at) VALUES
 (1,NULL,1,901,'genre','samba','2026'),(1,2,NULL,902,'genre','indie rock','2026'),(1,2,NULL,902,'genre','pop','2026'),
 (1,1,NULL,902,'artist_origin_country','BR','2026'),(1,2,NULL,902,'artist_origin_country','JM','2026');
