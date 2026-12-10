# MakeMKV GUI 与 `makemkvcon` 通信协议及 Go 实现规格说明书

> **文档定位**：本文档总结 MakeMKV 开源前端（`makemkvgui`）与闭源核心后端（`makemkvcon`）之间的完整进程管理、二进制 IPC 协议、UI 状态同步、配置读写及本地化资源解析机制。本文档设计为**自包含技术规格**，可供 Go 语言工程及 AI Agent 直接依据实现 Web UI / 服务端封装，无需依赖原始 C++ 源码即可完成核心协议对接。

---

## 第 1 章：总体架构与通信模式概览

### 1.1 “瘦前端 + 长驻服务端”同步 RPC 架构

MakeMKV GUI **不是**在用户点击转换时拼接 CLI 参数去调用 `makemkvcon mkv ...`，而是采用**长驻子进程 + 同步二进制 RPC** 架构：

1. GUI 启动时拉起一个长驻子进程：`makemkvcon guiserver <ABI_VER>+<TRANSPORT>`。
2. 整个生命周期内（光驱扫描、打开光盘/ISO/BDMV、读取标题与轨道树、勾选/取消单个播放列表或音轨/字幕轨、修改轨道元数据/输出文件名、读写配置文件、执行 MKV 封装或光盘备份），全部通过二进制 RPC 与该 `guiserver` 进程交互。
3. 播放列表（Title）与轨道（Track）对象及选中状态均保存在 `makemkvcon` 进程内存中；前端仅持有每个节点的 **64 位句柄（`uint64`）**，所有勾选操作会实时同步回 `makemkvcon`。

### 1.2 两种传输层对比（为什么 Go 工程强烈推荐 `A0001+std`）

MakeMKV 协议在逻辑层统一面向 `AP_SHMEM` 消息结构体，底层实现过两种传输层（`ITransport`）：

| 传输标识 | 实现机制 | 适用场景 | Go 语言实现评估 |
| :--- | :--- | :--- | :--- |
| **`shm`**（默认） | POSIX 共享内存（`shm_open` + `mmap`）+ 双向命名信号量（`sem_open`/`sem_post`/`sem_timedwait`），Windows 为命名共享内存+Event | 官方桌面 Qt GUI 默认模式 | **不推荐**：需大量 CGO/系统调用，且 macOS 原生缺少 `sem_timedwait` |
| **`std`**（`-std`） | 通过子进程 `stdin` / `stdout` 管道收发小端序二进制帧 | 无头环境、跨平台、嵌入式调用（如 `libmmbd`） | **强烈推荐**：纯 Go 标准库（`os/exec`）即可实现，零 CGO、天然跨 Linux/macOS/Windows |

### 1.3 `guiserver + std` 路线 vs 传统 CLI 封装路线

如果外部 Web UI 仅调用传统命令行（`makemkvcon -r info` + `makemkvcon mkv`）：
- **无法精确单选任意音轨/字幕轨**：CLI 只能靠 `app_DefaultSelectionString` 或自定义 `.mmcp.xml` 规则过滤，遇到同语言多条音轨（如双英语音轨、评论音轨）或复杂筛选需求极易误选。
- **无法细粒度修改单条轨道元数据**（如语言代码、轨道名、MKV Flags、单 Title 输出文件名）。
- 驱动器状态实时监控、手动 DVD 模式交互、设置项增量编辑均割裂。

采用 **`guiserver + A0001+std`** 路线，Go 服务可获得与官方桌面 GUI **100% 等价的控制能力**。

---

## 第 2 章：进程拉起与握手协议（`A0001+std` 详解）

### 2.1 可执行文件定位与启动命令

官方桌面 GUI / `libmmbd` 的查找逻辑：
1. 若设置了环境变量 `MAKEMKVCON`，优先使用其指定路径；
2. 若未设置，则查找同级目录或系统默认可执行目录（Linux：`/bin`、`/usr/bin`、`/usr/local/bin`；macOS 常见位置：`/Applications/MakeMKV.app/Contents/MacOS/makemkvcon`；Windows：`makemkvcon64.exe` / `makemkvcon.exe`）。

Go 工程拉起子进程时的参数列表：

```text
<makemkvcon_path> guiserver A0001+std
```

- **标准输入/输出**：必须将子进程的 `stdin` 与 `stdout` 绑定为独立的管道（`cmd.StdinPipe()` / `cmd.StdoutPipe()`）；建议同时捕获 `stderr` 用于诊断异常崩溃。
- **环境变量继承**：必须继承或显式设置 `HOME`（Linux/macOS）等环境变量，`makemkvcon` 会据此定位 `settings.conf` 与数据目录。

### 2.2 精确握手时序（`A0001+std`）

子进程启动后，客户端必须严格按以下 3 步完成握手：

```text
Go 客户端                               makemkvcon guiserver A0001+std
    |                                                 |
    |--- 启动进程 (stdin/stdout pipe) --------------->|
    |                                                 |
    |    [步骤 1: 文本 ABI 握手]                       |
    |<-- stdout: "A0001:<transport_info>$" -----------|  (逐字节读取直到遇到 '$')
    |    校验前缀 == "A0001"                           |
    |                                                 |
    |    [步骤 2: 管道就绪同步字节]                    |
    |<-- stdout: 0xAA (单字节) -----------------------|  (跳过可能的前导字节直到 0xAA)
    |--- stdin:  0xBB (单字节) ---------------------->|
    |                                                 |
    |=============== 握手成功，进入 RPC 帧交互 ===============|
```

**关键实现细节**：
1. **步骤 1**：从 `stdout` **逐字节**读取（上限 511 字节，超时 29 秒），直到遇到 `$`（`0x24`）终止，将 `$` 替换为结束符。按 `:` 分割为两部分：
   - 第一部分必须是 `"A0001"`（`AP_ABI_VER`），否则版本不匹配应立即终止进程；
   - 第二部分在 `std` 模式下可忽略（仅在 `shm` 模式下用作共享内存名称）。
2. **步骤 2**：继续从 `stdout` 逐字节读取，**循环丢弃非 `0xaa` 的字节直到读到 `0xaa`**。
3. **步骤 3**：向 `stdin` 写入单字节 **`0xbb`**。

*(补充对比：`A0001+shm` 模式在步骤 1 拿到 `<shm_name>` 后，直接关闭 `stdout` 管道，调用 `shm_open` + `shm_unlink` + `mmap` 映射 `AP_SHMEM`，从 `args` 中解析两个命名信号量名并 `sem_open` + `sem_unlink`，再置位 `flags |= 0x01000000 (AP_SHMEM_FLAG_START)`，之后通过信号量乒乓通信。Go 工程使用 `std` 模式即可，无需实现 `shm`。)*

---

## 第 3 章：二进制帧协议与数据结构

### 3.1 逻辑消息结构：`AP_SHMEM`

尽管 `std` 模式通过管道收发字节流，协议双方的逻辑数据模型依然对齐于 `AP_SHMEM` 结构体：

| 字段 | 类型 | 大小 | 说明 |
| :--- | :--- | :--- | :--- |
| `cmd` | `uint32` | 4 B | 打包的命令头（高 8 位命令号、次 8 位参数个数、低 16 位负载字节数） |
| `flags` | `uint32` | 4 B | 控制标志位（主要供 `shm` 模式使用，见下文） |
| `pad1`, `pad2` | `uint32[2]` | 8 B | 对齐/内部保留字段 |
| `args` | `uint32[32]` | 128 B | 最多 **32 个** 32 位无符号整型参数 |
| `strbuf` | `uint8[65008]` | 65008 B | 变长负载缓冲区，最大有效写入上限通常按 **65000 字节** 截断 |

`flags` 位掩码常量：
- `AP_SHMEM_FLAG_START = 0x01000000`
- `AP_SHMEM_FLAG_EXIT  = 0x02000000`
- `AP_SHMEM_FLAG_NOMEM = 0x04000000`

### 3.2 命令头打包格式（`CmdPack`）

```text
 31       24 23        16 15                    0
+-----------+------------+-----------------------+
|  Cmd (8b) | ArgCnt(8b) |    DataSize (16b)     |
+-----------+------------+-----------------------+
```

- 打包公式：`cmdHdr = (uint32(cmd) << 24) | (uint32(argCount) << 16) | (uint32(dataSize) & 0xffff)`
- 解包公式：
  - `cmd      = uint8(cmdHdr >> 24)`
  - `argCount = uint8(cmdHdr >> 16)`（取值范围 `0..32`）
  - `dataSize = uint16(cmdHdr & 0xffff)`（取值范围 `0..65008`）

### 3.3 管道线缆格式（`CPipeTransport`）

所有多字节整型均按 **小端序（Little-Endian）** 编码。帧格式分两种：

#### 格式 A：标准变长帧
当 `!(dataSize == 0 && argCount == 0 && cmd < 16)` 时，整帧总长度为 `(1 + argCount) * 4 + dataSize` 字节：

```text
[4B: le32(cmdHdr)] [4B * argCount: le32(args[0]) ... le32(args[argCount-1])] [dataSize B: strbuf[0..dataSize-1]]
```

#### 格式 B：1 字节压缩帧（极易踩坑！）
当 **`dataSize == 0 && argCount == 0 && cmd < 16`**（等价于 `cmdHdr < 0x10000000`）时，发送方**仅发送 1 个字节**：

