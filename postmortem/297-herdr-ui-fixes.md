# Postmortem: Herdr 界面修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-297 |
| **严重级别** | P3 - 低 (界面与交互缺陷) |
| **影响范围** | 所有使用 Herdr 界面的用户，特别是查看长通知文本以及多工作区、多会话侧边栏的用户 |
| **发生时间** | 2026-10-30 |
| **持续时间** | 约 0 小时（两个修复在同一提交批次内完成） |
| **修复 Commits** | 2 个 |

## 事故描述

Herdr 界面存在两个独立缺陷。

第一个缺陷位于 `ChatItems.tsx` 的 `NoticeView` 组件：当通知文本超过四行时，组件使用 `line-clamp-4` 进行截断。由于 `line-clamp` 作用在带内边距的同一个元素上，文本在省略号下方仍会露出第五行的半行内容；同时该通知不可点击，用户无法展开查看完整文本，只能看到被截断的内容。

第二个缺陷位于 `activity.ts` 的 `conversations` 函数：侧边栏会话列表没有按照 Herdr 工作区及其标签页的原始顺序展示，而是根据 agent 状态（`blocked`/`working`）和最后活动时间进行重排。这导致用户切换工作区或在会话状态变化时，侧边栏顺序与标签栏顺序不一致，破坏用户的空间记忆和导航预期。

两个缺陷均为界面一致性、可用性问题，不涉及数据安全或核心业务逻辑错误。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-30 04:14 | fix(herdr): a long notice clamps cleanly and opens to its full text on click | `e766fbd5` |
| 2026-10-30 04:14 | fix(herdr): the sidebar keeps herdr's tab order instead of sorting by status and time | `dbb588e8` |

## 根因分析

### 问题 1: 长通知截断作用于带内边距的同一元素，且无展开入口

**文件**: `src/components/herdr/ChatItems.tsx`

**问题**：`NoticeView` 组件将 `line-clamp-4` 与 `px-2.5 py-1.5` 等内边距样式放在同一个 `<span>` 上。`line-clamp` 的截断行为发生在内容盒边缘，而内边距会让容器高度比实际文本行高多出一段空间，导致第五行文本在省略号下方露出半行。此外，该通知没有任何点击/键盘交互，用户无法查看完整内容。

```typescript
// 问题代码（src/components/herdr/ChatItems.tsx，约第 117-119 行）
function NoticeView({ text }: { text: string }) {
    return (
        <div className="flex justify-center">
            <span className="line-clamp-4 max-w-[80%] rounded-lg bg-muted/60 px-2.5 py-1.5 text-center text-[11.5px] text-muted-foreground">{text.trim()}</span>
        </div>
    );
}
```

**修复**：将外层改为 `<button>` 承载背景和内边距，内层 `<span>` 专门负责文本截断和展开。点击按钮时切换 `open` 状态，展开后移除 `line-clamp-4`；同时增加 `aria-expanded` 提升可访问性。这样既修复了半行露出问题，又提供了查看全文的交互入口。

```typescript
// 修复代码（src/components/herdr/ChatItems.tsx）
function NoticeView({ text }: { text: string }) {
    const [open, setOpen] = useState(false);
    // The clamp sits on the inner span: on the padded box it clips at the
    // padding edge, so half of the fifth line shows under the ellipsis.
    return (
        <div className="flex justify-center">
            <button
                type="button"
                onClick={() => setOpen(o => !o)}
                aria-expanded={open}
                className="max-w-[80%] cursor-default rounded-lg bg-muted/60 px-2.5 py-1.5 text-center text-[11.5px] text-muted-foreground"
            >
                <span className={cn('select-text whitespace-pre-wrap break-words', !open && 'line-clamp-4')}>{text.trim()}</span>
            </button>
        </div>
    );
}
```

### 问题 2: 侧边栏会话顺序被动态状态排序覆盖

**文件**: `src/lib/herdr/activity.ts`

**问题**：`conversations` 函数在构建会话列表后，使用 `stableSorted` 按 `rank` 和 `time` 重排。`rank` 将 `blocked` 会话排在最前，`working` 其次，其余按最近活动时间排列。这导致侧边栏顺序会随 agent 状态或活动时间变化而改变，不再与 Herdr 标签栏的固定顺序一致。原注释声称“按列表显示顺序”，但实现与此矛盾。

```typescript
// 问题代码（src/lib/herdr/activity.ts，约第 191-206 行）
/** Asking first, then working, then the most recent. */
const rank = (p: HerdrPane) => (p.agent === null ? 2 : p.agentStatus === 'blocked' ? 0 : p.agentStatus === 'working' ? 1 : 2);

/** A host's conversations, one per tab, in the order the list shows them; `workspaceID` narrows to one project. */
export function conversations(s: HerdrSnapshot, a: ActivityState | null, workspaceID: string | null): Conversation[] {
    const list: Conversation[] = [];
    for (const tab of s.tabs) {
        // ...
        if (!pane) continue;
        list.push({ tab, pane, title: conversationTitle(s, pane), time: a?.times[pane.id] ?? null, unread: isUnread(a, pane) });
    }
    return stableSorted(list, (x, y) => {
        const rx = rank(x.pane);
        const ry = rank(y.pane);
        if (rx !== ry) return rx < ry;
        return (x.time ?? -1) > (y.time ?? -1);
    });
}
```

