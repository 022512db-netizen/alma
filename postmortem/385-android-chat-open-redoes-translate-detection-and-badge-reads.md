# Postmortem: Android 每次打开对话，都要重做可见回复的语言判断，返回角标也要对每个对话读一遍设置

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-385（接 PM-384） |
| **严重级别** | P3：每次打开一个对话，页面第一次组合时多做两件可以省掉的事：(1) 每条可见回复都用正则重新切块、判断语言（为翻译按钮）；(2) 返回按钮旁的未读角标对列表里每个对话读几次设置和状态。两者合计约占打开对话时对话页组合开销的四分之一，并且和推入动画的第一帧挤在一起 |
| **影响范围** | Android 对话页（`LiveProseOnDemand`、`ChatUnreadBackBadge`） |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

1. **翻译按钮的判断放在组合里的 `remember` 中。** `LiveProseOnDemand` 用 `remember(text, live)` 保存 `LiveChunks.blocks(text)`，再用 `remember(blocks, source, target)` 判断哪些块是外语（`LiveLangDetect.shouldTranslate`，一串正则）。`remember` 只在同一次组合里有效：离开对话再进来，每条可见回复都要从头再算一遍，哪怕文字一个字都没变。
2. **角标逐个对话调用 `app.shouldSuppressLeadChildUnread(t)`。** PM-379 已经把它改成线性、并按变化缓存，但每次打开对话，`remember` 都要重新算一次（`threadId` 是新的）。而这个方法内部每次都读 `showLeadChildrenInUnread`：先读 `settingsFresh` 状态，还在没有新设置时拼出偏好的 key，去读 `Defaults`；再读 `leadChildIds` 状态。2000 个对话就是几千次状态读取，而这几个值角标在外面已经读过了。

## 发现过程

用正式包（R8，`-Palma.devHooks=true`，只为采样加 `-dontobfuscate`），在 mac1 的 Pixel 9 / API 35 模拟器上运行：2000 个对话的列表、12 个带富文本回复的对话，`simpleperf record -e cpu-clock` 采样 5 次打开、返回，按主线程统计每个函数的包含样本数。

打开对话时，`ChatView` 共约 90 个样本，其中：
- `LiveProseOnDemand` 19 个，正文的 markdown 渲染只占少数；`shouldTranslate` 8 个，`LiveChunks.blocks` 4 个。
- `ChatUnreadBackBadge` 13 个，其中 `getShowLeadChildrenInUnread` 12 个。

其余开销分散在输入框、导航栏、消息行的首次组合和绘制里，没有单一热点。模拟器用 swiftshader 软件渲染，RenderThread 的数字不代表真机。

## 修复

- **`LiveProseMemo`**：按文字保存回复的切块，以及按 (source, target) 计算出的外语块，最多保留 400 条（LRU）。`LiveProseOnDemand` 改为从这里取。没有外语块时，连切块都不再保存到组合里。回复正在输出时（`live`）仍然不判断，和原来一致。
- **角标**：在 `remember` 里直接使用外面已经读到的 `show`、`kids`，判断条件和 `shouldSuppressLeadChildUnread(t)` 相同，不再对每个对话调用 app 的 getter。

## 验证

同一套采样（第二次运行时 mac1 负载较低，主线程总样本 844 → 515，所以比较的是各函数自身的样本数）：

| | 修复前 | 修复后 |
|------|------|------|
| `LiveProseOnDemand` | 19 | 6 |
| `LiveLangDetect.shouldTranslate` | 8 | 0 |
| `ChatUnreadBackBadge` | 13 | 0 |

- 第一次打开某个对话时仍要判断一次语言；之后再打开同一个对话就直接复用结果。
- `LiveProseMemoTest`：结果和直接计算一致，同一文字、同一语言对第二次取到的是同一个对象，换目标语言会重新计算。
- `ChatTapCostTest` 通过；对话页亮色、暗色截图正常。
- `me.yetone.alma.chat.*` 单测只有 `ChatFlatListTest` 1 个失败，是 PM-383 里记录过的旧问题（按源码字符串断言），与本改动无关。

## 教训

- `remember` 的寿命只有一次组合。只依赖内容、而且很贵的结果（正则、解析），应按内容缓存在组合之外，否则每进一次页面就重算一遍。
- 在循环里调用 app 的 getter，看起来只是读一个字段，背后可能是状态读取、拼 key、读偏好。循环外已经读过的值，循环里直接用。
- 采样要用正式包（R8）。为了能看懂函数名，可以只在采样用的副本里加 `-dontobfuscate`，不需要 mapping 反混淆。
