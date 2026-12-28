// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"context"

	"github.com/nerv-base/Oddward/internal/database"
)

// ClaimOpening 仅允许首次打开该版本的进程播放。直接插入避免多个窗口同时启动时重复播放。
// 空版本号对应本地未标版本的开发构建，共用一个记录。
func ClaimOpening(ctx context.Context, db *database.DB, version string) (bool, error) {
	result, err := db.Exec(ctx, "INSERT INTO app_meta(key, value) VALUES(?, '1') ON CONFLICT(key) DO NOTHING", "opening.seen."+version)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return rows == 1, nil
}
