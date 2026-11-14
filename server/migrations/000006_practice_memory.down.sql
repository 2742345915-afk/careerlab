DROP TABLE IF EXISTS memory_summaries;
DROP TABLE IF EXISTS memory_requests;
DROP TABLE IF EXISTS memory_sources;
DROP TABLE IF EXISTS memory_entries;
DROP TABLE IF EXISTS practice_share_recipients;
DROP TABLE IF EXISTS practice_shares;
DROP TABLE IF EXISTS practice_feedback;
ALTER TABLE practice_registrations DROP COLUMN attendance_recorded_by, DROP COLUMN attendance_recorded_at;
