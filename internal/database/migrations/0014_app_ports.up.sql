ALTER TABLE apps ADD COLUMN port INTEGER NOT NULL DEFAULT 0;

-- Give every existing app a stable, globally unique loopback port.
UPDATE apps SET port = 3000 + (
    SELECT COUNT(*) FROM apps b WHERE b.rowid < apps.rowid
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_apps_port ON apps(port);
