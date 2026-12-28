# Linux 账号密钥后端选择（功能设计与代码边界）

状态：**后端选择代码与偏好存储已实现；GUI 设置界面暂未实现。**

Linux 账号密文始终保存在本地 SQLite 数据库；主密钥可交给 Secret Service 或
Bitwarden 保护。当前版本通过 `--account-backend`、`ODDWARD_ACCOUNT_BACKEND`
或持久化偏好文件选择，后续可以在启动器设置页增加显式选择界面。

## 可选后端

| 值 | 行为 |
| --- | --- |
| `auto` | 默认值。优先 Secret Service，不可用时尝试 Bitwarden；均不可用或取消解锁时回退进程内内存会话。 |
| `secret-service` | 只使用 Secret Service；失败或取消解锁时回退内存会话，不尝试 Bitwarden。 |
| `bitwarden` | 只使用本机 `bw` CLI 的 `Oddward Accounts Master Key` 条目；vault 锁定时打开主密码窗口，失败或取消时回退内存会话。 |
| `memory` | 不把主密钥或账号写入磁盘。 |

回退到内存时不会写账号记录，也不会弱加密落盘；已有数据库仍可用于主题缓存、抽卡
档案、相册和设置。已保存的账号记录不会因切换后端被自动删除。

## 优先级

1. 命令行 `--account-backend`
2. 环境变量 `ODDWARD_ACCOUNT_BACKEND`
3. 持久化偏好 `$XDG_CONFIG_HOME/oddward/account-backend.json`
4. 默认 `auto`

命令行和环境变量只覆盖本次运行，不覆盖偏好文件。偏好文件只在 XDG 持久化可用时
生效；home 缺失或私有目录校验失败时整个磁盘持久化关闭，按内存会话运行。

偏好文件不是凭据，只保存：

```json
{"version":1,"backend":"auto"}
```

文件损坏、版本未知、后端值非法或路径为符号链接时不会删除文件，也不会阻止启动；
启动器记录日志并按 `auto` 运行。写入使用同目录临时文件原子替换，权限 `0600`。

## 代码位置

- `internal/cnlogin/accounts/backend_linux.go`：`AccountBackend`、`ParseAccountBackend`、
  `OpenLinuxKeyProtector` 及 `auto` 顺序选择。
- `cmd/launcher/account_prefs_linux.go`：偏好文件读写和命令行/环境/持久化优先级解析。
- `cmd/launcher/main_linux.go`：启动时解析一次后端并在打开账号库前选择 protector。
- `cmd/launcher/account_prefs_linux_test.go`：偏好往返、非法文件、符号链接和优先级测试。

## 后续 GUI 功能设计

设置页可在「账号与安全」中增加「账号密钥存储」单选项，列出 `auto`、
`secret-service`、`bitwarden`、`memory`，并说明各自风险与当前实际生效状态。

- 默认选中 `auto` 并标记为推荐；切换只写入偏好文件，不直接操作密钥环或 Bitwarden。
- 保存后提示「下次启动生效」。当前会话已打开的 protector 不热切换，避免同一进程混用
  两把主密钥。
- 若当前因后端不可用已回退内存会话，界面应显示回退原因，而不是误报所选后端正在使用。
- 切换后端不会迁移或删除旧密文。旧主密钥仍在原后端时切回原后端即可恢复读取；新后端
  下旧账号会因无法解密而需要重新登录保存。界面在确认切换时需明确提示这一点。
- 主密码输入仍只走独立 `--account-password-ui` 窗口；设置页不直接收集、显示或保存
  Bitwarden 主密码、`BW_SESSION` 或 Secret Service 密钥。
- GUI 尚未实现前，命令行仍可作为验证和临时切换入口。
