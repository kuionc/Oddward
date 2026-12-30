// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !linux

package session

// accountStorageNotice describes the in-memory fallback used by non-Windows,
// non-Linux builds.
func accountStorageNotice(string) string {
	return "Linux 首版只在本次启动期间把账号保存在内存中，不写入磁盘；退出启动器后不会保留。不保存手机号明文、短信验证码或密码。"
}
