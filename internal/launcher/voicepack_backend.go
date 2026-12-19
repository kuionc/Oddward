// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// VoicePackProgress 为语音包下载、校验、提交或切换过程中的实时进度上报。
type VoicePackProgress struct {
	Language   string
	Phase      state.VoicePackPhase
	Downloaded int64
	Total      int64
	Rate       int64
	ETASecs    int32
}

// VoicePackBackend 定义语音包系统能力的最小接口，由 internal/launcher/system 实现。
type VoicePackBackend interface {
	Load(ctx context.Context, root string) (state.VoicePackSnapshot, error)
	Download(ctx context.Context, root, lang string, switchAfter bool, report func(VoicePackProgress)) (state.VoicePackSnapshot, error)
	Switch(ctx context.Context, root, lang string) (state.VoicePackSnapshot, error)
}
