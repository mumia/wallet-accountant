-- Revoking an Admission (ADR-0030, .scratch/realms ticket 06). A revoked
-- Admission keeps its row, and so its stream's version, because a new code
-- grants it again on the same stream: revoked_at is set while it is
-- revoked, and every read of who is admitted leaves those rows out.

ALTER TABLE admissions ADD COLUMN revoked_at timestamptz;