```text
[1B: byte(0xf0 | cmd)]
```

受此压缩规则覆盖的高频命令包括：
- `apNop (0)` → `0xf0`
- `apReturn (1)` → **`0xf1`（几乎每次 RPC 结束都发这 1 个字节！）**
- `apClientDone (2)` → **`0xf2`（无返回值回调应答时发这 1 个字节！）**
- `apCallSignalExit (3)` → `0xf3`
- `apCallOnIdle (4)` → **`0xf4`（每 ~90ms 轮询都发这 1 个字节！）**
- `apCallCancelAllJobs (5)` → `0xf5`

> **⚠️ Go 语言死锁警告**：
> 接收响应时，**绝对不能先调用 `io.ReadFull(stdout, hdr[:4])`**！因为当服务端返回 `apReturn` 时，管道里只会有 `0xf1` 这 **1 个字节**，`io.ReadFull(..., 4)` 会永远阻塞直至死锁。
>
> **正确读法（完全对照 `CPipeTransport::RecvCmd`）**：
> 1. 使用一个足够大的接收缓冲区（如 `66000` 字节），直接对原始 `stdout`（不要在上面做误判截断，单次 `Read(buf)` 即可拿到当前管道中已写入的数据）执行 `n, err := stdout.Read(buf)`；
> 2. 在 `have == 1` 时立即检查 `if buf[0] >= 0xf0`：若成立，**立刻判定收到了完整的 1 字节压缩帧**，解码为 `cmd = buf[0] - 0xf0`，`argCount = 0`，`dataSize = 0`，直接返回，不要再去读第 2 个字节！
> 3. 若不是单字节压缩帧，循环读取直到 `have >= 4`；从前 4 字节小端解出 `cmdHdr`、`argCount`、`dataSize`；计算 `allSize = (1 + argCount)*4 + dataSize`，继续循环读取直到 `have >= allSize`；
> 4. 按小端序解析 `args[0..argCount-1]`，并将 `buf[(1+argCount)*4 : allSize]` 拷贝为负载 `data`。

### 3.4 数据编码约定

1. **字符串编码**：底层二进制协议全部使用 **UTF-8** 字符串（官方 Qt GUI 中的 UTF-16 转换仅为了适配 Qt `QString`）。
   - 发送非空字符串 `s` 时：写入 `[]byte(s)` 并**追加末尾 `\x00`**，因此 `dataSize = len(s) + 1`。
   - 发送空指针（`NULL`）语义时（如清除配置项）：`dataSize = 0`（不写 `\x00`）。
   - 注意区分空串 `""`（`dataSize = 1`，仅含 `\x00`）与 `NULL`（`dataSize = 0`）。
2. **64 位句柄编码**：所有的 `uint64` 对象句柄（`m_handle`、`ExtraData` 等）在 `args` 中占用连续 2 个 `uint32`（小端序拆词）：
   - 低 32 位在前：`args[i]   = uint32(handle & 0xffffffff)`
   - 高 32 位在后：`args[i+1] = uint32(handle >> 32)`
   - 还原公式：`handle = uint64(args[i]) | (uint64(args[i+1]) << 32)`

---

## 第 4 章：同步 RPC 状态机与反向回调泵

### 4.1 严格半双工与 `ExecCmdPacked` 回调循环

协议是**严格串行、半双工的请求-应答模型**：任何时刻只能有一条未完成的事务。

一次完整的客户端 RPC 调用（对应 `CApClient::ExecCmdPacked`）内部是一个状态机循环：

```text
客户端发送 apCall* ──► 等待服务端响应 cmd
                           │
        ┌──────────────────┴──────────────────┐
        ▼                                     ▼
  cmd == apReturn (1)                   cmd == apBack* (192..206) 或 apNop (0)
        │                                     │
        ▼                                     ▼
  本次 RPC 结束，从最后一条             客户端在本地分发回调（更新UI状态/
  apReturn 帧的 args/strbuf            记录日志/弹窗收集用户选择等）
  读取本次调用的返回值                         │
                                              ▼
                                       客户端发送 apClientDone (2)
                                       (可附带 args/strbuf 作为回调返回值)
                                              │
                                              └──────► 回到“等待服务端响应”
```

- 若回调时收到 `apBackExit (201)`、`apBackFatalCommError (224)`、`apBackOutOfMem (225)` 或底层传输超时/失败，客户端直接退出循环并终止会话。
- 若收到未知的 `cmd`，官方客户端会将 `args[0] = 0` 附带 `apClientDone` 发回。
- 管道读取及信号量等待默认超时常数：`AP_SEM_TIMEOUT = 29`（秒）。注意：如果服务端正在执行耗时回调或长时间弹窗等待，务必注意 29 秒的读写超时边界。

### 4.2 `apCallOnIdle` 定时轮询泵

`makemkvcon guiserver` 是单线程/受控调度模型，**不会在空闲时主动通过管道向客户端推送数据**。所有耗时后台异步操作（光盘识别、解析结构、生成标题列表、MKV 转封装的实时进度条与日志消息）都必须由客户端周期性发起 **`apCallOnIdle (4)`** 来“泵出”积压的 `apBack*` 事件：

- 官方 GUI 使用 30ms 定时器每 3 次触发一次，即 **约 90ms~100ms 发送一次 `apCallOnIdle`**。
- 当处于弹窗阻塞状态或正在关闭过程中，应暂停发送 `OnIdle`（避免重入）。

---

## 第 5 章：完整协议常量与指令速查表

### 5.1 `AP_CMD` 命令码全表

| 枚举名 | 十进制值 | 方向 | 说明 |
| :--- | :---: | :---: | :--- |
| `apNop` | `0` | 双向/响应 | 空操作（收到后回 `apClientDone` 继续循环） |
| `apReturn` | `1` | 服务端 → 客户端 | 结束当前 `ExecCmd` 调用循环并返回结果 |
| `apClientDone` | `2` | 客户端 → 服务端 | 客户端处理完 `apBack*` 回调后的应答 |
| `apCallSignalExit` | `3` | 客户端 → 服务端 | 通知服务端保存必要状态并准备退出 |
| `apCallOnIdle` | `4` | 客户端 → 服务端 | 定时心跳，驱动后端任务并拉取 `apBack*` 事件 |
| `apCallCancelAllJobs` | `5` | 客户端 → 服务端 | 取消当前正在进行的扫描/转换/备份任务 |
| `apCallSetOutputFolder` | `16` | 客户端 → 服务端 | 设置 MKV 输出目录 |
| `apCallUpdateAvailableDrives` | `17` | 客户端 → 服务端 | 触发光驱设备枚举与状态更新 |
| `apCallOpenFile` | `18` | 客户端 → 服务端 | 打开本地镜像/光盘目录文件（ISO/IFO/BDMV/MKV等） |
| `apCallOpenCdDisk` | `19` | 客户端 → 服务端 | 打开指定索引的光驱光盘 |
| `apCallOpenTitleCollection` | `20` | 客户端 → 服务端 | 按定位符打开标题集合 |
| `apCallCloseDisk` | `21` | 客户端 → 服务端 | 关闭当前已打开的光盘（并可选弹出） |
| `apCallEjectDisk` | `22` | 客户端 → 服务端 | 弹出指定光驱 |
| `apCallSaveAllSelectedTitlesToMkv` | `23` | 客户端 → 服务端 | 将所有已勾选的 Title 及 Track 导出为 MKV |
| `apCallGetUiItemState` | `24` | 客户端 → 服务端 | 查询指定句柄节点的标志位（启用/展开状态） |
| `apCallSetUiItemState` | `25` | 客户端 → 服务端 | 设置指定句柄节点的标志位（勾选/取消/展开） |
| `apCallGetUiItemInfo` | `26` | 客户端 → 服务端 | 查询指定句柄节点的某个属性及可写性 |
| `apCallGetSettingInt` | `27` | 客户端 → 服务端 | 读取整型配置项 |
| `apCallGetSettingString` | `28` | 客户端 → 服务端 | 读取字符串配置项 |
| `apCallSetSettingInt` | `29` | 客户端 → 服务端 | 修改内存中的整型配置项 |
| `apCallSetSettingString` | `30` | 客户端 → 服务端 | 修改（或清除）内存中的字符串配置项 |
| `apCallSaveSettings` | `31` | 客户端 → 服务端 | 将内存中配置持久化写入磁盘（如 `settings.conf`） |
| `apCallAppGetString` | `32` | 客户端 → 服务端 | 获取应用级运行时只读字符串/列表项 |
| `apCallBackupDisc` | `33` | 客户端 → 服务端 | 执行整盘备份（BD 目录或 DVD ISO） |
| `apCallGetInterfaceLanguageData` | `34` | 客户端 → 服务端 | 获取 zlib 压缩的界面多语言字典二进制块 |
| `apCallSetUiItemInfo` | `35` | 客户端 → 服务端 | 修改或还原句柄节点的可写属性 |
| `apCallSetProfile` | `36` | 客户端 → 服务端 | 切换当前转换 Profile（`.mmcp.xml`） |
| `apCallInitMMBD` | `37` | 客户端 → 服务端 | `libmmbd` 专用：初始化 BD 解密上下文 |
| `apCallOpenMMBD` | `38` | 客户端 → 服务端 | `libmmbd` 专用：打开光盘解密会话 |
| `apCallDiscInfoMMBD` | `39` | 客户端 → 服务端 | `libmmbd` 专用：获取光盘加密元数据 |
| `apCallDecryptUnitMMBD` | `40` | 客户端 → 服务端 | `libmmbd` 专用：解密 M2TS 单元 |
| `apCallSetExternAppFlags` | `41` | 客户端 → 服务端 | 设置 `libmmbd` 集成的外部应用位图 |
| `apCallManageState` | `42` | 客户端 → 服务端 | 协议保留指令（`makemkvgui` 未调用） |
| `apCallAppSetString` | `43` | 客户端 → 服务端 | 向服务端传入应用级验证/解析字符串（如注册码校验） |
| `apBackEnterJobMode` | `192` | 服务端 → 客户端 | 通知 UI 进入任务进行中模式 |
| `apBackLeaveJobMode` | `193` | 服务端 → 客户端 | 通知 UI 退出任务模式（恢复主视图或空驱动器视图） |
| `apBackUpdateDrive` | `194` | 服务端 → 客户端 | 上报某个光驱槽位的最新状态与光盘信息 |
| `apBackUpdateCurrentBar` | `195` | 服务端 → 客户端 | 更新当前子步骤进度条 |
| `apBackUpdateTotalBar` | `196` | 服务端 → 客户端 | 更新总进度条 |
| `apBackUpdateLayout` | `197` | 服务端 → 客户端 | 更新进度页当前的步骤标题与信息键值行布局 |
| `apBackSetTotalName` | `198` | 服务端 → 客户端 | 设置总任务名称（String Code） |
| `apBackUpdateCurrentInfo` | `199` | 服务端 → 客户端 | 更新进度页指定行的值（或上报当前源名） |
| `apBackReportUiMessage` | `200` | 服务端 → 客户端 | 上报日志文本、状态事件或阻塞式 Yes/No/OK 弹窗 |
| `apBackExit` | `201` | 服务端 → 客户端 | 服务端请求客户端退出 |
| `apBackSetTitleCollInfo` | `202` | 服务端 → 客户端 | 下发 Title 集合根节点句柄及 Title 总数（`m_Updated=true`） |
| `apBackSetTitleInfo` | `203` | 服务端 → 客户端 | 下发第 `id` 个 Title 的句柄、轨道数、章节数及章节容器句柄 |
| `apBackSetTrackInfo` | `204` | 服务端 → 客户端 | 下发第 `id` 个 Title 下第 `trkid` 条 Track 的句柄 |
| `apBackSetChapterInfo` | `205` | 服务端 → 客户端 | 下发第 `id` 个 Title 下第 `chid` 个 Chapter 的句柄 |
| `apBackReportUiDialog` | `206` | 服务端 → 客户端 | 弹出结构化交互对话框（如 DVD 手动模式、单驱限制选择） |
| `apBackFatalCommError` | `224` | 内部错误码 | 通信致命错误 |
| `apBackOutOfMem` | `225` | 内部错误码 | 服务端内存不足（对应 `AP_SHMEM_FLAG_NOMEM`） |
| `apUnknown` | `239` | 内部占位 | 未知命令 |

