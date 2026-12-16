-- SPDX-License-Identifier: GPL-3.0-or-later
--
-- Local-only, game-wide playtime session ledger.
-- Timestamps are UTC Unix nanoseconds (NULL when not yet ended).
-- Sessions are identified by verified Windows process identity (pid, creation_time)
-- observed from Oddward's own game launch handle.

CREATE TABLE playtime_sessions (
    id            INTEGER PRIMARY KEY,
    pid           INTEGER NOT NULL CHECK (pid > 0),
    creation_time INTEGER NOT NULL CHECK (creation_time > 0),
    started_at    INTEGER NOT NULL CHECK (started_at > 0),
    ended_at      INTEGER CHECK (ended_at IS NULL OR ended_at >= started_at),
    last_seen_at  INTEGER NOT NULL CHECK (last_seen_at >= started_at),
    duration_ns   INTEGER NOT NULL DEFAULT 0 CHECK (duration_ns >= 0),
    status        TEXT NOT NULL CHECK (status IN ('running', 'completed', 'crashed', 'interrupted')),
    exit_code     INTEGER,
    game_version  TEXT NOT NULL DEFAULT '' CHECK (length(game_version) <= 64)
) STRICT;

CREATE UNIQUE INDEX playtime_sessions_identity ON playtime_sessions(pid, creation_time);
CREATE INDEX playtime_sessions_started ON playtime_sessions(started_at DESC, id DESC);
CREATE INDEX playtime_sessions_status ON playtime_sessions(status);
