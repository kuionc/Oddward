// SPDX-License-Identifier: GPL-3.0-or-later

// Package voicepack 提供《异环》国服语音包的目录解析、路径校验、资源规划、
// 删除标记解析以及 GameUserSettings.ini 语音设置读写纯逻辑。
// 该包不直接访问文件系统、网络或进程，只允许由 internal/launcher/system 引用。
package voicepack
