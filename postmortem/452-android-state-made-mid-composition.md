# 452: Android 聊天点一下就闪退——后台线程头一回碰到的单例，状态比正在画的那一帧还新

日期：2026-12-24 · 平台：Android · 版本：9.79–9.98 有问题，9.99 修好 · 报告：ɴᴇᴋᴏ（Discord，9.89，Galaxy Z Fold7，Android 17）

## 现象

打开聊天时偶尔直接闪退：

```
java.lang.IllegalStateException: Reading a state that was created after the snapshot was taken
or in a snapshot that has not yet been applied
```

重开就好，再碰到要看运气。

## 根因

- 手指一按到聊天行上，`ThreadCache.ready()` 就在后台线程（`thread-cache`，agent 聊天是 `agent-cache`）里把这条聊天的 Markdown 先读一遍（`MarkdownAhead`，9.79 起）。
- 读的过程会碰到 `Christmas`、`LiveTranslator` 这些 `object`。Kotlin 的 `object` 谁先碰谁来建，于是它们里面的 `mutableStateOf` 是在后台线程上建出来的。
- 主线程这时可能正在排一帧。Compose 的一次组合只看得见它开始之前就有的状态；这个状态是半路冒出来的，只有一条比这一帧更新的记录，读它就抛异常。
- 在组合里面建的状态不会这样：Compose 会给它多记一条「一直就有」的初值。只有在快照之外、别的线程上建的才缺这一条。
- 9.84 加了圣诞彩蛋，几乎每条回复都会问 `Christmas`，碰上的机会就大了。

## 修复

- `support/SharedState.kt`：`sharedStateOf`、`sharedIntStateOf`、`sharedStateListOf` 等。它们先开一个自己的快照，在里面建状态再提交，这样状态从一开始就带着那条「一直就有」的初值，任何一帧都能读。
- 所有由 `object`、伴生对象和文件顶层持有的状态都换过来：44 个文件，83 处。界面和普通类里的状态不动。

## 测试

`SharedStateTest`：

- 在另一个线程上建普通状态，早先的快照读它会抛上面那个异常；换成 `shared…` 就能读。
- 用新的类加载器把 `Christmas`、`LiveTranslator` 在后台线程上建出来，再从早先的快照里读。修之前这条失败，报的就是用户日志里的那一句。
- 扫一遍源码：`object`、伴生对象、文件顶层不许再直接写 `mutableStateOf`。

## 教训

- 把活搬到后台线程时，除了看它自己碰的数据，还要看它会不会是第一个叫醒某个单例的。
- 单例里的状态一律用 `shared…`，靠测试守着，不靠记性。
- 在系统语言是中文的机器上，`L10n` 在单测里会去读翻译表，`AgentLaunchTest`、`ChatRailMarksTest` 各有一项因此失败；加 `-Duser.language=en` 就过，与代码无关。
