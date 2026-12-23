# 410: macOS 上 git status 的多线程互相等待，CPU 白花一倍多

日期：2026-12-23 · 平台：桌面端后台服务（macOS） · 版本：0.4.3002

## 现象

408 之后，启动后第一次看所有对话文件夹仍要约 27 秒的 git CPU；窗口开着 1 小时还剩 22 秒，几乎全是 `git status`。

## 根因

`git status` 和 `git add -A` 要对索引里的每个文件做一次 `lstat`。`core.preloadIndex` 默认打开，git 会用最多 20 个线程做这件事。在 macOS 上这些线程在内核里互相等锁：一次 status 用户态约 0.02 秒，内核态约 0.5 秒。答案一样，等待时间也几乎一样，多出来的 CPU 是白花的。

## 修复

`internal/gitargs.Index` 给需要看整个索引的 git 命令加上 `-c core.preloadIndex=false`，只在 macOS 的本地磁盘上加。三处使用：

- 对话文件夹标记的 `git status`（`internal/herdr/landed.go`）
- agent 每轮存档的 `git add -A`（`internal/herdr/checkpoints.go`）
- Git 面板的 `git status`（`internal/workspaces/git.go`，远程工作区除外）

网络磁盘上每次 `lstat` 都要等一次往返，多线程确实更快，所以保持 git 默认。Linux 和 Windows 没有测过，也保持默认。

## 验证

真实的 47 个对话文件夹（只读），新旧交替 3 轮的平均值，时钟是模拟的：

| | 0.4.3000 | 0.4.3002 |
|------|------|------|
| 启动后第一次：git 的 CPU | 27.4 s | 13.0 s（−53%） |
| 启动后第一次：等待 | 4.5–7.2 s | 5.0–5.7 s |
| 窗口开着 1 小时：git 的 CPU | 22.3 s | 11.0 s（−51%） |

1.3 万个文件的 worktree：存档的 `git add -A` 从 150 ms 以上降到 60–67 ms CPU；Git 面板的 status 从 186–194 ms 降到 65–67 ms CPU，等待从约 61 ms 变成约 70 ms。

47 个文件夹的 `git status` 输出逐一比对，9 次全部一致。

## 教训

- 看 CPU 要把内核态和用户态分开。用户态很少、内核态很多，通常是线程在抢锁，不是活多。
- 一次只跑一个 status 时，单线程的等待会变长（47 个依次跑 4.5 s 变 11 s）。这里能换，是因为本来就 4 个一起跑。