### 5.2 客户端主动调用指令（`apCall*`）逐条规格

| 指令（代码） | 入参 `args[]` 与 `strbuf` | 返回（`apReturn` 时读取） | 行为与注意事项 |
| :--- | :--- | :--- | :--- |
| **`apCallSignalExit` (3)** | `0 args`, `0 bytes` | 无 | 优雅退出通知。官方客户端发送后会置 `flags \|= (AP_SHMEM_FLAG_EXIT \| 1)` |
| **`apCallOnIdle` (4)** | `0 args`, `0 bytes` | 无 | 触发后台事件泵，期间可能收到大量 `apBack*` 回调 |
| **`apCallCancelAllJobs` (5)** | `0 args`, `0 bytes` | 无 | 请求中断当前后台任务（异步中止，随后会收到 `apBackLeaveJobMode`） |
| **`apCallSetOutputFolder` (16)** | `0 args`, `strbuf = UTF-8 路径 + \0` | 无 | 设置 MKV 导出目录；必须在 `SaveAllSelectedTitlesToMkv` 前调用 |
| **`apCallUpdateAvailableDrives` (17)** | `args[0] = Flags`（启动时传 `0`；标志位：`1=NoScan`, `2=NoSingleDrive`） | `args[0] != 0` 表示成功 | 随后通常会在 `OnIdle` 中陆续收到 `apBackUpdateDrive` |
| **`apCallOpenFile` (18)** | `args[0] = Flags`（`0`=常规打开，`1=AP_OpenFlagManualMode` DVD 手动模式），`strbuf = 文件路径 + \0` | `args[0] != 0` 表示发起成功 | 支持 `.iso`、`VIDEO_TS.IFO`、`index.bdmv`、`MovieObject.bdmv`、`.mkv` 等 |
| **`apCallOpenCdDisk` (19)** | `args[0] = DriveIndex (0..15)`, `args[1] = Flags`（`0` 或 `1` 手动模式） | `args[0] != 0` 表示发起成功 | 打开物理/虚拟光驱中的光盘 |
| **`apCallOpenTitleCollection` (20)** | `args[0] = Flags`, `strbuf = Source + \0` | `args[0] != 0` | 通过源字符串打开标题集合 |
| **`apCallCloseDisk` (21)** | `args[0] = EjectIndex`（传 `16` 即 `AP_MaxCdromDevices` 表示仅关闭不弹出；传光驱索引 `0..15` 表示关闭并弹出） | `args[0] != 0` | 关闭当前光盘，服务端通常会回调清空 `TitleCollection` |
| **`apCallEjectDisk` (22)** | `args[0] = DriveIndex (0..15)` | `args[0] != 0` | 弹出指定光驱托盘 |
| **`apCallSaveAllSelectedTitlesToMkv` (23)** | `0 args`, `0 bytes` | `args[0] != 0` 表示任务已启动 | 按服务端当前记录的勾选状态与属性开始封装 MKV |
| **`apCallGetUiItemState` (24)** | `args[0] = handle_lo`, `args[1] = handle_hi` | `args[0] = flags` | `bit 0` = 是否启用/勾选；`bit 1` = 是否展开 |
| **`apCallSetUiItemState` (25)** | `args[0] = handle_lo`, `args[1] = handle_hi`, `args[2] = flags` | 无 | **实时更新选中/展开状态**（注意官方客户端本地会将 `bit 7 (0x80)` 置 1 作为已同步缓存标记，一起传入或仅传状态位均可，服务端关心 `bit 0`/`bit 1`） |
| **`apCallGetUiItemInfo` (26)** | `args[0] = handle_lo`, `args[1] = handle_hi`, `args[2] = AP_ItemAttributeId` | 若 `args[0] != 0`：值为字符串资源 Code（查语言表）；<br>若 `args[0] == 0 && args[1] == 0`：该属性不存在；<br>若 `args[0] == 0 && args[1] != 0`：值为 `strbuf`（UTF-8）；<br>`args[2] != 0`：该属性**可写** | 按需拉取 Title / Track / Chapter / Collection 属性 |
| **`apCallSetUiItemInfo` (35)** | `args[0] = handle_lo`, `args[1] = handle_hi`, `args[2] = AP_ItemAttributeId`, `args[3] = Mode`（`0`=清空/设空，`1`=设 `strbuf` 新值，`2`=Revert 还原默认），`strbuf` 仅 Mode=1 时有效 | `args[0] = 刷新提示码`（`1`=刷新本节点；`2`=刷新整棵树；`3`=刷新本节点及子节点；`4`=刷新本节点并重算父 Title 下所有轨道 MKV Flags） | 修改轨道名称、语言、输出文件名、MKV Flags 等 |
| **`apCallGetSettingInt` (27)** | `args[0] = ApSettingId` | `int32(args[0])` | 读取整型设置 |
| **`apCallGetSettingString` (28)** | `args[0] = ApSettingId` | `args[0] == 0` 为 `NULL`（未设置）；否则为 `strbuf` UTF-8 | 读取字符串设置 |
| **`apCallSetSettingInt` (29)** | `args[0] = ApSettingId`, `args[1] = int32(Value)` | 无 | 写入内存配置（需调 `SaveSettings` 落盘） |
| **`apCallSetSettingString` (30)** | `args[0] = ApSettingId`, `args[1] = (dataSize > 0 ? 1 : 0)`, `strbuf` | 无 | `dataSize == 0` 时表示传 `NULL`（删除自定义项、恢复内置默认） |
| **`apCallSaveSettings` (31)** | `0 args`, `0 bytes` | `args[0] != 0` 表示保存成功 | 将配置写回 `settings.conf`（或 Windows 注册表） |
| **`apCallAppGetString` (32)** | `args[0] = AP_vastr_*`, `args[1] = Index1`, `args[2] = Index2` | `args[0] == 0` 为 `NULL`；否则为 `strbuf` UTF-8 | 查询版本、Key 状态、Profile 列表、默认规则、语言列表等 |
| **`apCallAppSetString` (43)** | `args[0] = Id`, `args[1] = Index1`, `args[2] = Index2`, `args[3] = 0`, `args[4] = (dataSize > 0 ? 1 : 0)`, `strbuf` | 无 | 用于向服务端传入待解析的 Key 文本/文件路径等 |
| **`apCallBackupDisc` (33)** | `args[0] = DriveIndex`, `args[1] = Flags`（`bit 0 (1)=DecryptVideo`，DVD 传 `decrypt \| 6`，BD 传 `decrypt \| 2`）, `strbuf = 目标路径 + \0` | `args[0] != 0` | 执行整盘备份 |
| **`apCallGetInterfaceLanguageData` (34)** | `args[0] = Id`（GUI 传 `7000`） | `args[0] = Size1`（解压后字节数，`0` 表示无数据），`args[1] = Size2`（压缩字节数），`strbuf[0:Size2]` 为 zlib 数据 | 需先调用 `AppGetString(AP_vastr_InterfaceLanguage, 7000, 0)` |
| **`apCallSetProfile` (36)** | `args[0] = ProfileIndex`（`0..ProfileCount-1`） | `int32(args[0])`（实际生效的索引） | 切换当前转换 Profile；通常会触发服务端重建并重新下发 `TitleCollection` |
| **`apCallSetExternAppFlags` (41)** | `args[0] = Count`, `args[1..Count] = uint32[]` | `args[0] == 0` 表示成功 | 更新外部应用 `libmmbd` 集成开关（GUI 固定传 8 个 `uint32`） |

