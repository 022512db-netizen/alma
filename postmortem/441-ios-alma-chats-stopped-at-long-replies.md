# 441: iOS Alma 自己的对话快滑时碰到长回复就停一下；等着的行被一起丢掉重做

- 日期：2026-12-24
- 平台：iOS
- 版本：1.69

## 现象

- 439 修好了 agent 对话的连续快滑，Alma 自己的对话还是老样子：手指不停地滑，每来一条长回复就停一下（iPhone 17 Pro 模拟器上 50–70 ms）。
- 老测试 `testACellIsAsHighAsItsRowHasBecome` 在 mac2 上失败，在 mac1 上通过，看起来像"机器忙"。

## 根因

1. `ChatCollectionView` 没有用上 439 的 `RowSlices`：`ahead.step` 在页面移动时直接返回 false，长回复要等滑进来的那一帧才整条生成。
2. `RowsAhead.buildNext` 从最近的一行往外走，碰到第一行要处理的就停下，然后只留下走过的行。列表自己也会提前做 cell（prefetching），会把最近的一行从等候处拿走；这时后面已经生成好的行全部被丢掉，再一行一行重做。从 PM-406 起就是这样。

## 修复

- `ChatCollectionView` 的 `ahead.step` 在页面移动时也生成，每帧一块；普通回复（`CellPayloadBox.slices`）和拆成几行的长回复（`LongReplyRow`）都读同一个 `RowSlices`。只有提前生成的行才分块，cell 自己生成的行不变。
- `buildNext` 找到要处理的一行以后继续往外走，把已经在等的行都留下；最多看 24 行，长对话里不会一直走到头。

## 效果

mac2，iPhone 17 Pro（iOS 27.2 模拟器），Alma 自己的对话，40 轮带代码、表格、图片和工具调用的回复从头滑到尾，新旧交替，各 4 趟，每趟 2761 帧：

| 每趟平均 | 改前 | 改后 |
|---|---|---|
| 超过 33 ms 的帧 | 39 | 0 |
| 最慢一帧 | 68.7 ms | 19.1 ms |
| 超出 8.3 ms 的时间合计 | 1970 ms | 764 ms |
| 超过 8.3 ms 的帧 | 76 | 239 |
| 主线程 CPU | 7281 ms | 8601 ms |

- 大停顿没有了，但一块本身要 4–9 ms（长回复的第一块 8.7 ms，列表 7 ms，表格 7.5 ms），所以略微超时的帧变多，还不是稳定的 120 帧。
- 第 2 处修复对快滑的数字没有影响：连续滑动时提前生成的行数修前修后完全一样（下滑 86 行，上滑 83 行），CPU 的差别（8 趟交替复测，−3.5%）在误差以内。它省的是页面停下来以后的重做。
- 只在模拟器上量过，没有真机数字。

## 验证

- mac1（iPhone 17 Pro，iOS 27.2 模拟器）17 组测试，142 条全部通过。新增：
  - `testTheRowsBehindOneTakenStay`：最近的一行被拿走，后面的行必须还是原来那几个对象。去掉第 2 处修复后，它和 `testACellIsAsHighAsItsRowHasBecome` 都失败（mac2）。
  - `testALongReplyIsBuiltABlockAtATimeWhileThePageMoves`、`testAReplyReachedEarlyIsShownWhole`：分块生成的回复，显示时必须是完整的，高度和 cell 自己生成的一样。

## 教训

- "机器忙，重跑就过"差点把一个真问题放过去：先弄清楚失败时那一行去了哪里。
- 缓存里"留下哪些"和"下一个做哪个"是两件事，不要让后者提前结束前者。
- 找到一个真问题，不等于找到了眼前那个数字的原因：以为重做是 CPU 变多的原因，数一数生成的行数就知道不是。

## 相关

- 439（连续快滑时按块生成）、406（提前生成下一屏的行）
