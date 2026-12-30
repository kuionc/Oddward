// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import "errors"

var (
	// ErrCatalogMissing 表示找不到 resconfig.data 资源目录文件。
	ErrCatalogMissing = errors.New("找不到语音资源目录 resconfig.data")
	// ErrCatalogMalformed 表示 resconfig.data 格式或内容不符合预期。
	ErrCatalogMalformed = errors.New("语音资源目录格式异常或无法解密")
	// ErrPathUnsafe 表示资源路径不满足安全校验规则。
	ErrPathUnsafe = errors.New("语音资源路径不安全")
	// ErrManifestIncomplete 表示官方 ResList 的 ManageResTag 未完整覆盖目标语言文件。
	ErrManifestIncomplete = errors.New("官方资源清单缺少目标语言文件")
	// ErrDeleteListBlocked 表示 managerestagdelete.data 含有目标语言路径。
	ErrDeleteListBlocked = errors.New("该语言已被游戏标记为删除，请先在游戏内资源管理恢复")
	// ErrDeleteListUnreadable 表示删除标记文件存在但无法安全解析。
	ErrDeleteListUnreadable = errors.New("游戏资源删除标记文件无法读取或格式异常")
	// ErrSettingsMissing 表示找不到 GameUserSettings.ini。
	ErrSettingsMissing = errors.New("找不到游戏语音设置文件 GameUserSettings.ini")
	// ErrSettingsAmbiguous 表示 Proton 前缀内存在多个用户的 GameUserSettings.ini，无法安全选择。
	ErrSettingsAmbiguous = errors.New("找到多个游戏语音设置文件，无法确定要修改哪一个")
	// ErrSettingsFormat 表示 GameUserSettings.ini 无法按预期格式解密或解析。
	ErrSettingsFormat = errors.New("游戏设置文件格式异常或无法解密")
	// ErrSettingsSectionMissing 表示缺少 HTGameUserSettings 配置段。
	ErrSettingsSectionMissing = errors.New("游戏设置文件缺少语音配置段")
	// ErrAudioCultureMissing 表示目标段内未找到 AudioCulture 键。
	ErrAudioCultureMissing = errors.New("游戏设置文件缺少 AudioCulture 配置项")
	// ErrAudioCultureDuplicate 表示目标段内存在多个 AudioCulture 键。
	ErrAudioCultureDuplicate = errors.New("游戏设置文件包含重复的 AudioCulture 配置项")
	// ErrUnsupportedLanguage 表示语言代码不在支持范围内。
	ErrUnsupportedLanguage = errors.New("不支持的语音语言")
	// ErrIncompleteFiles 表示目标语言文件缺失或校验不通过，禁止切换。
	ErrIncompleteFiles = errors.New("目标语言文件不完整或校验失败")
	// ErrGameRunning 表示游戏正在运行，禁止提交或切换。
	ErrGameRunning = errors.New("游戏正在运行，请先退出游戏")
	// ErrRecoveryRequired 表示存在未完成且需恢复的语音事务。
	ErrRecoveryRequired = errors.New("存在未完成的语音包事务，需先恢复后再操作")
)
