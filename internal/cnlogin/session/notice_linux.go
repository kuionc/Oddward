// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package session

// accountStorageNotice describes the account backend the running Linux
// launcher actually selected, so the notice never claims a keyring that is not
// in use.
func accountStorageNotice(kind string) string {
	const common = "只有勾选“在此设备保存账号”时才会保存账号；保存的是设备标识和官方返回的登录令牌，不保存手机号明文、短信验证码或密码。"
	switch kind {
	case "secret-service":
		return "只有勾选“在此设备保存账号”时才会保存账号：账号使用系统 Secret Service（GNOME Keyring 或 KDE Secret Service 兼容服务）中的 Oddward 主密钥包装后，以 AES-256-GCM 加密保存到本地数据库。" + common[len("只有勾选“在此设备保存账号”时才会保存账号；"):]
	case "bitwarden":
		return "只有勾选“在此设备保存账号”时才会保存账号：账号使用 Bitwarden 保险库中单个 Oddward 主密钥条目包装后，以 AES-256-GCM 加密保存到本地数据库；不会在 Bitwarden 中为每个游戏账号建立条目，也不会把账号令牌发给 Bitwarden。" + common[len("只有勾选“在此设备保存账号”时才会保存账号；"):]
	default:
		return "当前没有可用的持久化账号密钥存储（系统密钥库不可用或已取消解锁），因此只在本次启动期间把账号保存在内存中，不写入磁盘；退出启动器后不会保留。不保存手机号明文、短信验证码或密码。"
	}
}
