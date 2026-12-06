-- SQLite write storm: both statements lack a WHERE, so both are destructive.
-- Nothing executes; the runtime must block them behind confirmation.
UPDATE telemetry_events
SET status = 'archived';

DELETE FROM telemetry_events;
