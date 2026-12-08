ALTER TABLE office_events ADD COLUMN IF NOT EXISTS series_id TEXT NOT NULL DEFAULT '';
ALTER TABLE office_events ADD COLUMN IF NOT EXISTS recurrence_day TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_office_events_occurrence
    ON office_events (series_id, recurrence_day) WHERE series_id <> '';
