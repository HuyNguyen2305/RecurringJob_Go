-- Applied inside a tenant schema (search_path already set by the runner).
-- When on, a visit cannot be rescheduled to, or a job created on, a time
-- another job's visit holds. Off by default: a tenant with several crews works at several places
-- at once.

ALTER TABLE tenant_settings ADD COLUMN one_visit_at_a_time boolean NOT NULL DEFAULT false;
