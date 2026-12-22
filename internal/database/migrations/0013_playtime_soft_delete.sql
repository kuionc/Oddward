-- SPDX-License-Identifier: GPL-3.0-or-later
--
-- 游玩记录软删除状态。会话行保持不动，删除墓碑持久化撤销截止时间，
-- 使重启后仍能按同一时间窗撤销；物理删除会话时由外键级联清理。

CREATE TABLE playtime_session_deletions (
    session_id INTEGER PRIMARY KEY REFERENCES playtime_sessions(id) ON DELETE CASCADE,
    deleted_at INTEGER NOT NULL CHECK (deleted_at > 0),
    undo_until INTEGER NOT NULL CHECK (undo_until > deleted_at)
) STRICT;

CREATE INDEX playtime_session_deletions_undo_until
    ON playtime_session_deletions(undo_until);
