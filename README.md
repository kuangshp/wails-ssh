# 云桥

基于现有 `rust-ssh-studio` 重新实现的跨平台 SSH / SFTP 桌面客户端。独立工程，使用 **Wails v2.15.0 + Vue 3 + TypeScript + Element Plus**，Go 后端管理 SSH、SFTP 和 SQLite，xterm.js 提供真实交互式终端。

## 下载安装

前往 [GitHub Releases 下载最新版本](https://github.com/kuangshp/wails-ssh/releases/latest)，在 Assets 中选择：

- Windows 10/11（Intel / AMD 64 位）：`wails-ssh-windows-amd64-setup.exe` 安装版，或 `wails-ssh-windows-amd64-portable.zip` 便携版。
- Mac M 系列芯片（macOS 12+）：`wails-ssh-macos-Apple-M-series.dmg`，也提供 ZIP 版。
- Mac Intel 芯片（macOS 12+）：`wails-ssh-macos-Intel.dmg`，也提供 ZIP 版。

Mac 打开 DMG 后，将 `wails-ssh.app` 拖到旁边的 Applications 文件夹；ZIP 版解压后拖入“应用程序”。当前版本未配置发布者证书签名和 Apple 公证，首次打开可能触发系统安全提示；安装、WebView2 依赖及 SHA-256 校验说明见 [发布说明](docs/release-notes.md)。

## 本地开发

依赖 Go 1.26+、Node.js 24+（推荐 24 LTS）、npm。macOS 需要 Xcode Command Line Tools；Windows 需要 WebView2；Linux 需要 Wails 2 对应的 GTK / WebKit 开发库。参见 [Wails 环境安装](https://v2.wails.io/docs/gettingstarted/installation/)。

```bash
cd wails-ssh
# 自动安装前端依赖，生成 Go/TS 绑定，启动原生窗口和 Vite 热更新
go run github.com/wailsapp/wails/v2/cmd/wails@v2.15.0 dev
```

不需要全局安装 Wails。也可以安装固定版本 CLI：

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.15.0
wails dev
```

仅浏览前端布局：

```bash
cd frontend
npm ci
npm run dev
```

普通浏览器不具备 Go 桥接，只用于界面预览；连接与文件操作需要桌面窗口。

## 已实现

- Element Plus 连接表格、编辑表单、操作弹窗、消息提示与传输进度，统一深灰/绿色主题、表单、权限矩阵、文件菜单和传输卡片，保留 Rust 版布局：主机库的系统、名称、地址、信息、备注和操作列，以及左文件树、中间终端、右传输管理的工作区。
- 连接库：搜索、分组、备注、新增/编辑/删除，保存最近连接时间；连接后异步探测 Linux 系统、CPU、内存和磁盘信息。删除连接会关闭关联终端、取消传输，并清除该连接的凭据、命令历史、传输记录和前端缓存；数据库启用 `secure_delete` 覆盖删除内容，避免凭据保留在数据库空闲空间中。
- 密码、PEM / OpenSSH 私钥和加密私钥口令认证；可保留、更新或移除保存的凭据。
- 多标签 PTY 终端、ANSI / Unicode、窗口尺寸同步、复制粘贴；按主机保存最近 200 条命令，通过工具栏或 Ctrl/Cmd+Shift+H 手动搜索和回填。Tab 补全、Esc、方向键历史及 Ctrl+C / Ctrl+D / Ctrl+L 均由远端 Shell 处理，输入时不显示历史建议弹层。
- 每次新 SSH 连接进入终端时显示原版服务器欢迎信息：操作系统、主机名称、内核、架构、CPU 型号/核心、内存与根盘使用、IP 地址及运行时间；独立只读通道采集，在命令提示符前输出，超时或失败不阻止终端启动，切换标签不重复输出。
- SSH 心跳、12 秒连接超时、网络断开自动重连和手动重连；正常退出不重连，重连保留终端输出，可取消。
- 连接编辑保留基本信息、连接设置等分类，可测试当前表单而不保存；不支持的跳板和代理保持明确说明。
- 文件树保留祖先及同级目录、展开/折叠与右键操作；定位终端当前目录、终端切换目录。
- 主机密钥校验：复用本机 `~/.ssh/known_hosts`，首次连接需要确认 SHA256 指纹。服务器重装等情况导致密钥变化时，测试连接和正式连接都会显示原、新指纹；核对后点击“确认更换并测试 / 连接”更新该地址和端口在云桥中的信任。取消不更新，旧密钥不会被自动接受；撤销的密钥仍拒绝连接。同一地址和端口的最后一个连接删除时，清理云桥保存的主机密钥及更换记录；共用该端点的其他连接、独立的系统 SSH 文件和撤销规则保留。
- SFTP 目录浏览、路径跳转、创建文件/文件夹、重命名、权限修改、递归删除。
- 常驻传输面板，macOS 使用系统原生文件选择窗口，可一次同时选择文件和文件夹（⌘ 多选、⇧ 连选），保留 Finder 侧栏、搜索和视图；支持多次选择累加、自动去重，其他平台使用应用内混选窗口；递归上传、下载，支持取消；上传根据文件量自动分配并发：少于 128 个文件最多 4 路，128 个及以上自动增至最多 8 路；下载保持最多 4 路。扩容先等待基础连接建立，服务器拒绝额外连接时继续用已建立的工作连接完成整批文件。工作连接持续复用，不再逐文件重新握手。
- 各终端会话的上传、下载提交状态、路径草稿、任务和冲突处理相互独立；同一会话也可同时上传和下载。冲突在所属会话的传输面板内处理，其他任务继续；仅写入同一实际目标的任务等待，防止互相覆盖。
- 上传权限跟随终端用户：直接使用 root 登录时正常以 root 上传；识别到 `root@host:...#` 或 `[root@host ...]#` 提示符（例如 `sudo -i` 后）时，自动为新上传任务开启 sudo root SFTP，退出 root 后恢复普通上传。自定义提示符无法识别时可手动勾选“sudo 提权上传”。服务器需安装独立的 `sftp-server` 并允许 sudo；优先尝试无交互授权，需要密码时通过独立密码框认证，密码仅留在本次任务内存中，不写入连接配置或终端历史。需要 TTY、额外 MFA 或禁止 sudo 的服务器会显示失败原因，不会改用普通权限上传。root 上传新建文件归 root 所有；root 也仍受只读挂载、ACL 和服务端策略约束。
- 远程文件面板的目录列表、新建文件 / 文件夹、重命名、权限修改和删除同样跟随 root 身份。`sudo -i` 后为当前终端建立并复用独立的 root SFTP 连接，密码只用于建立连接；退出 root 或断开终端时关闭该连接，普通账号的文件操作不受其他终端影响。切换身份会清空旧目录缓存；认证未完成或失败时阻止文件操作，不降级到普通账号。直接 root 登录沿用原连接。
- 上传表单跟随当前会话的终端 `cd`，无需等待文件列表刷新；手动编辑或选择的目录在当前工作目录不变时保留，下次 `cd` 再跟随。浏览文件树、延迟返回的列表不会覆盖已知的终端目录；切换会话保留各自草稿。“使用当前目录”优先使用终端工作目录。点击开始上传时目标立即固定，上传期间锁住目标输入、目录选择和重复提交，终端可自由切换目录；任务卡显示独立的“上传目录”。任务结束后保留原上传目录，直到下一次提交终端命令或手动选择目录才恢复跟随；切换标签及完成时的列表刷新不会使目标跳变。上传要求绝对路径，目录准备后实际写入及重试使用已解析的固定地址。
- 传输使用独立 SFTP 连接，网络断开后最多重试 60 次，在同一任务内从已确认的临时分片继续，已完成的文件不重传，完成后原子替换；手动停止、退出应用或新建任务后不会跨任务恢复。源变化拒绝续传，下载提交前校验内容。
- 上传每路最多同时发送 16 个标准 32 KiB 请求，减少逐块等待服务器响应；每 512 KiB 确认一次续传位置，失败时截断未确认窗口后重传，防止并发写入留下空洞。小文件完成后省去多余的远端删除请求。
- 上传先在本机临时目录准备整批文件副本并检查源文件与目录版本，准备完成后才修改远端；本地重新构建、移动或删除源文件不会改变已开始上传的内容。副本使用有界缓冲复制，任务结束或取消时清理，需要与本批文件大小相当的临时磁盘空间；若准备阶段源文件已经变化，会明确提示重新选择或等待生成完成，不静默跳过文件。
- 单个文件失败只停止其他文件的后续操作，等待已经发出的文件替换回执，避免人为制造其他文件的连接丢失；用户主动停止仍会立即取消整个任务。
- 进行中的上传、下载及重试任务均有明确的“停止传输”按钮；点击后显示“正在停止”，收到任务结束事件后显示“已停止”。停止只作用于该任务，已完成的文件保留。
- 同名文件可选择覆盖、跳过、全部覆盖、全部跳过或取消（“全部”仅作用于当前任务）；写入临时文件后替换目标，兼容服务器使用备份和失败回滚。
- 传输进度使用增量汇总并限频更新，显示文件完成数、跳过数和活动文件数；限制同一主机同时握手数，避免大量小文件触发连接风暴。心跳等待期间若数据仍在接收，不会误判为掉线。
- 远程压缩按本机当天日期命名为 `YYYYMMDD原名称.tar.gz`，同日重复依次使用 `YYYYMMDD01原名称.tar.gz`、`YYYYMMDD02原名称.tar.gz`，并发压缩也不会覆盖已有文件；跨日重新从无编号开始。解压 tar / tar.gz / tar.bz2 / tar.xz / zip / gzip 到新的独立目录。服务器需安装 Python 3；不覆盖现存解压目录，拒绝越界路径、链接及特殊文件。压缩和解压同样跟随文件操作身份：root 登录直接执行，`sudo -i` 后通过独立 sudo 命令以 root 执行，服务器需允许 root 归档命令；需要时会另行提示 sudo 密码，密码不保存，退出 root 后恢复普通账号权限。
- 导入 OpenSSH config 的具体 `Host` 条目以及旧版云桥 SQLite 连接数据。

## 数据与迁移

使用系统配置目录下的 `WailsSSH`，与 Rust 版本数据独立：

| 平台 | 默认目录 |
| --- | --- |
| macOS | `~/Library/Application Support/WailsSSH` |
| Windows | `%AppData%/WailsSSH` |
| Linux | `$XDG_CONFIG_HOME/WailsSSH` 或 `~/.config/WailsSSH` |

`servers.db` 保存连接配置和凭据；`known_hosts` 保存首次确认的主机密钥，`known_hosts.overrides.json` 保存用户明确确认的密钥更换，仅影响云桥，不改写系统 OpenSSH 文件。与旧版相同，密码/口令为本机 SQLite 明文，数据库文件使用当前用户权限，不调用系统钥匙串；请勿提交或公开该数据库。连接列表和普通前端配置响应不包含密码内容。

在界面选择“导入旧版数据库”，选取原来的 `RustSSHStudio/servers.db`。导入只读源文件，以名称、地址、端口、用户名去重，不修改旧项目或旧数据。迁移连接、分组字段、备注、凭据和已存系统信息；旧版独立空分组、命令历史不迁移。

OpenSSH 导入支持 `HostName`、`Port`、`User`、`IdentityFile`（含 `~/` 与引号）。通配符继承、`Include`、`Match`、`ProxyJump`、`ProxyCommand` 等高级 OpenSSH 行为尚未实现；这些配置需手动转换为可直连的连接。

## 构建与检查

开发基线为 Go 1.26、Node.js 24（见 `.node-version`）与 Python 3。Python 用于本地压缩包安全测试，所有系统均需确保 `python3` 命令在 PATH 中；macOS 原生构建还需要 Xcode Command Line Tools。

```bash
# 唯一完整检查入口；从没有 node_modules/dist 的干净源码也可直接运行
node scripts/check.mjs
# macOS/Linux 可使用相同入口
make check

# 只检查前端（npm ci、单测、类型检查与构建）
node scripts/check.mjs frontend
# 只检查 Go 格式，不会修改文件
node scripts/check.mjs format

# 当前平台原生包，输出 build/bin/
go run github.com/wailsapp/wails/v2/cmd/wails@v2.15.0 build
# 修改后端公开接口后，重新生成并审阅绑定
make bindings
```

完整检查依次执行冻结依赖安装、前端测试、类型检查与构建、Go 格式检查、`go test -race ./...` 和 `go vet ./...`，前端资源生成完成后才编译 Go。`make test`、`make vet` 同样会先准备资源。Wails 构建也使用 `npm ci`，不在打包时更新锁文件。

`.github/workflows/build.yml` 在 macOS Apple Silicon、macOS Intel 和 Windows x64 上调用相同检查入口，再原生构建、上传产物。Windows 同时生成 NSIS 安装版和便携版。推送与 `wails.json` 中 `info.productVersion` 一致的 `v版本号` 标签后，三个平台检查和构建全部成功才自动创建 GitHub Release，附带安装包、压缩包和 SHA-256 校验文件。当前未配置发布者证书签名或 Apple 公证，Linux 尚未纳入构建矩阵。

发布新版本：更新 `wails.json` 的 `info.productVersion`、`app.go` 的 `version` 常量、`frontend/package.json` 与 `frontend/package-lock.json` 的版本，以及 `docs/release-notes.md`，提交后推送分支和版本标签，例如 `git tag v0.1.4 && git push origin main v0.1.4`。发布结果需在 GitHub Actions 和 Releases 核对。

测试使用临时 SQLite、本地 SSH/SFTP 服务和临时文件，不读取你的连接密码或连接外部服务器。覆盖认证与主机密钥、PTY、传输冲突/取消/回滚、递归文件操作、只读文件中断恢复和压缩包路径检查；前端覆盖接口适配、刷新乱序、凭据查看、命令历史和上传目标隔离。

维护约定见 [CONTRIBUTING.md](CONTRIBUTING.md)，工程审查、未完成项与分阶段验收见 [工程化检查记录](docs/engineering-review-2026-10-05.txt)。

## 工程结构

```text
wails-ssh/
├── main.go                 # 原生窗口与资源嵌入
├── app.go                  # Wails 前后端 API
├── internal/
│   ├── nativepicker/       # macOS 原生文件与文件夹混选
│   ├── localfiles/         # 其他平台混选窗口的只读目录浏览
│   ├── model/              # 共享数据结构
│   ├── storage/            # SQLite、旧数据库与 SSH config 导入
│   ├── sshclient/          # SSH 验证、PTY、心跳与会话生命周期
│   ├── transfer/           # SFTP 文件管理、传输、冲突和回滚
│   └── remotearchive/      # 独立目录解压与路径安全检查
├── frontend/src/           # Vue 3 + TypeScript + Element Plus + xterm.js
│   ├── components/         # 连接表格、编辑弹窗、通用弹窗与终端
│   ├── features/profiles/  # 主机库读取状态与异步请求生命周期
│   ├── bridge/             # 桌面桥接适配，方法类型来自生成绑定
│   ├── plugins/            # 按组件注册 Element Plus
│   └── element-theme.css  # Element Plus 主题与弹窗样式
├── frontend/wailsjs/       # Wails 自动生成绑定
├── scripts/check.mjs       # 本地与 CI 共用的顺序质量检查
├── docs/                   # 工程审查与后续验收项
├── build/                  # 图标与平台打包配置
└── wails.json
```

## 与 Rust 版本的差异

本版终端使用完整的 xterm.js。在可识别的 Shell 提示符下，普通单行输入执行后会记录到本机，按主机隔离并保留最近 200 条。输入时不弹出历史建议，Tab 补全交给远端 Shell。工具栏或 Ctrl/Cmd+Shift+H 可手动打开命令历史，支持搜索、填入和单独的立即执行操作。

历史依赖远端回显和可靠提示符（例如 `root@host:~#`、`[user@host dir]$`），不适用于所有自定义提示符。密码输入、备用屏幕、多行命令及无法确认的输入不记录。命令开头加空格可跳过本机自动记录。Tab、Esc 和方向键均保持远端 Shell 的原有行为。

终端目录通过 OSC 7 或完整空闲提示符识别；只有目录名的提示符（例如 `[root@host app]#`）不能可靠解析绝对路径。自动重连回到账户主目录，不重放断线前的命令。跳板机、代理、RDP、Telnet、隧道保持原版未启用状态。

解压仍创建独立目录，避免覆盖现有文件；与原版解压到当前目录的冲突流程不同。文件传输拒绝符号链接，取消不会撤销该任务此前已经完成的文件。重试最多 60 次、间隔 2/4/6/8/10 秒后保持 10 秒，仅对网络错误重试；应用退出后不恢复任务。源或目标路径发生歧义时会停止，不继续覆盖；上传使用准备完成的本地副本，上传开始后的原始文件变化在下一次上传生效。同批不同来源若落到同一远程目标，会在写入前报错。为检测 SFTP 秒级修改时间无法识别的源文件变化，下载提交前会额外读取一次源内容校验 SHA-256。

若取消或失败时远端已无法访问，远端隐藏的 `.wails-ssh-*.part` 临时分片可能无法立即清理；未完成的分片不会替换原文件。无原子替换扩展的服务器采用备份后替换，遇到提交状态不明会保留可恢复路径并报错。
