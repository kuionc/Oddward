-- SPDX-License-Identifier: GPL-3.0-or-later
--
-- 记录语音包提交事务开始时的资源布局，恢复时固定目标目录，避免画质切换后
-- 把 FHD/HD 的备份或新建文件写到另一个画质目录。旧记录默认为空（平铺布局）。

ALTER TABLE voicepack_txns ADD COLUMN layout TEXT NOT NULL DEFAULT '';
