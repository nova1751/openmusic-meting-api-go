-- Operator-managed site gateway JSON configuration (edited via the admin UI).
-- Empty config means fall back to METING_SITE_GATEWAY_CONFIG (if set).
CREATE TABLE IF NOT EXISTS site_gateway (
  id     INTEGER PRIMARY KEY CHECK (id = 1),
  config TEXT    NOT NULL DEFAULT '' CHECK (config = '' OR json_valid(config))
) STRICT;

INSERT OR IGNORE INTO site_gateway (id, config) VALUES (1, '');
