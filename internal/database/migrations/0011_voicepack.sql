-- SPDX-License-Identifier: GPL-3.0-or-later
--
-- 语音包安装索引与可恢复事务日志。
-- 大文件本身留在游戏目录与 .oddward/cache，数据库只记录摘要、对账结果与事务状态。

CREATE TABLE voicepack_installs (
    install_key    TEXT NOT NULL,
    language       TEXT NOT NULL CHECK (language IN ('zh', 'ja', 'en', 'ko')),
    branch         TEXT NOT NULL,
    version        TEXT NOT NULL,
    list_hash      TEXT NOT NULL,
    catalog_digest TEXT NOT NULL,
    state          TEXT NOT NULL CHECK (state IN ('installed', 'outdated', 'corrupt', 'missing')),
    files_json     TEXT NOT NULL,
    total_bytes    INTEGER NOT NULL CHECK (total_bytes >= 0),
    updated_at     INTEGER NOT NULL,
    PRIMARY KEY (install_key, language)
) STRICT;

CREATE TABLE voicepack_txns (
    txn_id        TEXT PRIMARY KEY CHECK (length(txn_id) BETWEEN 1 AND 64),
    install_key   TEXT NOT NULL,
    kind          TEXT NOT NULL CHECK (kind IN ('commit', 'switch')),
    language      TEXT NOT NULL CHECK (language IN ('zh', 'ja', 'en', 'ko')),
    phase         TEXT NOT NULL CHECK (phase IN ('preparing', 'applying', 'verifying', 'done', 'rolling_back', 'rolled_back', 'failed')),
    backup_dir    TEXT NOT NULL,
    settings_path TEXT NOT NULL,
    entries_json  TEXT NOT NULL,
    err           TEXT NOT NULL,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
) STRICT;

CREATE INDEX voicepack_txns_active ON voicepack_txns(install_key, phase);
