ALTER TABLE ploy.mig_repos ADD COLUMN build_dir TEXT NOT NULL DEFAULT '';
-- Existing runs resume at the checkout root used by their original jobs.
ALTER TABLE ploy.runs ADD COLUMN build_dir TEXT NOT NULL DEFAULT '.';
ALTER TABLE ploy.runs ALTER COLUMN build_dir SET DEFAULT '';

---- create above / drop below ----

ALTER TABLE ploy.runs DROP COLUMN build_dir;
ALTER TABLE ploy.mig_repos DROP COLUMN build_dir;
