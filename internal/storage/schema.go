package storage

const schemaSQL = `
CREATE TABLE IF NOT EXISTS groups (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    type                TEXT NOT NULL DEFAULT 'normal',
    sort_order          INTEGER NOT NULL DEFAULT 0,
    sub_url             TEXT DEFAULT '',
    sub_auto_update_min INTEGER DEFAULT 0,
    sub_use_proxy       INTEGER DEFAULT 0,
    sub_userinfo_raw    TEXT DEFAULT '',
    sub_last_updated_at INTEGER DEFAULT 0,
    routing_profile_id  INTEGER DEFAULT NULL,
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS profiles (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    group_id            INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    name                TEXT NOT NULL,
    protocol            TEXT NOT NULL,
    core_type           TEXT NOT NULL DEFAULT 'singbox',
    address             TEXT DEFAULT '',
    port                INTEGER DEFAULT 0,
    config_json         TEXT NOT NULL,
    latency_ms          INTEGER DEFAULT -1,
    speed_dl_bps        INTEGER DEFAULT 0,
    speed_ul_bps        INTEGER DEFAULT 0,
    country_code        TEXT DEFAULT '',
    sort_order          INTEGER NOT NULL DEFAULT 0,
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_profiles_group_sort ON profiles(group_id, sort_order);

CREATE TABLE IF NOT EXISTS routing_profiles (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    is_preset           INTEGER NOT NULL DEFAULT 0,
    preset_source_url   TEXT DEFAULT '',
    final_outbound      TEXT NOT NULL DEFAULT 'proxy',
    dns_config_json     TEXT NOT NULL DEFAULT '{}',
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS routing_rules (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    routing_profile_id  INTEGER NOT NULL REFERENCES routing_profiles(id) ON DELETE CASCADE,
    name                TEXT DEFAULT '',
    enabled             INTEGER NOT NULL DEFAULT 1,
    invert              INTEGER NOT NULL DEFAULT 0,
    sort_order          INTEGER NOT NULL DEFAULT 0,
    conditions_json     TEXT NOT NULL,
    action              TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_rules_profile_sort ON routing_rules(routing_profile_id, sort_order);

CREATE TABLE IF NOT EXISTS ip_lists (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL UNIQUE,
    source_type         TEXT NOT NULL DEFAULT 'manual',
    source_url          TEXT DEFAULT '',
    auto_update_hours   INTEGER DEFAULT 24,
    entries_text        TEXT NOT NULL DEFAULT '',
    last_updated_at     INTEGER DEFAULT 0
);

CREATE TABLE IF NOT EXISTS settings (
    key                 TEXT PRIMARY KEY,
    value_json          TEXT NOT NULL,
    updated_at          INTEGER NOT NULL
);
`
