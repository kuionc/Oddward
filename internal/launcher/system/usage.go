// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"context"
	"errors"
	"os"

	"github.com/nerv-base/Oddward/internal/gameinstall"
)

// GameUsage 统计游戏安装目录内五类资源的逻辑大小与实际磁盘分配大小。
// 数组顺序固定为：[0] 本体、[1] 影片、[2] 语音、[3] 截图、[4] 其他（包括暂存）。
// 优先采用本地安装记录的真实标签（记录缺失或过期时自动回退至官方 ResList.xml、
// resconfig.data 与已知目录布局），按文件身份去重并拒绝链接越界。
func (b *GameDownloadBackend) GameUsage(ctx context.Context, root string) (logical, allocated [5]int64, err error) {
	if err = ctx.Err(); err != nil {
		return logical, allocated, err
	}
	if root == "" {
		return logical, allocated, gameinstall.ErrUnsafeTarget
	}

	var record *gameinstall.InstallRecord
	if b != nil && b.DB != nil && b.StateRoot != "" {
		store, serr := b.installStore()
		if serr != nil {
			return logical, allocated, serr
		}
		rec, rerr := store.ReadInstall(root)
		switch {
		case rerr == nil:
			record = &rec
		case errors.Is(rerr, os.ErrNotExist), errors.Is(rerr, gameinstall.ErrStaleState):
			// 未接管或官方元数据已更新时，仍安全统计磁盘占用并回退到官方清单与布局。
		default:
			return logical, allocated, rerr
		}
	}

	return gameinstall.MeasureUsage(ctx, root, record)
}