### 5.3 服务端反向回调指令（`apBack*`）逐条规格

| 指令（代码） | 载荷 `args[]` 与 `strbuf` | 客户端应答 (`apClientDone`) | 处理逻辑 |
| :--- | :--- | :--- | :--- |
| **`apBackEnterJobMode` (192)** | `args[0] = Flags` | 无参数 `apClientDone` | 标记进入后台任务态：`Flags>>24 == 0` 为正常进度视图；`0x80` 为光驱加载动画（`Flags&0xffff` 为光驱号）；`0x40` 为禁用操作态 |
| **`apBackLeaveJobMode` (193)** | 无 | 无参数 `apClientDone` | 任务结束，退出进度态，更新 Title 树或回到空驱动器页 |
| **`apBackUpdateDrive` (194)** | `args[0] = DriveIndex (0..15)`<br>`args[1] = 字符串位图`（`bit0`: DriveName, `bit1`: DiskName, `bit2`: DeviceName）<br>`args[2] = DriveState` (`AP_DriveState`)<br>`args[3] = DiskFlags` (`AP_DiskFsFlags`)<br>`args[4] = DiskDataSize`<br>`strbuf` 按 bit0/1/2 顺序存放 `\0` 结尾 UTF-8，紧随其后为 `DiskDataSize` 字节二进制 SCSI/介质信息 | 无参数 `apClientDone` | 更新光驱槽位信息；若该光驱正被打开且 `DriveState != 2 (Inserted)`，应关闭当前打开状态 |
| **`apBackSetTotalName` (198)** | `args[0] = TotalNameCode` | 无参数 `apClientDone` | 通过语言表解析任务总名称（0 表示保持不变） |
| **`apBackUpdateCurrentBar` (195)** | `args[0] = Value (0..65536)` | 无参数 `apClientDone` | 子进度条当前值（满值 `AP_Progress_MaxValue = 65536`） |
| **`apBackUpdateTotalBar` (196)** | `args[0] = Value (0..65536)` | 无参数 `apClientDone` | 总进度条当前值（满值 `65536`） |
| **`apBackUpdateLayout` (197)** | `args[0] = CurrentNameCode`<br>`args[1] = NameSubindex`<br>`args[2] = Flags`（`1` = 禁用 ETA）<br>`args[3] = Size (<=10)`<br>`args[4..4+Size-1] = Names[i]`（各信息行名称的 String Code） | 无参数 `apClientDone` | 刷新进度步骤标题（若 `CurrentNameCode` 文本含 `%`，用 `NameSubindex` 替换 `%1`）及动态信息键值行 |
| **`apBackUpdateCurrentInfo` (199)** | `args[0] = Index`, `strbuf = UTF-8 值` | 无参数 `apClientDone` | 若 `Index >= 65280` (`AP_ProgressCurrentIndex_SourceName`) 为当前源名称；否则更新第 `Index` 行信息值（若该行 Code 为 `5033`，值为剩余空间文本） |
| **`apBackReportUiMessage` (200)** | `args[0] = Code`, `args[1] = Flags`, `args[2..3] = ExtraData (uint64)`, `strbuf = UTF-8 文本` | `args[0] = 应答值`（`0=YES/OK`, `1=NO`, `-1=取消`） | **重要**：见下方 `AP_UIMSG_*` 掩码说明。`Flags & 64` 隐藏跳过；`Flags & 32` 调试日志；`Flags & 131072` 含 URL（`url_index=(ExtraData>>16)&0xffff`, `url_size=ExtraData&0xffff`）；若 `(Flags & 3854)` 命中 `BOXYESNO*` 等弹窗掩码，服务端会**阻塞等待**返回值 |
| **`apBackReportUiDialog` (206)** | `args[0] = Code`, `args[1] = Flags`, `args[2] = Count (<=32)`, `strbuf` 为大端编码数组（见 5.3.1 节） | `args[0] = 结果码`, `strbuf = 可选输入文本 + \0` | 弹出交互式对话框（如 `6220` 手动 DVD Title 串输入、`6226` 单驱限制提示） |
| **`apBackSetTitleCollInfo` (202)** | `args[0..1] = collHandle (uint64)`, `args[2] = Count` | 无参数 `apClientDone` | 初始化或重置 Title 列表（共 `Count` 个 Title） |
| **`apBackSetTitleInfo` (203)** | `args[0] = id`, `args[1..2] = titleHandle`, `args[3] = TrackCount`, `args[4] = ChapterCount`, `args[5..6] = chapContainerHandle` | 无参数 `apClientDone` | 设置第 `id` 个 Title 的句柄与轨道/章节数组大小 |
| **`apBackSetTrackInfo` (204)** | `args[0] = id`, `args[1] = trkid`, `args[2..3] = trackHandle` | 无参数 `apClientDone` | 设置第 `id` 个 Title 的第 `trkid` 条 Track 句柄 |
| **`apBackSetChapterInfo` (205)** | `args[0] = id`, `args[1] = chid`, `args[2..3] = chapterHandle` | 无参数 `apClientDone` | 设置第 `id` 个 Title 的第 `chid` 个 Chapter 句柄 |
| **`apBackExit` (201)** | 无 | 退出循环 | 服务端要求客户端终止 |

#### 5.3.1 `apBackReportUiDialog` 的 `strbuf` 大端编码规则

解析 `Count` 个条目时，指针 `p` 从 `strbuf[0]` 开始依次解析（注意此处为 **Big-Endian**）：
1. 读取 2 字节大端无符号数 `u16 = (uint16(p[0]) << 8) | uint16(p[1])`，`p += 2`；
2. 若 `(u16 & 0x8000) == 0`：
   - 本项为文本：`length = int(u16)`；
   - 取 `text[i] = string(p[:length])`（去掉尾部 `\0`），`codes[i] = 0`，`p += length`；
3. 若 `(u16 & 0x8000) != 0`：
   - 本项为资源码：再读 2 字节，`code = ((uint32(u16) & 0x7fff) << 16) | (uint32(p[0]) << 8) | uint32(p[1])`，`p += 2`；
   - `codes[i] = code`，`text[i] = ""`（需从语言表查询 `code`）。

已知对话框 `Code`：
- `6220` (`APP_DVD_MANUAL_TITLE`)：手动打开 DVD 时由用户输入 title/cell 选择表达式；用户确认时 `args[0] = 0 (AP_UIMSG_YES)` 且 `strbuf` 写入表达式 UTF-8 串，取消则 `args[0] = 1 (AP_UIMSG_NO)`。
- `6226` (`APP_SINGLE_DRIVE_TITLE`)：启用单驱模式时选择开放哪个光驱（选项 `0` 为 All，选项 `1..Count` 为具体设备）；确认返回选中索引，取消返回 `-1`。

### 5.4 完整辅助枚举与常量表

#### A. 节点属性枚举 `AP_ItemAttributeId`（`0..50`）

