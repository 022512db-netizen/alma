# Postmortem: Linux 桌面版随机崩溃——WebKit 的垃圾回收用信号停住主线程，信号帧写进了 Go 的堆

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-396 |
| **严重级别** | P1：应用随机退出，日志是 Go 运行时的致命错误，每次都不一样 |
| **影响范围** | Linux 桌面版（x64 和 arm64），凡是开着网页视图的时候 |
| **来源** | Discord：Scott（Ubuntu 22.04） |

## 根因

1. Linux 版是纯 Go，通过 purego 调 GTK 和 WebKitGTK。主线程执行 Go 代码时，用的是 goroutine 的栈，那是 Go 堆里的一小块内存。
2. JavaScriptCore 会进到 Alma 自己的进程里：页面第一次发消息、或第一次返回脚本结果时就会加载。它有一个单独的回收线程，用 SIGUSR1 停住主线程再读它的栈。
3. 这个信号处理函数没有带 `SA_ONSTACK`，内核就把信号帧（1–3 KB）写在被打断的那个栈上。主线程正好在跑 Go 代码时，这些字节越过 goroutine 的栈，盖掉旁边的 Go 对象。
4. 回收线程发现停的位置不对会一直重试，所以一次回收可能写坏好几处。表现是 `unknown caller pc`、`unknown ABI part kind`、`found pointer to free object`、`marked free object in span`，和触发它的代码毫无关系。
5. 同一批处理函数里还有 SIGSEGV/SIGBUS，也没带这个标志。Go 本来能变成 panic 的空指针，会直接变成 "non-Go code set up signal handler without SA_ONSTACK flag"。

## 修复

`third_party/mygo/internal/linux/signals.go`：

- 给别的库装的处理函数补上 `SA_ONSTACK`。
- SIGUSR1 不能只补标志：JSC 发现自己不在线程本来的栈上就会放弃，让回收线程再试，那会永远试下去。所以换成一小段汇编 `gcSignal`：先在信号栈上接住信号，如果主线程当时在自己的系统栈上，再切回那个栈去调 JSC 的处理函数；如果在 goroutine 栈上，就留在信号栈上调，JSC 照旧重试，但不再写坏内存。
- 在 WebKit 初始化后、每次页面开始加载时、以及第一次收到页面的值之后各检查一次，因为 JSC 是用到时才装的。

## 验证

在 GitHub 的 Ubuntu 22.04 机器上（WebKitGTK 2.50.4，x64 和 arm64），用 `JSC_collectContinuously=1` 让回收线程不停工作：

- 真窗口压力测试，不带修复：x64 和 arm64 各 3 次，全部在几秒内崩溃，错误就是上面那几种。
- 带修复：各 3 次、每次 25 秒，全部通过，脚本结果没有错的。
- 不开连续回收时，带不带修复 25 秒内都不崩，执行次数也一样多：说明平时要很久才撞上一次，也说明修复没有拖慢。

## 没做的

- 没有拿 Scott 的机器或他的原始操作复现，对得上的依据是错误种类和 WebKit 源码。

## 教训

- 用 purego 不等于没有 cgo 的问题：只要把别人的库加载进 Go 进程，就要看它装了哪些信号处理函数、有没有 `SA_ONSTACK`。
- 每次都不一样的 Go 运行时致命错误，先当成堆被别人写坏了查，不要去改堆栈里出现的那行代码。

## 测试

- `TestGuardSignalsPutsHandlersOnTheSignalStack`
- `TestCollectorLeavesGoStacksAlone`（需要 libjavascriptcoregtk，不需要显示器；设 `MYGO_TEST_COLLECTOR_BARE=1` 会同时跑不带修复的版本作对照）
