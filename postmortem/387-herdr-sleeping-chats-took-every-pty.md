# Postmortem: 睡着的 herdr chat 占满了 Mac 的全部 pty，新 chat 打不开

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-387 |
| **严重级别** | P1（herdr 新 chat、新 shell、其他 App 的终端都打不开） |
| **影响范围** | macOS 上 chat 积累到几百个的 herdr-core 用户（Linux 的上限是 4096，难碰到；Windows 的 ConPTY 没有这种上限） |
| **发现时间** | 2026-12-21（HQ：482 个 chat，其中 463 个在 alma-rest.sh 里睡着） |

## 现象

herdr 页面打开新 chat 报「Couldn't open the chat — Opening the tab — cannot start "/bin/zsh": Device not configured (os error 6)」。
`~/.local/state/herdr-core/default/holder.log` 里一排 `holder: t1f7: cannot start "/bin/zsh": Device not configured (os error 6)`。

## 根因

1. macOS 整台机器最多 `kern.tty.ptmx_max = 511` 个 pty，满了以后打开 `/dev/ptmx` 返回 ENXIO（Device not configured）。
2. 每个 herdr chat 的终端都占一个 pty。PM-368 把睡着的 chat 的 shell 换成 `alma-rest.sh`，省了内存，但脚本还在同一个终端里等输入，所以 **pty 没有还回去**。
3. herdr-core 的 kept 终端没有「有记录但不占 pty」的状态：程序退出后会被重新拉起来。所以只要 tab 还在，pty 就一直被占着。chat 只增不减，迟早占满 511 个。

## 修复（server-go/internal/herdr/ptyroom.go）

- **PtyUsage**：macOS 读 `kern.tty.ptmx_max`，并数 `/dev/ttysNNN`（每个在用的 pty 都有一个，释放后就消失，在 HQ 上用 `script` 验证过）；Linux 读 `/proc/sys/kernel/pty/{nr,max}`；其他系统不检查。
- **每次睡眠扫描都留出空余**：至少留 `PtyReserve` 个空闲 pty（上限的五分之一，最少 96 个；511 时是 102 个）。不够的话，按最后使用时间从旧到新自动归档睡着的 chat（`reason: auto`），每次最多归档 32 个。归档后的 chat 可以在 Archive 里用原来的 session 重新打开。
  不会归档的 chat：有人开着的、正在终端里打字的、正在唤醒或关闭的、在别的电脑上的，以及所在 workspace 只剩它一个 tab 的。最后这种归档时要开一个 shell 来保住 workspace，等于一个 pty 也没省下。
- **新 tab 遇到 ENXIO / ENOSPC 时**（`IsPtyExhausted`）：先马上归档一批睡着的 chat，然后最多重试 5 次，每次间隔 400ms，给被关闭的终端留时间退出。如果一个也归档不了，或者重试后还是失败，错误信息会告诉用户「所有 pty 都在用，请归档不用的 chat 或关掉别的终端窗口」，不再只给一句 os error 6。

## 教训

- PM-368 只看了内存这一种资源。pty 是**整台机器共用、而且有硬上限**的资源，数量还会随着 chat 增加一起涨。做「保留对象」类的设计时，每种它一直占着的资源都要乘上用户实际能积累的数量，再和系统上限比一比。
- 碰到系统级上限的错误（ENXIO、EMFILE、ENOSPC），要在出错的地方把它翻译成用户能处理的话，并且尽量自动腾出资源；不要把 os error 原样丢给用户。