| ID | 枚举名 | 含义 | ID | 枚举名 | 含义 |
| :---: | :--- | :--- | :---: | :--- | :--- |
| 0 | `ap_iaUnknown` | 未知 | 26 | `ap_iaSegmentsMap` | 片段映射表（如 MPLS m2ts 序列） |
| 1 | `ap_iaType` | 节点类型（Title/Video/Audio/Subtitles等） | 27 | `ap_iaOutputFileName` | **输出 MKV 文件名（常可写）** |
| 2 | `ap_iaName` | **名称（常可写）** | 28 | `ap_iaMetadataLanguageCode` | **元数据语言代码（常可写）** |
| 3 | `ap_iaLangCode` | **轨道语言代码 ISO 639（常可写）** | 29 | `ap_iaMetadataLanguageName` | 元数据语言名称 |
| 4 | `ap_iaLangName` | 轨道语言名称 | 30 | `ap_iaTreeInfo` | 树形列表主显示摘要文本 |
| 5 | `ap_iaCodecId` | 编码 ID | 31 | `ap_iaPanelTitle` | 右侧详情面板标题 HTML |
| 6 | `ap_iaCodecShort` | 编码简称 | 32 | `ap_iaVolumeName` | 卷标名 |
| 7 | `ap_iaCodecLong` | 编码详称 | 33 | `ap_iaOrderWeight` | **轨道排序权重（常可写）** |
| 8 | `ap_iaChapterCount` | 章节数 | 34 | `ap_iaOutputFormat` | 输出编码格式 |
| 9 | `ap_iaDuration` | 时长（如 `1:52:10`） | 35 | `ap_iaOutputFormatDescription` | 输出格式描述 |
| 10 | `ap_iaDiskSize` | 可读体积（如 `24.5 GB`） | 36 | `ap_iaSeamlessInfo` | 无缝分支信息 |
| 11 | `ap_iaDiskSizeBytes` | 精确字节数（数字字符串） | 37 | `ap_iaPanelText` | 面板文本 |
| 12 | `ap_iaStreamTypeExtension` | 流扩展名 | 38 | `ap_iaMkvFlags` | **MKV Flags 规则串（常可写）** |
| 13 | `ap_iaBitrate` | 码率 | 39 | `ap_iaMkvFlagsText` | MKV Flags 可读描述（如 `d` 默认轨） |
| 14 | `ap_iaAudioChannelsCount` | 声道数 | 40 | `ap_iaAudioChannelLayoutName` | 声道布局名（如 `5.1(side)`） |
| 15 | `ap_iaAngleInfo` | 视角信息 | 41 | `ap_iaOutputCodecShort` | 转码后输出编码简称 |
| 16 | `ap_iaSourceFileName` | **源文件名（如 `00800.mpls`）** | 42 | `ap_iaOutputConversionType` | 输出转换类型 |
| 17 | `ap_iaAudioSampleRate` | 采样率 | 43 | `ap_iaOutputAudioSampleRate` | 输出采样率 |
| 18 | `ap_iaAudioSampleSize` | 采样位深 | 44 | `ap_iaOutputAudioSampleSize` | 输出采样位深 |
| 19 | `ap_iaVideoSize` | 视频分辨率（如 `1920x1080`） | 45 | `ap_iaOutputAudioChannelsCount` | 输出声道数 |
| 20 | `ap_iaVideoAspectRatio` | 视频宽高比（如 `16:9`） | 46 | `ap_iaOutputAudioChannelLayoutName` | 输出声道布局名 |
| 21 | `ap_iaVideoFrameRate` | 视频帧率（如 `23.976 (24000/1001)`） | 47 | `ap_iaOutputAudioChannelLayout` | 输出声道布局 |
| 22 | `ap_iaStreamFlags` | 流属性位掩码（十进制数字串，见 B 表） | 48 | `ap_iaOutputAudioMixDescription` | 输出混音描述 |
| 23 | `ap_iaDateTime` | 时间戳 | 49 | `ap_iaComment` | 备注 |
| 24 | `ap_iaOriginalTitleId` | 原始 Title ID | 50 | `ap_iaOffsetSequenceId` | 3D 偏移序列 ID |
| 25 | `ap_iaSegmentsCount` | 片段数 | `51` | `ap_iaMaxValue` | 枚举上界 |

#### B. 流标志位 `AP_AVStreamFlag_*`（对应 `ap_iaStreamFlags = 22` 的十进制数值）

| 常量名 | 值 | 含义 |
| :--- | :---: | :--- |
| `AP_AVStreamFlag_DirectorsComments` | `1` | 导演评论 |
| `AP_AVStreamFlag_AlternateDirectorsComments` | `2` | 备选导演评论 |
| `AP_AVStreamFlag_ForVisuallyImpaired` | `4` | 视障辅助音轨 |
| `AP_AVStreamFlag_CoreAudio` | `256` | 核心音轨（如 DTS-HD 中的 DTS Core，常作为派生子轨） |
| `AP_AVStreamFlag_SecondaryAudio` | `512` | 次级音频 |
| `AP_AVStreamFlag_HasCoreAudio` | `1024` | 包含核心音轨 |
| `AP_AVStreamFlag_DerivedStream` | `2048` | **派生流**（如 CoreAudio、Forced Subtitles，树视图中挂在父轨道下作为子项） |
| `AP_AVStreamFlag_ForcedSubtitles` | `4096` | 强制字幕（常作为 PGS 字幕的派生子轨） |
| `AP_AVStreamFlag_ProfileSecondaryStream` | `16384` | **Profile 次级输出流**（如由同一源轨衍生出的转码流，挂在上一条流下方） |
| `AP_AVStreamFlag_OffsetSequenceIdPresent` | `32768` | 存在 3D 偏移序列 ID |

#### C. 配置项枚举 `ApSettingId`（`0..42`，去掉 `apset_` 前缀即 `settings.conf` 键名，`apset_MaxValue = 43`）

| ID | 枚举名 | 类型 | 说明 |
| :---: | :--- | :---: | :--- |
| 0 | `apset_Unknown` | - | 未知 |
| 1 | `apset_dvd_MinimumTitleLength` | Int | 最小标题时长过滤（秒，默认常见 120） |
| 2 | `apset_dvd_TestMTL` | Int | 测试用最小标题时长 |
| 3 | `apset_dvd_SPRemoveMethod` | Int | DVD 结构保护移除策略（`0=Auto`, `1=CellWalk`, `2=CellTrim`, `3=CellFull`） |
| 4 | `apset_app_DataDir` | String | 用户数据目录（存放自定义 `.mmcp.xml`、dump 等） |
| 5 | `apset_app_Key` | String | 注册激活码 / Beta Key |
| 6 | `apset_app_KeyHash` | String | Key Hash |
| 7 | `apset_io_ErrorRetryCount` | Int | 读取重试次数 |
| 8 | `apset_io_IgnoreReadErrors` | Int | 是否忽略读取错误 |
| 9 | `apset_io_RBufSizeMB` | Int | 读缓冲区大小 MB（`0` 为 Auto） |
| 10 | `apset_io_TIPS_Server` | String | TIPS 服务器 |
| 11 | `apset_app_ExpertMode` | Int | 是否开启专家模式（`0`/`1`，开启后才可编辑属性/Profile/选轨规则） |
| 12 | `apset_io_DarwinK2Workaround` | Int | macOS K2 绕过选项（`0`/`1`/`2`） |
| 13 | `apset_fs_ForceIsoForUDF102` | Int | 强制将 UDF 1.02 视作 ISO |
| 14 | `apset_app_DestinationType` | Int | 输出目录模式（`0=None`, `1=Auto`, `2=SemiAuto`, `3=Custom`） |
| 15 | `apset_app_DestinationDir` | String | 自定义输出根目录 |
| 16 | `apset_app_ShowDebug` | Int | 是否展示调试日志（`0`/`1`） |
| 17 | `apset_app_DebugKey` | String | 调试 Key |
| 18 | `apset_app_PreferredLanguage` | String | 首选语言（ISO 639-2 三字母代码，如 `chi`、`eng`） |
| 19 | `apset_app_BackupDecrypted` | Int | 备份时是否默认勾选解密视频（`0`/`1`） |
| 20 | `apset_app_InterfaceLanguage` | String | 界面语言代码（`NULL`/空为 Auto） |
| 21 | `apset_app_UpdateEnable` | Int | 允许联网检查更新与获取 SVQ/HK（`0`/`1`） |
| 22 | `apset_app_UpdateLastCheck` | Int/String | 上次检查更新时间戳 |
| 23 | `apset_io_SingleDrive` | Int | 启用单驱模式（`0`/`1`） |
| 24 | `apset_app_ShowAVSyncMessages` | Int | 是否显示音画同步调试消息（`0`/`1`） |
| 25 | `apset_bdplus_DumpAlways` | Int | 总是转储 BD+ 调试文件（`0`/`1`） |
| 26 | `apset_app_AutoSubmitEnabled` | Int | 允许自动提交信息（`0`/`1`） |
| 27 | `apset_deprecated_s_BindIp` | - | 已废弃 |
| 28 | `apset_deprecated_s_BindPort` | - | 已废弃 |
| 29 | `apset_screen_geometry` | String | GUI 窗口位置几何 Base64 |
| 30 | `apset_screen_state` | String | GUI 窗口状态 Base64 |
| 31 | `apset_app_DefaultProfileName` | String | 默认 Profile 名称（`NULL`/空表示内置 Default） |
| 32 | `apset_app_DefaultSelectionString` | String | 默认轨道选择规则字符串（如 `-sel:all,+sel:(favlang\|nolang)...`） |
| 33 | `apset_app_Java` | String | Java (`java`) 可执行文件路径（用于 BD-J 播放列表混淆检测） |
| 34 | `apset_app_ccextractor` | String | `ccextractor` 可执行文件路径 |
| 35 | `apset_app_SiteInfoString` | String | 站点信息 |
| 36 | `apset_path_OpenFile` | String | 上次打开文件目录 |
| 37 | `apset_path_DestDir` | String | 目标目录 |
| 38 | `apset_path_BackupDirMRU` | String | 备份历史目录（`*` 分隔） |
| 39 | `apset_path_DestDirMRU` | String | 输出历史目录（`*` 分隔） |
| 40 | `apset_app_DefaultOutputFileName` | String | 默认输出文件名模板 |
| 41 | `apset_sdf_Stop` | Int | SDF 相关标志 |
| 42 | `apset_app_Proxy` | String | 网络代理设置 |
| 43 | `apset_MaxValue` | - | 枚举上界（总计 43 个有效配置槽位 `0..42`） |

