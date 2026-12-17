-- SPDX-License-Identifier: GPL-3.0-or-later
--
-- Managed optional resource tag versions (e.g. MoviesTag, ManageResTag) synced
-- alongside baseTag for an installation. Stored as JSON text ("" when empty)
-- because tag maps are always read and replaced as a whole with the record.

ALTER TABLE install_records ADD COLUMN tag_versions TEXT NOT NULL DEFAULT '';

ALTER TABLE install_targets ADD COLUMN tag TEXT NOT NULL DEFAULT '';
