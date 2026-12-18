# Postmortem: 几百个睡着的 herdr chat，各自的 shell 把整台 Mac 拖死

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-368 |
| **严重级别** | P0（整机无响应，只能硬重启） |
| **影响范围** | macOS / Linux 上用 herdr-core 的 Alma 桌面版；chat 越多、shell 提示符越重（powerlevel10k、starship 的 git 状态）越严重 |
| **发现时间** | 2026-12-17（HQ 多次卡死，用户分不清是 Alma Server、Herdr 还是 OMP） |

## 现象

机器用一阵就整机卡死，鼠标都不动。卡死那次的进程表：416 个 `gitstatusd`（合计 14.3 GB）、
1729 个 `zsh`（6 GB），swap 几乎耗尽。

## 根因

1. **睡眠只停了 agent，没停终端。** 睡眠扫描（`sleepsweep.go`）让空闲 chat 的 agent 退出，tab 和它的
   herdr-core 终端（`keep:true`）原样保留。这个终端回到用户的登录 shell，带着 powerlevel10k 的
   `gitstatusd`（每个 30 MB 左右）一直跑着。
2. **chat 只会越积越多。** 用户积累了约 424 个睡着的 chat，也就有约 424 个 shell 和 gitstatusd。
3. **herdr-core 重启时同时拉起所有终端。** holder 或 core 重启时，`recover_kept` 会把所有 kept 终端的
   shell 同时拉起。几百个 zsh 同时加载 p10k、起 gitstatusd、扫 git 仓库，内存和 IO 一下子被打满。

所以每个睡着的 chat 看起来都很便宜，几百个加在一起就是 20 GB；平时这些开销慢慢涨，到 herdr-core 重启那一刻一下子全部压上来。

## 修复（corerest.go）

睡着并且 30 分钟没人用的 chat，把它终端里的 shell **原地换成一个约 2 MB 的 `/bin/sh` 脚本**
（`~/.local/state/alma/herdr/alma-rest.sh`）：

- 往 shell 里敲 `^U exec /bin/sh alma-rest.sh --typed zsh -l`：pid、终端地址、tab、pane id 全不变，
  桌面、iOS、Android 都不用改；`exec` 让 zsh 退出，gitstatusd 跟着退出。
- 脚本用 OSC 7577（herdr-core 0.1.23）告诉 herdr-core：重启后拉起的是这个脚本，不是登录 shell。所以
  herdr-core 再重启，也不会同时拉起几百个 zsh。
- 收到一行输入（唤醒时的 Enter，或者用户自己在终端里按回车），脚本先发 `clear=1` 清掉恢复命令，再
  `exec zsh -l`。唤醒流程（`SleepCalls.wake`）和 `agent.start` 都会先把 shell 叫回来，再 `cd`、起 agent。
- 每轮扫描最多处理 8 个，每个 chat 30 分钟内只检查一次。已经积累的睡眠 chat 会逐步被处理，旧版
  herdr-core 重启后拉起的 shell 也会被再次处理。
- 下面这些不处理：
  - 有人开着的 chat、正在终端里打字的、正在唤醒的；
  - 远程机器、Windows；
  - 前台不是 shell 的（比如 `npm run dev`）；
  - 1 秒内屏幕在变的；
  - 正在问问题的（`[Y/n]`、zsh 的 `[nyae]?`）；
  - 处于续行状态的（`dquote>`、`>`）。

在 HQ 上用真实的 hc 0.1.23 验证过：处理后 gitstatusd 消失，sh 占 2 MB；`terminals.json` 里记下了
`/bin/sh alma-rest.sh zsh -l` 作为恢复命令；按回车后同一个 pid 回到 `zsh -l`，恢复命令被清掉。

## 教训

- 「保留 tab」和「保留进程」是两回事。持久化的 UI 状态不该让进程一直跟着活下去。
- 评估单个对象的开销时，要乘上用户实际会积累的数量，还要考虑**同时恢复**的最坏情况。
- 能在原地、可逆地释放资源时，不要去改标识符（pane id、终端地址）。改标识符会牵动三端和几十处调用。