#### D. 应用级运行时字符串键 `AP_vastr_*`（`0..26`）

| ID | 常量名 | 索引参数 / 返回说明 |
| :---: | :--- | :--- |
| 0 | `AP_vastr_Name` | 应用名称 |
| 1 | `AP_vastr_Version` | 版本号 |
| 2 | `AP_vastr_Platform` | 平台架构 |
| 3 | `AP_vastr_Build` | 构建信息 |
| 4 | `AP_vastr_KeyType` | 授权类型 |
| 5 | `AP_vastr_KeyFeatures` | 授权特性 |
| 6 | `AP_vastr_KeyExpiration` | Key 过期时间 |
| 7 | `AP_vastr_EvalState` | 试用期状态 |
| 8 | `AP_vastr_ProgExpiration` | 程序过期时间 |
| 9 | `AP_vastr_LatestVersion` | 最新可用版本 |
| 10 | `AP_vastr_RestartRequired` | 修改设置后若非 `NULL` 表示需要重启 `makemkvcon` 生效 |
| 11 | `AP_vastr_ExpertMode` | `'y'` 开头表示当前处于专家模式 |
| 12 | `AP_vastr_ProfileCount` | 可用 Profile 总数（十进制数字字符串） |
| 13 | `AP_vastr_ProgExpired` | `'y'` 开头表示当前 Beta/版本已过期 |
| 14 | `AP_vastr_OutputFolderName` | 当前光盘计算出的默认输出目录路径 |
| 15 | `AP_vastr_OutputBaseName` | 输出根目录基路径（用于备份默认路径拼接） |
| 16 | `AP_vastr_CurrentProfile` | 当前选中的 Profile 索引（十进制数字字符串） |
| 17 | `AP_vastr_OpenFileFilter` | 文件打开过滤器字符串 |
| 18 | `AP_vastr_WebSiteURL` | 官网 URL |
| 19 | `AP_vastr_OpenDVDFileFilter` | 手动 DVD 文件过滤器字符串 |
| 20 | `AP_vastr_DefaultSelectionString` | 内置默认选轨规则字符串 |
| 21 | `AP_vastr_DefaultOutputFileName` | 内置默认输出文件名模板 |
| 22 | `AP_vastr_ExternalAppItem` | `Index1 = 0..127`：`Index2=0` 返回状态字符（`status = c - 'a'`，`bit0` 可用，`bit1` 勾选；`'x'`/`':'` 结束）；`Index2=1` 名称；`Index2=2` 路径 |
| 23 | `AP_vastr_InterfaceLanguage` | `Index1 = 0..6999` 列出可选界面语言（格式 `xxx:Name`）；`Index1 = 7000` 触发准备语言包 |
| 24 | `AP_vastr_ProfileString` | `Index1 = 0..ProfileCount-1`, `Index2 = 0` 返回第 `Index1` 个 Profile 的显示名称 |
| 25 | `AP_vastr_KeyString` | 用于激活码校验与文本解析（配合 `apCallAppSetString`） |
| 26 | `AP_vastr_DlgMsgStr` | 购买/提示框文本数组 |

#### E. 驱动器、消息框及其他关键常量

- **驱动器状态（`AP_DriveState`）**：
  - `AP_DriveStateEmptyClosed = 0`（无碟且托盘关闭）
  - `AP_DriveStateEmptyOpen   = 1`（无碟且托盘弹出）
  - `AP_DriveStateInserted    = 2`（已插入光盘并就绪）
  - `AP_DriveStateLoading     = 3`（光盘加载中）
  - `AP_DriveStateNoDrive     = 256`（该槽位无驱动器）
  - `AP_DriveStateUnmounting  = 257`（正在卸载）
- **光盘文件系统标志（`AP_DiskFsFlags`）**：
  - `AP_DskFsFlagDvdFilesPresent    = 1`
  - `AP_DskFsFlagHdvdFilesPresent   = 2`
  - `AP_DskFsFlagBlurayFilesPresent = 4`
  - `AP_DskFsFlagAacsFilesPresent   = 8`
  - `AP_DskFsFlagBdsvmFilesPresent  = 16`
- **UI 消息标志与弹窗掩码（`AP_UIMSG_*`）**：
  - `AP_UIMSG_BOX_MASK     = 3854`（`0x0f0e`）
  - `AP_UIMSG_BOXOK        = 260`
  - `AP_UIMSG_BOXERROR     = 516`
  - `AP_UIMSG_BOXWARNING   = 1028`
  - `AP_UIMSG_BOXYESNO     = 776`
  - `AP_UIMSG_BOXYESNO_ERR = 1288`
  - `AP_UIMSG_BOXYESNO_REG = 1544`
  - 应答常量：`AP_UIMSG_YES = 0`，`AP_UIMSG_NO = 1`
  - 日志过滤：`AP_UIMSG_DEBUG = 32`，`AP_UIMSG_HIDDEN = 64`，`AP_UIMSG_EVENT = 128`，`AP_UIMSG_HAVE_URL = 131072`
  - 属性名查找偏移：`AP_UIMSG_VITEM_BASE = 5200`（`AP_ItemAttributeId(id)` 的界面显示标题在语言表中的 Code 为 `5200 + id`）
- **其他固定码**：
  - `AP_MaxCdromDevices = 16`
  - `AP_Progress_MaxValue = 65536`
  - `AP_Progress_MaxLayoutItems = 10`
  - `AP_APP_LOC_MAX = 7000`
  - `PROGRESS_APP_SAVE_MKV_FREE_SPACE = 5033`

---

## 第 6 章：核心业务链路端到端详解

### 6.1 本地化字符串表加载（必须实现）

在 `apCallGetUiItemInfo`、`apBackSetTotalName`、`apBackUpdateLayout` 中，`makemkvcon` 大量返回整型 **String Code**（如 `6201` 代表 `"Video"`、`6202` 代表 `"Audio"`、`6203` 代表 `"Subtitles"`）而非纯文本。

加载步骤（握手后第一时间执行）：
1. 调用 `AppGetString(23 /*AP_vastr_InterfaceLanguage*/, 7000, 0)`；
2. 调用 `GetInterfaceLanguageData(7000)`，取回 `Size1`（解压后大小）、`Size2`（压缩大小）及 `strbuf[0:Size2]`；
3. 使用 **zlib** 解压为长度为 `Size1` 的字节切片，将其视为小端序 `uint32` 数组 `u32[]`：
   - `count = u32[0]`
   - `codes   = u32[1 : 1 + count]`（升序排列，可二分查找）
   - `offsets = u32[1 + count : 1 + 2*count]`（单位是 **`uint32` 下标偏移**，即字节偏移为 `offsets[i] * 4`！）
4. 对第 `i` 个条目，从字节位置 `offsets[i] * 4` 开始按小端序连续读取 `uint16` 直到遇到 `0x0000`，用 `utf16.Decode` 转为 Go UTF-8 字符串，建立 `map[uint32]string`。

*(注：若在极端情况个别 fallback Code 不在语言表中，例如 `1001..1012`、`5009`、`6001`，可在本地提供一个小兜底表。)*

### 6.2 播放列表与音轨/字幕轨精确选择 → 导出 MKV 全链路

这是整个 Web UI 最核心的交互流程，包含四个阶段：

#### 阶段 1：打开源并接收句柄树
1. 调用 `apCallOpenCdDisk(driveIdx, 0)` 或 `apCallOpenFile(0, path)`；
2. 服务端返回 `apBackEnterJobMode`，Go 客户端以 ~90ms 间隔周期发送 `apCallOnIdle`；
3. 扫描结束时，服务端通过 `apCallOnIdle` 的回调循环依次发送：
   - `apBackSetTitleCollInfo(coll_h, N)`：创建根节点与 `N` 个 Title 槽位；
   - `apBackSetTitleInfo(i, title_h, trkCnt, chapCnt, chap_h)`（`N` 次）：绑定每个播放列表（如 `00800.mpls`）的 `title_h`；
   - `apBackSetTrackInfo(i, j, track_h)`（每个 Title 内 `trkCnt` 次）：绑定每条视频/音频/字幕/附件流的 `track_h`；
   - `apBackSetChapterInfo(i, k, chap_k_h)`（可选）；
   - 最后发出 `apBackLeaveJobMode`。

#### 阶段 2：构建树形结构与初始状态拉取
收到 `apBackSetTitleCollInfo` 及后续节点句柄后，Go 服务可主动遍历所有 Title 与 Track：
1. 对每个 Title 和 Track 调用 `apCallGetUiItemState(handle)` 拉取服务端按默认规则计算出的初始选中状态（`bit 0`）；
2. 对每个节点批量拉取前端展示必需的 `apCallGetUiItemInfo(handle, attrId)`：
   - **Title 常用**：`ap_iaType(1)`, `ap_iaName(2)`, `ap_iaChapterCount(8)`, `ap_iaDuration(9)`, `ap_iaDiskSize(10)`, `ap_iaDiskSizeBytes(11)`, `ap_iaSourceFileName(16)`, `ap_iaSegmentsCount(25)`, `ap_iaSegmentsMap(26)`, `ap_iaOutputFileName(27)`, `ap_iaTreeInfo(30)`
   - **Track 常用**：`ap_iaType(1)`, `ap_iaName(2)`, `ap_iaLangCode(3)`, `ap_iaLangName(4)`, `ap_iaCodecShort(6)`, `ap_iaCodecLong(7)`, `ap_iaAudioChannelsCount(14)`, `ap_iaAudioChannelLayoutName(40)`, `ap_iaAudioSampleRate(17)`, `ap_iaVideoSize(19)`, `ap_iaVideoFrameRate(21)`, `ap_iaStreamFlags(22)`, `ap_iaTreeInfo(30)`, `ap_iaMkvFlags(38)`, `ap_iaMkvFlagsText(39)`, `ap_iaOutputCodecShort(41)`
