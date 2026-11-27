# Postmortem: 更新后侧栏一直转圈、模型选不了，重开 Alma 没用，只有重启电脑能好

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-353 |
| **严重级别** | P1：整个 app 不可用，用户只能重启电脑 |
| **影响范围** | 原生桌面版（`desktop-native/`）启动时连接后端 `alma-server` 的流程；macOS 上最常见（更新、崩溃后旧 server 留在 23001） |
| **报告** | X: DgdOahd58462（macOS，浅色，中文界面）："最近几次更新出现好几次，只有重启电脑才能好" |

## 现象

窗口能打开，首页"今天聊点什么？"也画出来了，但侧栏线程列表只有一个转圈，永远不结束；模型选择器显示"选择模型..."。没有任何报错。退出再打开 Alma 还是这样，重启电脑才恢复。

## 根因

`sidecar.StartWith`（`desktop-native/internal/sidecar/sidecar.go`）在 23001 上只做一件事：`/api/health` 在 800ms 内回 200 就连上去，否则就自己起一个 server。问题有三处：

1. **端口被占着但不回话时，app 等的是错的端口。** 占着 23001 的可能是上一次留下的旧 server（Go 那半还在、Node 那半卡住或没起来，或者进程被挂起），也可能是别的程序。app 照样在 23001 上起新 server；Go server（`server-go/cmd/alma-server/main.go` 的 `listen()`）和 Node（`server.ts` 的 `findAvailablePort`）发现端口被占，都会**悄悄**换到 23002+，而 app 的 `fa6WaitHealthy` 一直盯着 23001，而且按设计"永不放弃"。于是 `Connect` 永远不会被调用，侧栏永远转圈。占端口的进程活多久，这个状态就持续多久，所以只有重启电脑才好。
2. **23001 上任何回 200 的 server 都会被直接连上**，不管是谁的、哪个版本。更新或崩溃留下的旧 server，如果 pid 文件里没记它（或者记的 owner pid 恰好被别的进程复用了，`fa6ReapOrphan` 就把它当成"还有 Alma 在用"跳过），它就会被原样接管。旧 server 的 Go 健康检查还是 ok，Node 那半却可能已经不在，于是 threads、models 请求永远等不到回应。
3. **UI 没有截止时间。** 侧栏 `!threadsReady` 的转圈、首页"正在启动 Alma 服务…"都没有超时，也没有重试或日志入口；`fetchThreads` 出错后 `threadsReady` 也一直是 false，同样转圈到底。

另外，启动过程中退出 app 时 `server` 变量还是 nil（`main.go` 只在 `StartWith` 返回后才赋值），自己刚起的 server 不会被停掉，下一次启动就又多了一个"别人的"占端口进程。

## 修复

- `sidecar/fa6_claim.go`：启动前先查是谁在 23001 上监听（macOS 用 `lsof`，Linux 用 `/proc`）。
  - 是 Alma 自己的 server（pid 文件里记的那个，且命令行仍是它；或者程序就在本 app 的 bundle 里），并且没有**正在运行的 Alma** 拥有它（owner 已死，或 owner pid 现在属于别的程序），就停掉它（SIGTERM，5s 后 SIGKILL）再起新的，不管它是否健康。
  - 别人的、回话的 server：照旧连上（Electron app、用户自己跑的 alma-server）。
  - 别人的、不回话的：不碰它，新 server 直接起在下一个空闲端口，app 用那个端口。
- `fa6WaitHealthy`：server 启动中如果约定端口不回话，就查它实际在监听哪个端口（`fa6Follow`），在那里健康就跟过去。
- `Options.OnSpawn`：server 一起来就交给 `main.go`，启动中退出也能把它停掉。
- `app/bk_wait.go`：后端 30s 内没连上、或连上了但线程列表没到，主区域显示"Alma 服务没有响应"，带「重试」（重启 app，旧 server 会被上面的逻辑换掉）和「打开日志文件夹」；server 起不来的报错页也加了这两个按钮。侧栏这时不再转圈。

## 测试

- 单元测试（`sidecar/fa6_claim_test.go`，mac2 上通过）：不回话的外部进程占端口 → 新 server 起在别的端口且不碰那个进程；server 自己挪了端口 → app 跟过去；旧 server 留在端口上（健康 / 不回话 / owner 已死 / owner pid 被复用）→ 被替换，pid 文件指向新 server；过期 pid 文件 → 正常启动，不给复用该 pid 的进程发信号；别人的健康 server 和正在运行的 Alma 的 server → 连上且不停掉。
- 真机检查（mac2）：用已发布的 0.4.1217 bundle 里的真实 Go server 当"旧 server"，分别在它正常回话、被 SIGSTOP 挂起两种情况下运行新的 `StartWith`：旧进程被停掉，新 server 接管同一端口，`/api/threads` 200（挂起那次约 6s，含 5s SIGKILL 等待）。端口被不回话的进程占住时，新 server 起在下一个端口，1s 内 `/api/threads` 200。
- `app/bk_wait_test.go`：截止前显示"正在启动"，截止后显示面板和两个按钮，线程到了面板消失；起不来时显示错误和两个按钮。

## 经验

- "永不放弃地等"必须等在对的地方：server 会自己换端口时，app 要么先挑好空闲端口，要么跟着 server 走，不能盯着一个别人占着的端口。
- 判断"是不是我们的进程"、"它的主人还在不在"，不能只看 pid 活着：pid 会被复用，要看命令行。
- 任何启动阶段的转圈都要有截止时间和出路（重试、日志），否则用户只能重启电脑。
