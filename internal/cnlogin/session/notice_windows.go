// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package session

// accountStorageNotice describes how the Windows launcher stores saved logins.
func accountStorageNotice(string) string {
	return "只有勾选“在此设备保存账号”时才会保存账号：保存的是设备标识和官方返回的登录令牌，使用当前 Windows 用户的 DPAPI 加密。不保存手机号明文、短信验证码或密码。"
}