3. **树层级与可勾选规则（必须与官方 UI 一致）**：
   - Title 节点：可勾选。
   - 每个 Title 的 **第 0 条轨道（`j == 0`，主视频轨）不可取消勾选**（`checkable = false`）；`j >= 1` 的音轨、字幕轨、派生流全部可勾选。
   - 若 Track 的 `ap_iaStreamFlags` 含 `AP_AVStreamFlag_ProfileSecondaryStream (16384)`，挂在**上一条轨道**下作为子项；否则若含 `AP_AVStreamFlag_DerivedStream (2048)`（如 DTS Core、Forced Subtitles），挂在**上一条主轨道**下作为子项；其余直接挂在 Title 下。

#### 阶段 3：用户精确选择（某一个播放列表 + 部分音轨和字幕轨）
当用户在 Web UI 上勾选或取消勾选某一项时：
1. 前端调用后端 API（例如 `POST /api/items/{handle}/state` `{enabled: bool}`）；
2. Go 后端立即发送 `apCallSetUiItemState(handle_lo, handle_hi, flags)`（`bit 0` 设为 `1` 或 `0`，保持其它位或置 `0x80 | (enabled?1:0)`）；
   - 取消不需要的播放列表：只需发对应 `title_h` 的 `bit 0 = 0`，**不需要也不应该**修改未选中 Title 内部轨道的状态；
   - 在目标播放列表内只保留部分音轨/字幕轨：仅对需要变更的 `track_h` 发送 `apCallSetUiItemState(track_h, bit 0 = 0/1)`；
3. **关键联动刷新**：只要修改的是 Track 节点，Go 后端应当清空所属 Title 下**所有 Track** 的 `ap_iaMkvFlags(38)` 和 `ap_iaMkvFlagsText(39)` 缓存并重新调 `apCallGetUiItemInfo` 拉取一次——因为增删音轨/字幕轨会导致 `makemkvcon` 重新分配 MKV 默认轨（`d` 标志）或转换行为。
4. 若用户在专家模式修改了轨道名称、语言或输出文件名，调用 `apCallSetUiItemInfo(handle, attrId, Mode=1, newValue)`，并根据返回的刷新码（1/2/3/4）重拉受影响属性；若切换了 Profile，调用 `apCallSetProfile(idx)` 后重建 Title 树。

#### 阶段 4：触发导出（生成 MKV）
用户点击“Make MKV”时，Go 后端只需依次发送两条命令：
1. `apCallSetOutputFolder(outputDir + "\x00")`（确保目录存在且可写）；
2. `apCallSaveAllSelectedTitlesToMkv()`（**0 参数、0 负载**）。

`makemkvcon` 直接读取自己内存中各个 `title_h` 与 `track_h` 的最新状态执行抽流与混流。随后 Go 服务继续靠 `apCallOnIdle` 泵接收进度条、日志、提示/确认弹窗，直到收到 `apBackLeaveJobMode` 表示全部导出完成。

```text
Go 服务                                              makemkvcon guiserver
   |                                                          |
   |--- apCallOpenFile / apCallOpenCdDisk ------------------->|
   |<-- apBackEnterJobMode ... apReturn ----------------------|
   |--- (每 ~90ms) apCallOnIdle ----------------------------->|
   |<-- apBackSetTitleCollInfo / TitleInfo / TrackInfo -------|
   |<-- apBackLeaveJobMode ... apReturn ----------------------|
   |--- apCallGetUiItemState / GetUiItemInfo (构建完整JSON) -->|
   |                                                          |
   | [用户在 Web UI 选择 1 个播放列表及部分音轨/字幕轨]           |
   |--- apCallSetUiItemState(other_title_h, 0) -------------->|
   |--- apCallSetUiItemState(target_track_h1, 0) ------------>|
   |--- apCallSetUiItemState(target_track_h2, 1) ------------>|
   |--- apCallGetUiItemInfo(tracks, ap_iaMkvFlagsText) ------>| (刷新默认轨标记)
   |                                                          |
   | [用户在 Web UI 点击开始导出]                              |
   |--- apCallSetOutputFolder("/output/dir") ---------------->|
   |--- apCallSaveAllSelectedTitlesToMkv() ------------------>|
   |<-- apBackEnterJobMode ... apReturn ----------------------|
   |--- (每 ~90ms) apCallOnIdle ----------------------------->| (经 WebSocket 推进度/日志)
   |<-- apBackLeaveJobMode ... apReturn ----------------------|
```

### 6.3 配置文件（`settings.conf`）与 Profile（`.mmcp.xml`）机制