**修复**：移除基于状态和时间的排序逻辑，改为只按 `s.workspaces` 的工作区顺序进行稳定排序。由于 `list` 本来就来自 `s.tabs` 的原始顺序，这里使用 `place` 映射将同一个工作区的会话归组，同时用稳定排序保留工作区内标签页的原始先后顺序。

```typescript
// 修复代码（src/lib/herdr/activity.ts）
/**
 * A host's conversations, one per tab, in herdr's own order: its workspaces
 * as it lists them, each one's tabs as its tab bar has them. A tab that
 * starts working or asks something stays where it is; `workspaceID`
 * narrows to one project.
 */
export function conversations(s: HerdrSnapshot, a: ActivityState | null, workspaceID: string | null): Conversation[] {
    const list: Conversation[] = [];
    for (const tab of s.tabs) {
        // ...
        if (!pane) continue;
        list.push({ tab, pane, title: conversationTitle(s, pane), time: a?.times[pane.id] ?? null, unread: isUnread(a, pane) });
    }
    const place = new Map(s.workspaces.map((w, i) => [w.id, i]));
    const at = (c: Conversation) => place.get(c.tab.workspaceID) ?? s.workspaces.length;
    return stableSorted(list, (x, y) => at(x) < at(y));
}
```

同时，本次修复在 `src/lib/herdr/herdr.test.ts` 中新增了 `conversations` 排序测试，覆盖了以下场景：

```typescript
it("keeps herdr's order whatever is working, asking or recent", () => {
    expect(conversations(s, recent, null).map(c => c.tab.id)).toEqual(['a', 'b', 'c', 'd']);
});

it('narrows to one project', () => {
    expect(conversations(s, recent, 'w2').map(c => c.tab.id)).toEqual(['c', 'd']);
});
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e766fbd5` | fix(herdr): a long notice clamps cleanly and opens to its full text on click |
| `dbb588e8` | fix(herdr): the sidebar keeps herdr's tab order instead of sorting by status and time |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **文本查看** | 低 | 长通知超过 4 行时无法展开，用户可能错过关键信息；半行文本露出影响视觉整洁。 |
| **导航混乱** | 中 | 侧边栏会话顺序与 Herdr 标签页顺序不一致，状态变化时会话项自动重排，干扰用户的空间记忆和操作效率。 |
| **可访问性** | 低 | 原通知文本不可点击，也没有键盘可访问的展开入口，用户无法查看完整内容。 |
| **跨工作区体验** | 中 | 多工作区场景下，会话顺序与标签栏不一致，用户难以定位目标会话。 |

## 经验教训

### 1. 截断组件必须将装饰容器与文本截断容器分离

`line-clamp` 配合 `padding` 会导致截断边界与视觉容器不一致，产生半行露出等问题。对于需要截断的文本，应让截断只作用于文本容器，避免内边距参与截断计算。同时，任何截断都不应该成为信息的“死胡同”，必须提供明确的展开入口。

**行动项**: 封装通用 `ExpandableClampedText` 组件，统一处理截断、展开、`aria-expanded` 和可访问性。

### 2. 列表顺序是用户空间记忆的一部分，不应被动态状态排序破坏

侧边栏会话列表与标签页顺序一致，是用户建立空间记忆的基础。按 `blocked`/`working`/最近时间排序虽然可能有助于“优先关注”，但会牺牲用户对位置的稳定预期。当需求明确要求“保持 Herdr 自己的顺序”时，不应插入额外排序逻辑。

**行动项**: 在 UI 开发规范中明确“固定源顺序”与“动态排序”的适用场景；对需要固定顺序的列表添加回归测试。

### 3. 单元测试应锁定固定顺序语义

本次修复后新增的测试防止了未来再次引入状态排序逻辑，确保即使会话进入 `working` 或 `blocked` 状态，侧边栏顺序也不会改变。这是防止回归的有效手段。

**行动项**: 将 `conversations` 测试纳入 CI 门禁，并在其他列表组件中推广固定顺序测试。

## 预防措施

### 短期

- [ ] 为 `NoticeView` 添加组件测试，覆盖 4 行截断和点击展开/收起行为。
- [ ] 排查代码库中所有 `line-clamp-*` 与 `px/py` 等 padding 类作用于同一元素的场景。
- [ ] 将新增的 `conversations` 排序测试纳入 CI 流程。

### 长期

- [ ] 抽象通用 `ExpandableClampedText` 组件，统一长文本截断与展开交互。
- [ ] 在 UI 开发规范中明确固定顺序列表与动态排序列表的使用准则。
- [ ] 为 Herdr 侧边栏和通知区域增加视觉回归 / E2E 测试，覆盖多工作区、多状态和长文本场景。

## 相关文档

- `src/components/herdr/ChatItems.tsx` - Herdr 聊天项组件；修复长通知截断与展开行为。
- `src/lib/herdr/activity.ts` - Herdr 活动状态派生逻辑；修复侧边栏会话排序。
- `src/lib/herdr/herdr.test.ts` - Herdr 单元测试；新增 `conversations` 顺序回归测试。