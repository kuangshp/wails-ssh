## v0.1.3 更新

- 修复终端已通过 `sudo -i` 切换到 root 时，压缩 / 解压仍以原登录账号执行、导致受保护目录报 `permission denied` 的问题。归档命令现在跟随文件操作身份；直接 root 登录沿用原连接，普通账号保持原权限。
- sudo 归档命令需要独立认证时弹出密码框，密码仅通过标准输入传递，不写入命令参数、连接配置或终端历史。服务器需允许以 root 执行归档命令，并安装 Python 3。
- 认证取消、身份切换或连接变化后阻止旧操作继续；压缩内容、权限等执行错误不会被误当作密码错误重试。

## v0.1.2 更新

- 压缩包按本机当天日期命名为 `YYYYMMDD原名称.tar.gz`，同日重复依次使用 `YYYYMMDD01原名称.tar.gz`、`YYYYMMDD02原名称.tar.gz`，跨日重新开始；重复及并发压缩均不会覆盖已有文件。
- 上传期间锁定目标目录和重复提交入口，终端可自由切换目录。上传结束后保留原上传目录，下一次终端命令或手动选择目录后恢复跟随；切换标签页、完成后的列表刷新均不会让目标跳变。
- 上传少于 128 个文件时最多 4 路，达到 128 个时自动增至最多 8 路并复用连接；服务器拒绝额外连接时继续用已有连接完成队列，下载仍保持最多 4 路。
- 网络断开后的同一任务仍支持自动续传，最多重试 60 次，已完成文件不重传；手动停止或退出应用后，暂不支持恢复原任务。

## v0.1.1 更新

- root 账号登录时直接以 root 上传；普通账号执行 `sudo -i` 后，识别到标准 root 提示符会为新上传任务自动开启 sudo 提权，退出 root 后恢复普通上传。
- 文件面板的目录读取、新建文件 / 文件夹、重命名、权限修改和删除同步跟随 root 身份；提权连接仅作用于所属终端，切换身份清理旧目录缓存，退出 root 或断开连接时关闭连接。
- 需要时弹出独立 sudo 密码框，密码不保存到连接配置或终端历史。认证失败、取消或过期时阻止文件操作，不降级到普通账号执行。
- 修正文件权限矩阵复选框的尺寸与勾选对齐。

sudo 功能需要服务器安装独立的 `sftp-server`，并允许登录账号通过 sudo 以 root 运行它；要求 TTY、额外 MFA 或禁用认证缓存的策略可能无法使用。自定义提示符无法识别时，上传可手动勾选“sudo 提权上传”。root 新建文件归 root 所有，仍受只读挂载和服务器策略约束。

云桥是基于 Wails 的 SSH / SFTP 桌面客户端，支持多标签终端、连接管理、文件上传下载和命令历史。

## 下载与安装

| 文件 | 适用电脑 | 安装方式 |
| --- | --- | --- |
| `wails-ssh-windows-amd64-setup.exe` | Windows 10/11，Intel / AMD 64 位 | 运行安装程序；自动检查并按需安装 WebView2（需要网络） |
| `wails-ssh-windows-amd64-portable.zip` | Windows 10/11，Intel / AMD 64 位 | 解压后运行 `wails-ssh.exe`；需要已安装 Microsoft Edge WebView2 Runtime |
| `wails-ssh-macos-Apple-M-series.dmg` | Apple Silicon Mac（M 系列），macOS 12+ | 打开磁盘映像，将 `wails-ssh.app` 拖到旁边的 Applications 文件夹 |
| `wails-ssh-macos-Intel.dmg` | Intel Mac，macOS 12+ | 打开磁盘映像，将 `wails-ssh.app` 拖到旁边的 Applications 文件夹 |
| `wails-ssh-macos-Apple-M-series.zip` | Apple Silicon Mac（M 系列），macOS 12+ | 解压，将 `wails-ssh.app` 拖入“应用程序” |
| `wails-ssh-macos-Intel.zip` | Intel Mac，macOS 12+ | 解压，将 `wails-ssh.app` 拖入“应用程序” |

`SHA256SUMS.txt` 提供下载文件的 SHA-256 校验值。GitHub 自动附带的 Source code 是源码，不能直接运行。

## 首次打开

本版本未使用 Apple Developer ID / Windows 代码签名证书，也未进行 Apple 公证，系统可能提示未知发布者。请确认下载来自本仓库：

- macOS：首次打开被阻止时，在“系统设置 → 隐私与安全性”中选择“仍要打开”，按系统提示确认。不要全局关闭 Gatekeeper。
- Windows：SmartScreen 可能提示未知应用；核对来源与校验值后，按系统提供的选项继续。

连接和凭据保存在本机 `WailsSSH/servers.db`，密码与口令为 SQLite 明文；不要分享该数据库。更新应用不会主动删除现有连接数据。