#### 1. 磁盘文件在哪？
| 文件类型 | Linux | macOS | Windows |
| :--- | :--- | :--- | :--- |
| **全局配置 (`settings.conf`)** | `~/.MakeMKV/settings.conf` | `~/Library/MakeMKV/settings.conf` | 注册表 `HKEY_CURRENT_USER\Software\MakeMKV` |
| **内置默认 Profile (`*.mmcp.xml`)** | `/usr/share/MakeMKV/appdata.tar` | `/Applications/MakeMKV.app/Contents/Resources/appdata.tar` | `<安装目录>\appdata.tar` |
| **用户自定义 Profile (`*.mmcp.xml`)** | `app_DataDir`（默认 `~/.MakeMKV/`） | `app_DataDir`（默认 `~/Library/MakeMKV/`） | `app_DataDir`（默认 `%USERPROFILE%\.MakeMKV\`） |

#### 2. 配置是如何传递给 `makemkvcon` 的？
- **由 `makemkvcon` 直接读写，客户端不直接碰磁盘配置**！启动 `makemkvcon guiserver A0001+std` 时命令行**不传**任何配置文件路径参数；`makemkvcon` 自己根据 `$HOME`（或 Windows 注册表）自动加载 `settings.conf`，读取其中的 `app_DataDir`，并合并加载内置 `appdata.tar` 与 `app_DataDir/*.mmcp.xml`。
- **Go 服务端读写全局设置**：
  - 读配置：调用 `apCallGetSettingInt(id)` / `apCallGetSettingString(id)`（参考 `ApSettingId` 枚举）；
  - 写配置：先逐项调 `apCallSetSettingInt` / `apCallSetSettingString`（若想删除自定义项恢复默认，传 `dataSize = 0` 即 `NULL`），再检查 `AppGetString(AP_vastr_RestartRequired)` 判断是否提示重启，最后调 `apCallSaveSettings()` 落盘写入 `settings.conf`。
- **Profile 选择**：
  - 获取列表：读 `AppGetString(AP_vastr_ProfileCount)`，循环 `0..count-1` 读 `AppGetString(AP_vastr_ProfileString, i, 0)`；
  - 临时切换：调 `apCallSetProfile(index)`（注意切换后必须重新同步 `TitleCollection` 树，因为音轨转码派生流和默认勾选会改变）；
  - 设为默认：写 `apset_app_DefaultProfileName` 后调用 `SaveSettings()`。
- **Web 工程隔离技巧**：如果 Web UI 希望拥有独立于桌面用户的配置沙箱，可在启动 `makemkvcon` 子进程时覆写其环境变量 `HOME=/path/to/webui-data`（Linux/macOS），`makemkvcon` 就会自动读写 `/path/to/webui-data/.MakeMKV/settings.conf`（macOS 下为 `Library/MakeMKV/settings.conf`）。*(注：仅纯 CLI 模式支持 `--profile=/path/to/x.mmcp.xml`，`guiserver` 模式直接通过 `app_DataDir` + `apCallSetProfile` 管理。)*

---

## 第 7 章：Go 语言 Web UI 实现指南与避坑清单

### 7.1 推荐并发模型：单会话 Actor + Channel 串行调度

由于 `makemkvcon guiserver` 管道通信是严格半双工的，**绝对不可让多个 HTTP 请求协程同时直接读写 `stdin`/`stdout`**。

```text
HTTP Handlers (REST API) ──► reqChan ──► [ Session Actor Goroutine ] ◄── 100ms Ticker (OnIdle)
                                                │           │
                                    stdin/stdout│           ▼
                                                │    WebSocket/SSE Hub ──► 浏览器前端
                                                ▼
                                     makemkvcon guiserver
```

建议一个 `Session` 结构体封装一个 `makemkvcon` 子进程与唯一一个调度 goroutine：
- 外部接口（打开光盘、勾选节点、改名、开始转换、读/改设置）全部封装成请求任务投递到 `reqChan`（带 `context.Context` 和结果 channel）；
- Actor goroutine 内 `select` 消费 `reqChan` 和 `100ms ticker`（仅在无待处理请求且不在阻塞对话框等待态时发 `apCallOnIdle`）；
- 收到 `apBack*` 回调时更新 Session 本地镜像状态（驱动器数组、Title 树、进度、日志、待确认弹窗），并向前端订阅者广播事件。

### 7.2 核心参考代码骨架（Go）

#### 1. 命令打包与管道帧收发（正确处理 `0xf0` 单字节压缩帧）

```go
package makemkv

import (
	"encoding/binary"
	"fmt"
	"io"
)

const (
	MaxArgs       = 32
	MaxStrBufSize = 65008
	MaxWriteStr   = 65000
)

func packCmdHdr(cmd uint8, argCount uint8, dataSize uint16) uint32 {
	return (uint32(cmd) << 24) | (uint32(argCount) << 16) | uint32(dataSize)
}

func unpackCmdHdr(hdr uint32) (cmd uint8, argCount uint8, dataSize uint16) {
	return uint8(hdr >> 24), uint8(hdr >> 16), uint16(hdr & 0xffff)
}

func SendCmd(w io.Writer, cmd uint8, args []uint32, data []byte) error {
	if len(args) > MaxArgs {
		return fmt.Errorf("too many args: %d", len(args))
	}
	if len(data) > MaxStrBufSize {
		return fmt.Errorf("payload too large: %d", len(data))
	}

	// 关键规则：无参数、无负载且命令号 < 16 时，压缩发送单字节 0xf0 | cmd
	if len(data) == 0 && len(args) == 0 && cmd < 16 {
		_, err := w.Write([]byte{0xf0 | cmd})
		return err
	}

	hdr := packCmdHdr(cmd, uint8(len(args)), uint16(len(data)))
	buf := make([]byte, (1+len(args))*4+len(data))
	binary.LittleEndian.PutUint32(buf[0:4], hdr)
	for i, v := range args {
		binary.LittleEndian.PutUint32(buf[4+i*4:8+i*4], v)
	}
	if len(data) > 0 {
		copy(buf[(1+len(args))*4:], data)
	}
	_, err := w.Write(buf)
	return err
}

// RecvCmd 必须直接对原始 stdout Reader 使用大缓冲区 Read，不可先 io.ReadFull(4)
func RecvCmd(r io.Reader, scratch []byte) (cmd uint8, args []uint32, data []byte, err error) {
	if len(scratch) < 4+MaxArgs*4+MaxStrBufSize {
		return 0, nil, nil, fmt.Errorf("scratch buffer too small")
	}

	have := 0
	for have < 4 {
		n, rerr := r.Read(scratch[have:])
		if n > 0 {
			have += n
			// 关键规则：单字节 >= 0xf0 为压缩帧（apNop=0xf0, apReturn=0xf1, apClientDone=0xf2...）
			if have == 1 && scratch[0] >= 0xf0 {
				return scratch[0] - 0xf0, nil, nil, nil
			}
		}
		if rerr != nil {
			if have >= 4 && rerr == io.EOF {
				break
			}
			return 0, nil, nil, rerr
		}
	}

	hdr := binary.LittleEndian.Uint32(scratch[0:4])
	cmd, argCount, dataSize := unpackCmdHdr(hdr)
	if int(argCount) > MaxArgs || int(dataSize) > MaxStrBufSize {
		return 0, nil, nil, fmt.Errorf("invalid frame header: cmd=%d args=%d size=%d", cmd, argCount, dataSize)
	}

	hdrBytes := (1 + int(argCount)) * 4
	allSize := hdrBytes + int(dataSize)
	if allSize > len(scratch) {
		return 0, nil, nil, fmt.Errorf("frame exceeds buffer: %d", allSize)
	}

	for have < allSize {
		n, rerr := r.Read(scratch[have:allSize])
		if n > 0 {
			have += n
		}
		if rerr != nil {
			if have >= allSize && rerr == io.EOF {
				break
			}
			return 0, nil, nil, rerr
		}
	}

	if argCount > 0 {
		args = make([]uint32, argCount)
		for i := 0; i < int(argCount); i++ {
			args[i] = binary.LittleEndian.Uint32(scratch[4+i*4 : 8+i*4])
		}
	}
	if dataSize > 0 {
		data = make([]byte, dataSize)
		copy(data, scratch[hdrBytes:allSize])
	}
	return cmd, args, data, nil
}
```

#### 2. 同步 RPC 与回调泵循环（`ExecCmd`）

```go
func (c *Client) ExecCmd(cmd uint8, args []uint32, data []byte) (retArgs []uint32, retData []byte, err error) {
	outCmd, outArgs, outData := cmd, args, data
	for {
		if err := SendCmd(c.stdin, outCmd, outArgs, outData); err != nil {
			return nil, nil, err
		}
		inCmd, inArgs, inData, err := RecvCmd(c.stdout, c.scratch)
		if err != nil {
			return nil, nil, err
		}
		if inCmd == CmdReturn {
			return inArgs, inData, nil
		}
		if inCmd == CmdBackExit || inCmd == CmdBackFatalCommError || inCmd == CmdBackOutOfMem {
			return nil, nil, fmt.Errorf("backend terminated/error: cmd=%d", inCmd)
		}

		// 分发 apBack* 回调（注意 apNop=0 直接回复空 apClientDone）
		replyArgs, replyData := c.handleCallback(inCmd, inArgs, inData)
		outCmd, outArgs, outData = CmdClientDone, replyArgs, replyData
	}
}
```

#### 3. 本地化语言表解析（`ParseLangTable`）

```go
func ParseLangTable(compressed []byte) (map[uint32]string, error) {
	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	if len(raw) < 4 {
		return nil, fmt.Errorf("lang data too short")
	}

	count := int(binary.LittleEndian.Uint32(raw[0:4]))
	if len(raw) < (1+2*count)*4 {
		return nil, fmt.Errorf("lang header truncated")
	}

	table := make(map[uint32]string, count)
	for i := 0; i < count; i++ {
		code := binary.LittleEndian.Uint32(raw[(1+i)*4 : (2+i)*4])
		u32Off := binary.LittleEndian.Uint32(raw[(1+count+i)*4 : (2+count+i)*4])
		byteOff := int(u32Off) * 4
		if byteOff < 0 || byteOff >= len(raw) {
			continue
		}
		var u16s []uint16
		for p := byteOff; p+1 < len(raw); p += 2 {
			v := binary.LittleEndian.Uint16(raw[p : p+2])
			if v == 0 {
				break
			}
			u16s = append(u16s, v)
		}
		table[code] = string(utf16.Decode(u16s))
	}
	return table, nil
}
```

### 7.3 工程避坑清单

1. **禁止使用 `io.ReadFull(stdout, hdr[:4])`**：再次强调，`0xf0..0xff` 单字节压缩帧在 `apReturn (0xf1)`、`apClientDone (0xf2)` 时必然出现，必须先通过单次 `Read` 判断 `have == 1 && buf[0] >= 0xf0`。
2. **避免阻塞弹窗导致后端卡死**：
   - `apBackReportUiMessage` 当 `(Flags & 3854)` 命中 `BOXYESNO` / `BOXYESNO_ERR` / `BOXYESNO_REG` 以及 `apBackReportUiDialog` 发生时，**`makemkvcon` 会一直挂起等 `apClientDone` 返回结果**（例如目标目录存在同名 MKV 文件时询问是否覆盖）。
   - Web 场景下用户可能未盯屏或已关闭页面，因此建议：**一方面实时推给前端弹窗等待交互，另一方面提供可配置的超时兜底或默认策略（如 `autoOverwrite` / 超时返回 `AP_UIMSG_NO`）**；同时注意不要在等待弹窗期间触发 29 秒的读取死锁（因为此时是 Go 等前端，尚未发 `apClientDone`，`makemkvcon` 在等 `stdin`，管道读未开始）。
   - 纯信息弹窗（`BOXOK=260` / `BOXERROR=516` / `BOXWARNING=1028`）在服务端推送告警日志后，直接自动回 `apClientDone(args=[0])` 即可，无需阻塞等待用户点 OK。
3. **优雅退出防止僵尸/孤儿进程**：
   - 退出会话时先发送 `apCallSignalExit`，随后关闭 `stdin` 并执行 `cmd.Wait()`；若超期未退再 `cmd.Process.Kill()`。
   - **切忌**多实例并发调用 `apCallSaveSettings` 写同一份 `settings.conf`。
4. **不要把 `apBack*` 中的重逻辑阻塞在管道回调内**：
   - 在 `handleCallback` 中收到 `apBackSetTitle*` 时，仅记录句柄和计数到内存；等当前的 `apCallOnIdle` 收到 `apReturn` 退出后，再批量发 `apCallGetUiItemState` / `apCallGetUiItemInfo` 拉取全部属性，绝对不可在 `handleCallback` 里面嵌套调 `ExecCmd`（因为协议半双工，嵌套发 `apCall*` 会破坏 `apClientDone` 同步）。
5. **Web UI 并发安全与架构建议**：
   - 若需同时处理多个光驱/ISO，可为每个任务启动独立 `makemkvcon guiserver` 实例，按光驱/任务 ID 路由；注意单驱模式或光盘扫描冲突时可通过 `HOME` 隔离配置或全局设置管理。
6. **开源协议说明**：
   - `makemkvgui/inc/lgpl/aproxy.h` 与 `makemkvgui/inc/lgpl/apdefs.h` 中定义的协议常量与结构体声明在文件头已明确声明为 **Public Domain（无版权限制）**，Go 工程可放心定义等价结构体与常量。
