// The conversation. Assistant text is flat and full-width; user messages
// are accent bubbles. The list is bottom-anchored and follows streaming
// only while the reader is already at the bottom.

import GameController
import SwiftUI
import UIKit

struct ChatView: View {
    @Bindable var model: ThreadModel
    @AppEnvironment private var app
    /// Within `bottomSlack` of the end of the conversation.
    @State private var atBottom = true
    /// Whether streaming keeps the reader pinned to the bottom. Off the
    /// moment a finger pulls toward older content — before the offset even
    /// moves — and on again once the reader is back at the bottom (or sends,
    /// or taps the arrow). The old rule "follow while the bottom sentinel is
    /// on screen" lost that fight: the sentinel is a lazy child, so it stayed
    /// "appeared" for a screen's worth of scrolling, and every stream tick
    /// dragged the reader back down (Been: can't scroll up while Alma types).
    @State private var follow = true
    /// The jump-to-end button rides on the composer's band, out of reach of
    /// the scroll view's proxy: it asks for the jump through this.
    @State private var toEndTick = 0
    @State private var dragging = false
    /// A finger on the message rail (TurnRail).
    @State private var railHeld = false
    @State private var railGrip = TurnRailGrip()
    /// The rail of the reader's own messages at the right edge: where each
    /// sits, and the one being read.
    @State private var railTracker = TurnRailTracker()
    @State private var railCurrent: Int?
    @State private var railRevealTask: Task<Void, Never>?
    /// The first row the lazy stack holds, fixed once the list has loaded;
    /// older ones wait behind "Load earlier messages". Nil until then: the
    /// newest `historyPage` rows before the tail.
    /// Its index counts from the first row of the first load: rows a page
    /// of earlier messages puts above (`ThreadModel.prependedCount`) move
    /// it down with the row it names.
    @State private var floorMark: (thread: String, index: Int)?
    private var historyFloor: Int? { floorMark?.thread == model.threadId ? floorMark.map { $0.index + model.prependedCount } : nil }
    private func setFloor(_ index: Int) { floorMark = (model.threadId, index - model.prependedCount) }
    /// Where the personal chat's tail starts, fixed once the page has its
    /// rows (see `heldTailStart`).
    @State private var tailMark: (thread: String, index: Int)?
    private var heldTail: Int? { personalChat && tailMark?.thread == model.threadId ? tailMark.map { $0.index + model.prependedCount } : nil }
    private func setTail(_ index: Int) { tailMark = (model.threadId, index - model.prependedCount) }
    /// The row a reply's quote jumped to, lit up for a moment.
    @State private var flashedRow: String?
    /// Impact-frame landing token per jumped-to row (quote, turn rail, search).
    @State private var impactRow: String?
    @State private var impactToken: Int = 0
    /// Information scent: new non-user messages arrived while scrolled away
    /// from the bottom.
    @State private var unseenBelow: Int = 0
    /// The row a cite jumped to, and its passage marked in it for a moment.
    @State private var markedRow: String?
    @State private var citeMark: CiteMark?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// Last seen top edge of the conversation; a reference so per-frame
    /// bookkeeping does not re-render the view.
    @State private var scrollMemo = ScrollMemo()
    /// Keeps the model registered for the page's whole life, not just while
    /// it is visible (see `AppModel.holdThreadModel`).
    @State private var lease = ThreadModelLease()
    @State private var showModelPicker = false
    @State private var rename = RenameDraft()
    @State private var showWorkspace = false
    @State private var showSubagents = false
    /// The threads this chat leads, the lead leading it, its handoffs.
    @State private var lead = LeadModel()
    @State private var leadShown = false
    /// The legion operation this chat commands or fights in, and its battle sheet.
    @State private var legion = LegionModel()
    @State private var legionShown = false
    @State private var handOffShown = false
    @State private var scheduleShown = false
    @State private var workspaceTab: WorkspaceSheet.Tab = DevFlags.workspaceTab
    /// The floating Mac-screen thumbnail was closed for this turn.
    @State private var screenPIPDismissed = false
    /// The Mac's screen filling the phone (the page that may turn with it).
    @State private var showScreenFull = false
    /// The agent opened a page in the Mac's sidebar browser this turn: keep
    /// its thumbnail floating so the user can look at what it did, through
    /// the end of the turn, until they close it or the next turn starts.
    @State private var browserPIPArmed = false
    /// The floating browser thumbnail was closed for this turn.
    @State private var browserPIPDismissed = false
    @State private var lightbox = Lightbox()
    /// After a send, the newest exchange is held at the top of the
    /// reading area (ChatGPT-style) instead of sitting at the bottom: the
    /// tail gets bottom padding worth the rest of the viewport, which
    /// shrinks as the reply grows and is gone once the reply fills the
    /// screen. Off until the reader sends in this view, so an old thread
    /// opens without a gap.
    @State private var holdTail = false
    /// The reply the hold was kept for has finished: the room under a short
    /// one is let go as soon as the reader is at the end, so a finished
    /// conversation never ends in a screen of blank under its last line
    /// (Discord: Been, "對話的最後…必然帶一大截空白屏").
    @State private var holdSpent = false
    /// Whether a follow lands on the sent bubble rather than the end. Only
    /// until the reader moves the page themselves: if the hold leaves room
    /// under the bubble (a keyboard inset the reading area does not count),
    /// a reader who scrolls down into it must stay where they scrolled, not
    /// be yanked back to the bubble by the next stream tick (Been: "每每滑到
    /// 最下就会被往回滑动").
    @State private var pinToBubble = false
    @State private var viewport: CGFloat = 0
    /// The reading area without the keyboard: the tallest one measured.
    /// The hold is capped by this, not by the current viewport, so the
    /// keyboard coming up does not shrink the page under a held exchange —
    /// the content shrank before the keyboard's inset grew, the scroll view
    /// clamped its offset, and the older conversation rolled back in over
    /// the exchange (Been: "点击输入框，背后的对话内容会向上回滚"). With the
    /// keyboard up the hold runs on under it, never into the visible area.
    @State private var readingArea: CGFloat = 0
    /// Width of the chat pane, fed to the principal toolbar item: the
    /// navigation bar proposes an unbounded width to `.principal`, so a
    /// long title otherwise runs under the back / folder buttons.
    @State private var paneWidth: CGFloat = 0
    /// The page's own side insets (an iPhone Duo's rail, a phone held
    /// sideways). The scroll view spans them and the rows are padded by
    /// them here, rather than trusting the scroll view's own safe-area
    /// inset: on the Duo's rail that inset was left from a narrower
    /// moment, and the rows ran under the rail while the composer kept clear
    /// (yetone 2026-11-07: "这里都重叠了").
    @State private var sideInsets = SideInsets()
    struct SideInsets: Equatable { var leading: CGFloat = 0; var trailing: CGFloat = 0 }
    @State private var tailHeight: CGFloat = 0
    @State private var rescueProxy: ScrollViewProxy?
    /// The wave the last send set off, from the composer's top (SendRipple).
    @State private var ripple = SendRipple()
    /// The wake a finger leaves as it slides over the conversation.
    @State private var touchRipples = TouchRipples()
    @State private var composerFrame: CGRect = .zero
    /// Bumped to give the scroll view a fresh identity when a nudge could
    /// not bring a row on screen (see `rescueBlankRows`). Capped.
    @State private var rescueGeneration = 0
    /// DEBUG stand-in for the software keyboard (DevFlags.fakeKeyboard).
    @State private var devKeyboard: CGFloat = 0
    /// A docked keyboard holds up the foot of the window (KeyboardDocked),
    /// the same answer the sidebar's search beside the chat gets.
    @State private var keyboardDocked = false
    /// Whether this visit already asked `ReadMarks` about an unread reply.
    @State private var landingChecked = false
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.personalChat) private var personalChat
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dismiss) private var dismiss
    @Environment(\.chatHeaderInPage) private var chatHeaderInPage
    /// Over Alma's home on a phone the chat's header is the page's own, as
    /// the list's is (ThreadsView.headerInPage): in the bar, iOS 26 moves
    /// the items in a layer of their own, and on a back swipe the back
    /// button, title and circles followed the page half a beat behind
    /// (Discord: Been, "对话页的顶栏也慢半拍").
    private var headerInPage: Bool { chatHeaderInPage && !personalChat }
    /// Beside the back button on a phone: a dot and how many other chats
    /// finished a reply since they were last read (New Replies), so work
    /// done elsewhere shows from inside a chat (Discord: Been). Tapping it
    /// goes back to the list, where they wait on top; with only one, it
    /// opens that chat at its answer instead (Discord: Been).
    private var otherUnseenReplyIDs: [String] {
        guard sizeClass == .compact && !OrientationLock.isDuo else { return [] }
        var seen = Set<String>()
        return (app.needsYouThreads.map(\.id) + app.shownUnseenReplies.map(\.id)).filter {
            $0 != model.threadId && seen.insert($0).inserted
        }
    }
    private var otherUnseenReplies: Int { otherUnseenReplyIDs.count }
    /// The title capsule is a leading bar item on a phone (see the toolbar).
    private var titleOnLeading: Bool { sizeClass == .compact }
    @ViewBuilder private var placedTitle: some View {
        if titleOnLeading {
            // Still a leading item (it travels with the back button), but
            // drawn in the middle of the bar: moved from where its slot
            // starts by what centres it (Discord: Alex, "标题要居中显示").
            titleButton.fixedSize(horizontal: true, vertical: false)
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { titleWidth = $0 }
                // An offset, not padding: the bar gives a leading item no
                // more width than its own, and a wider one is dropped. Read
                // the slot outside the offset, or it moves what it measures.
                .offset(x: titleSlotX > 0 ? max(0, (paneWidth - titleWidth) / 2 - titleSlotX) : 0)
                .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).minX } action: { titleSlotX = $0 }
        } else { titleButton }
    }
    @State private var titleWidth: CGFloat = 0
    @State private var titleSlotX: CGFloat = 0
    @ViewBuilder private var backReplies: some View {
        let ids = otherUnseenReplyIDs
        let n = ids.count
        if n > 0 {
            Button {
                Haptics.selection()
                if n == 1, let only = ids.first {
                    app.markReplySeen(only)
                    app.open(threadId: only)
                } else {
                    app.revealRepliesTick &+= 1
                    dismiss()
                }
            } label: {
                HStack(spacing: 4) {
                    Circle().fill(Theme.accent).frame(width: 7, height: 7)
                    Text(n > 99 ? "99+" : "\(n)")
                        .font(.subheadline.weight(.semibold))
                        .monospacedDigit()
                        .foregroundStyle(Theme.accent)
                }
            }
            .accessibilityLabel(String(localized: "\(n) new replies"))
        }
    }

    private var titleButton: some View {
        // The title alone in its glass capsule, running right to left when
        // it doesn't fit; the model and its effort live in the composer's
        // tools row, as on the desktop (Discord: Alex). Held, the chat's menu.
        TitleCapsule(title: ChatThread.displayTitle(model.title),
                     maxWidth: headerInPage ? inPageTitleRoom
                        : Self.titleRoom(paneWidth: paneWidth, trailing: trailingButtons)
                        - (titleOnLeading && otherUnseenReplies > 0 ? Self.repliesWidth * 2 : 0),
                     marquee: true) {
            EmptyView()
        }
        // Hold for the chat itself.
        .contextMenu { chatMenu(model: true) }
    }

    /// The chat's own actions: held on the title, and in the composer's More.
    @ViewBuilder private func chatMenu(model showsModel: Bool) -> some View {
        Button { rename.begin(model.threadId, title: model.title) } label: { Label("Rename", systemImage: "pencil") }
            .disabled(!app.status.isOnline || model.thread == nil)
        if showsModel {
            Button { showModelPicker = true } label: { Label("Change Model", systemImage: "cpu") }
        }
        Button {
            Haptics.impact(.light)
            Task { await model.dedupeReplies() }
        } label: {
            Label("Remove Duplicate Replies", systemImage: "sparkles.rectangle.stack")
        }
        .disabled(!app.status.isOnline || model.thread == nil || model.isGenerating || model.dedupeNotice == .running)
        if !personalChat {
            // Before the first message, as the Mac composer's project chip.
            if model.messages.isEmpty {
                Picker(selection: projectChoice) {
                    ForEach(projectChoices) { ws in
                        Label(ws.displayName, systemImage: "folder").tag(Optional(ws.id))
                    }
                    Label("No project", systemImage: "tray").tag(String?.none)
                } label: { Label("Project", systemImage: "folder") }
                .pickerStyle(.menu)
                .disabled(!app.status.isOnline)
            }
            Button { scheduleShown = true } label: { Label("Schedule a Send…", systemImage: "clock") }
                .disabled(!app.status.isOnline || model.thread == nil)
            Divider()
            Toggle(isOn: leadMode) {
                Label(String(localized: "lead.mode", defaultValue: "Lead mode"), systemImage: "point.3.connected.trianglepath.dotted")
            }
            .disabled(!app.status.isOnline)
            Button { handOffShown = true } label: {
                Label(String(localized: "lead.handoff.menu", defaultValue: "Hand Off…"), systemImage: "arrowshape.turn.up.right")
            }
            .disabled(!app.status.isOnline || leadContext == nil)
        }
    }

    private var projectChoices: [Workspace] {
        ThreadGrouping.ordered(app.projectWorkspaces, order: app.projectOrder, id: \.id, name: \.displayName)
    }
    private var projectChoice: Binding<String?> {
        Binding(get: {
            let id = model.workspaceId
            return app.projectWorkspaces.contains { $0.id == id } ? id : nil
        }, set: { id in
            Haptics.selection()
            Task { await app.setThreadProject(model.threadId, to: id) }
        })
    }

    /// The chat to the lead endpoints; none for a draft or Alma's own.
    private var leadContext: LeadContext? { personalChat ? nil : LeadContext.alma(model.threadId) }

    /// A lead chat: Lead mode on, or a new lead not yet sent.
    /// The server's word once it has answered; till then the draft's.
    private var isLead: Bool { !personalChat && (lead.links.map { $0.lead?.active == true } ?? model.startsLead) }

    private var leadMode: Binding<Bool> {
        Binding(get: { isLead }, set: { on in
            Haptics.selection()
            model.startsLead = on && leadContext == nil
            if leadContext != nil {
                Task { await lead.setLeadMode(on) }
            }
        })
    }

    /// The header drawn in the page (`headerInPage`): back, the New
    /// Replies count, the title capsule, then the subagents' and the
    /// workspace's circles. The round glass of the list's header.
    private var pageHeader: some View {
        HStack(spacing: 8) {
            headerCircle("Back", action: { dismiss() }) { Image(systemName: "chevron.left") }
            backReplies
            // Never fixed-size: the row's own width bounds the capsule. Sized
            // at its ideal it took `inPageTitleRoom`, which before the pane
            // was measured is a flat 240pt — with two trailing circles wider
            // than a phone. The bar then widened the whole page, centred,
            // the pane measured that wider width and kept the room: the
            // composer and capsules ran off both edges for good (Discord: QC).
            titleButton.layoutPriority(1)
            Spacer(minLength: 0)
            if model.hasSubagentCalls {
                headerCircle("Subagents", action: { showSubagents = true }) { Image(systemName: "person.2") }
            }
            if showsWorkspaceButton {
                headerCircle("Workspace", action: { showWorkspace = true }) {
                    Image(systemName: "folder")
                        .overlay(alignment: .topTrailing) {
                            if model.workspace.hasChanges {
                                Circle().fill(Theme.accent).frame(width: 6, height: 6).offset(x: 3, y: -2)
                            }
                        }
                }
            }
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.top, 2)
        .padding(.bottom, 8)
    }

    private func headerCircle<Glyph: View>(_ label: LocalizedStringKey, action: @escaping () -> Void, @ViewBuilder glyph: () -> Glyph) -> some View {
        Button {
            Haptics.selection()
            action()
        } label: {
            glyph()
                .font(.system(size: 17, weight: .medium))
                .foregroundStyle(Theme.Personal.ink)
                .frame(width: 44, height: 44)
                .personalGlass(Circle())
                .contentShape(Circle())
        }
        .buttonStyle(.pressable)
        .accessibilityLabel(label)
    }

    /// The capsule's room in `pageHeader`: the row less its gutters, the
    /// back circle, the count beside it and each trailing circle, each
    /// with its gap.
    private var inPageTitleRoom: CGFloat {
        guard paneWidth > 0 else { return 240 }
        let circle: CGFloat = 44 + 8
        let used = Theme.Spacing.gutter * 2 + circle + 8 + CGFloat(trailingButtons) * circle
            + (otherUnseenReplies > 0 ? Self.repliesWidth : 0)
        return max(120, paneWidth - used)
    }

    /// The circle buttons on the bar's trailing side: the workspace's, and
    /// the subagents' once the chat has delegated.
    private var trailingButtons: Int { (showsWorkspaceButton ? 1 : 0) + (model.hasSubagentCalls ? 1 : 0) }

    /// How wide the title capsule may be. It sits centred, so it gets twice
    /// the room left on the busier side: the back button on one, the
    /// trailing glass on the other — `trailingSide` with one circle in it,
    /// `trailingCircle` more for each one after (measured on an iPhone 17
    /// Pro Max: two circles' glass is 118pt, 20pt in from the edge). A room
    /// that counted one circle ran the capsule under the second once the
    /// chat had subagents (Been, iPhone 17 Pro Max: "然后就会叠在一起了").
    static func titleRoom(paneWidth: CGFloat, trailing: Int) -> CGFloat {
        guard paneWidth > 0 else { return 240 }
        let side = trailingSide + CGFloat(max(0, trailing - 1)) * trailingCircle
        return max(120, paneWidth - side * 2)
    }
    /// Kept for the back button, or for one trailing circle and the gap.
    static let trailingSide: CGFloat = 88
    /// Each trailing circle after the first, in the shared glass.
    static let trailingCircle: CGFloat = 60
    /// The New Replies dot and count beside the back button, with its gap.
    static let repliesWidth: CGFloat = 48

    /// A message sent here gets its reply read out (Read Alma's replies
    /// aloud), once the turn is over and her last words have landed (VoiceOut).
    private func readSpokenReply() {
        guard VoiceOut.shared.isAwaitingReply(thread: model.threadId) else { return }
        Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(400))
            guard !model.isGenerating else { return }
            VoiceOut.shared.turnEnded(thread: model.threadId, messages: model.messages,
                                      source: app.api.map { MacVoice(backend: $0.backend) })
        }
    }

    /// The rows the stack holds, with a few before them for the walks that
    /// read a row against the one before it (a stamp after a half-hour gap,
    /// a repeated recovery note). `body` runs on every streamed token, and
    /// its walks used to cover the whole conversation held: a personal chat
    /// left open for days holds thousands of agent turns, each regrouping
    /// its tool calls, and typing and scrolling lagged further every day
    /// (X: @123xtv03k). Rows above the stack aren't drawn, so nothing they
    /// say is needed.
    static func walked(_ messages: [ChatMessage], from start: Int) -> [ChatMessage] {
        Array(messages[max(0, min(start, messages.count) - walkContext)...])
    }
    static let walkContext = 8

    /// The personal look's "你拍了拍 Alma" lines, by the message each goes above.
    private func patsPlaced(_ walked: [ChatMessage]) -> PersonalPats.Placed {
        guard personalChat else { return .none }
        return PersonalPats.placed(walked, pats: PersonalPats.shared.dates(model.threadId))
    }

    /// How close to the end still counts as "at the bottom" (points).
    private static let bottomSlack: CGFloat = 48

    private var workspaceId: String? { model.thread?.artifactWorkspace }
    /// Always: the panel's Browser and Screen tabs need no project.
    private var showsWorkspaceButton: Bool { true }

    /// The agent is on the Mac's desktop right now: its newest tool call in
    /// this turn drives the computer (the computer-use tools, or the CLI).
    private var agentOnScreen: Bool {
        guard model.isGenerating, let last = model.messages.last, last.role == .assistant else { return false }
        guard let tool = last.parts.last(where: { $0.isTool }) else { return false }
        if tool.toolName?.hasPrefix("computer-use__") == true { return true }
        if tool.toolName == "Bash", let cmd = tool.input["command"]?.string {
            return cmd.contains("alma cu ") || cmd.contains("alma computer-use ")
        }
        return false
    }

    /// Float the Mac's screen over the chat while the agent works the desktop.
    private var showsScreenPIP: Bool {
        if DevFlags.screenPIP { return true }
        return agentOnScreen && !screenPIPDismissed && !showWorkspace
    }

    /// The agent is in the Mac's sidebar browser right now: its newest tool
    /// call in this turn opens or drives a page there (the Browser tools,
    /// or `alma iab` from the CLI). Chrome Relay (`alma browser`) is the
    /// user's own Chrome and never shows here.
    private var agentInBrowser: Bool {
        guard model.isGenerating, let last = model.messages.last, last.role == .assistant else { return false }
        guard let tool = last.parts.last(where: { $0.isTool }) else { return false }
        if let name = tool.toolName, name.hasPrefix("Browser") { return name != "BrowserClose" }
        if tool.toolName == "Bash", let cmd = tool.input["command"]?.string {
            return cmd.contains("alma iab ") && !cmd.contains("alma iab pip ")
        }
        return false
    }

    /// Float the sidebar browser over the chat once the agent has opened a
    /// page there — and keep it after the turn, so the result can be reviewed.
    private var showsBrowserPIP: Bool {
        if DevFlags.browserPIP { return true }
        return browserPIPArmed && !browserPIPDismissed && !showWorkspace && !showsScreenPIP
    }

    /// The tail is the last user message and everything after it — but never
    /// more than `maxTailRows` rows. The tail is one row of the lazy stack, so
    /// all of it lays out at once, on the main thread, before the first frame.
    /// A long agent run (a goal working through dozens of turns) after one
    /// message, or a thread with no user message at all (where the tail used
    /// to be the whole thread), made that a layout of thousands of parts that
    /// outlasted the launch watchdog: a white screen, then the app was killed,
    /// on every launch that reopened the thread.
    private var tailStart: Int { Self.heldTailStart(model.messages, mark: heldTail) }
    static let maxTailRows = 12
    static func tailStart(_ messages: [ChatMessage]) -> Int {
        let floor = max(0, messages.count - maxTailRows)
        guard let user = messages.lastIndex(where: { $0.role == .user }) else { return floor }
        return max(user, floor)
    }
    /// The personal chat's tail keeps its start across sends: new rows join
    /// it, none leave it. A start that moved to each new bubble took the
    /// rows after the old one out of the plain stack and into the lazy one
    /// in one frame; the lazy stack estimated them at the average of the
    /// rows it had laid out (a few short replies under taller routine
    /// reports: 29005 → 36292pt on the real thread) and drew no row where
    /// the page sat. A blank page until the reader scrolled or the reply
    /// came (yetone 2026-11-06, after f3c7c87c: "我提交消息还是会所有的消息
    /// 都消失，往上滑动一下它才出现"). Other chats hold the new exchange at the
    /// top, which keeps rows drawn there. A mark the list no longer fits (an
    /// edit cut it short, a long run outgrew `maxHeldTailRows`) gives way.
    static let maxHeldTailRows = 36
    static func heldTailStart(_ messages: [ChatMessage], mark: Int?) -> Int {
        let own = tailStart(messages)
        guard let mark, mark <= own, messages.count - mark <= maxHeldTailRows else { return own }
        return mark
    }
    /// A lazy stack still realizes rows to estimate the length of the whole
    /// list before its first frame (pinned to the bottom, it has to place
    /// the end): a conversation of thousands of messages spent the launch
    /// watchdog's 20s in `LazyStack.measureEstimates` and the app was killed
    /// at launch (Phil, 1.68 202611041053, iPhone 16 Pro / iOS 27.0.1).
    /// The stack holds the newest `historyRows`; the reader loads more
    /// a page at a time.
    static let historyPage = 60
    /// Whether a send holds the new exchange at the top of the reading
    /// area. Not in the personal conversation: it reads like a messenger,
    /// where the newest message sits on the composer. There the hold was
    /// sized by the reading area left above the keyboard, so putting the
    /// keyboard away after a send grew it by the keyboard's height and left
    /// that much blank under the newest message, which only a fresh page
    /// (switching away and back) took away.
    static func holdsSentExchange(personal: Bool) -> Bool { !personal }
    /// Where the lazy stack starts. Fixed, not counted back from the tail:
    /// a send moves the tail to the new bubble, and a start that slid with
    /// it dropped rows off the top of the stack and moved the old tail into
    /// it, all in one frame. The stack re-estimated its length by thousands
    /// of points, the pin to the bottom landed where it had realized no row,
    /// and the whole conversation went blank until the reply arrived
    /// (yetone 2026-11-06, personal chat: "每次提交完消息就会全不见了").
    static func historyStart(split: Int, floor: Int?) -> Int {
        guard let floor else { return max(0, split - historyPage) }
        return max(0, min(floor, split))
    }

    /// Where the stack starts again once the reader is back at the end of a
    /// conversation that has outgrown its start; nil: it stays. The start is
    /// fixed while the page is up, so a personal chat left open for days held
    /// every row since it opened, and each streamed token laid out a lazy
    /// stack of thousands of agent turns (X: @123xtv03k). Moved only when
    /// nothing on screen moves with it: the rows it drops are pages above
    /// the reading area, and the tail stays where it is.
    static func rewoundFloor(split: Int, floor: Int?) -> Int? {
        guard let floor, split - floor > rewindAfter else { return nil }
        return max(0, split - historyPage)
    }
    static let rewindAfter = 3 * historyPage

    /// The reader rests at the end: take the stack back to a page before the
    /// tail (see `rewoundFloor`).
    private func rewindHistory(_ proxy: ScrollViewProxy?) {
        guard follow, atBottom, !dragging, !model.isGenerating,
              let start = Self.rewoundFloor(split: tailStart, floor: historyFloor) else { return }
        Log.chat.info("history window \(model.threadId.suffix(8)): \(historyFloor ?? -1)→\(start) of \(model.messages.count)")
        setFloor(start)
        guard let proxy else { return }
        Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(150))
            if follow, !dragging { pin(proxy) }
            try? await Task.sleep(for: .milliseconds(400))
            rescueBlankRows(proxy)
        }
    }

    /// The tail no longer starts at the last user message: the exchange is
    /// already far taller than the reading area, so there is nothing to hold.
    private var tailCapped: Bool {
        let start = tailStart
        return start < model.messages.count && model.messages[start].role != .user
    }
    /// The measured counterpart of the hold below (for the pin and the log
    /// only — it never sizes anything): how much of the reading area the
    /// newest exchange leaves empty under itself.
    private var holdHeight: CGFloat {
        guard holdTail, viewport > 0, !tailCapped else { return 0 }
        // Top padding, the gap to the sentinel, the sentinel, bottom padding.
        return max(0, viewport - tailHeight - 8 - Theme.Spacing.messageGap - 1 - 8)
    }

    /// The pin, on the next main-actor turn and once per turn however
    /// many changes ask for it. Every follow that reacts to a model change
    /// goes through here, never straight from its `onChange`: those run
    /// inside SwiftUI's update, and a send changes the rows, the composer
    /// in its `safeAreaBar` (field cleared, Send turned Stop, the turn's
    /// capsules) and the content margin in that same update. With the
    /// field still first responder, a scrollTo there made iOS 27.0 lay
    /// the bar and its keyboard inset out again from inside the pass, and
    /// it never came back: the message went out, its bubble never drew and
    /// nothing answered (Discord: Ian). With the keyboard down nothing in
    /// the bar was first responder, which is why that send was fine.
    private func pinSoon(_ proxy: ScrollViewProxy, animated: Bool) {
        if animated || Date() < scrollMemo.glideUntil { scrollMemo.pinAnimated = true }
        guard !scrollMemo.pinQueued else { return }
        scrollMemo.pinQueued = true
        Task { @MainActor in
            let animated = scrollMemo.pinAnimated
            scrollMemo.pinQueued = false
            scrollMemo.pinAnimated = false
            guard follow, !dragging else { return }
            withAnimation(animated ? Motion.settle : nil) { pin(proxy) }
        }
    }

    /// A pin that leaves a send's glide gliding (see `ScrollMemo.glideUntil`).
    private func repin(_ proxy: ScrollViewProxy) {
        guard follow, !dragging else { return }
        withAnimation(Date() < scrollMemo.glideUntil ? Motion.settle : nil) { pin(proxy) }
    }

    /// The list's row key of message `id`: what a scroll to it targets
    /// (rows are keyed by send, RowKeys).
    private func rowKey(_ id: String) -> String { RowKeys.key(of: id, in: model.messages) }
    /// The lazy stack's child holding the newest exchange.
    static let tailKey = "chat.tailExchange"

    /// Where a follow lands. While the newest exchange is held at the top
    /// and still fits under the hold, the pin is the last user message's
    /// own top edge — never the bottom sentinel. A bottom pin under a hold
    /// that is even slightly too tall (a viewport measured with an inset
    /// the phone does not have, a tail measured before it laid out) scrolls
    /// the whole exchange out of view above the reading area, and a blank
    /// page after a send is the one thing this layout must never produce.
    /// Once the reply outgrows the hold the two pins coincide, and the end
    /// is the one that keeps following.
    /// A reader who has moved the page since the send has picked a place;
    /// from then on a follow keeps the end they scrolled to.
    /// Lets the hold go once its reply has finished and the reader is at
    /// the end: the page closes up under the last line, which comes to
    /// rest on the composer. On the next main-actor turn, never from
    /// inside the update that asked (see `pinSoon`).
    private func releaseHoldSoon(_ proxy: ScrollViewProxy) {
        Task { @MainActor in
            guard holdSpent, holdTail, follow, !dragging, !model.isGenerating else { return }
            holdSpent = false
            pinToBubble = false
            withAnimation(Motion.settle) {
                holdTail = false
                proxy.scrollTo("bottom", anchor: .bottom)
            }
        }
    }

    private func pin(_ proxy: ScrollViewProxy) {
        if holdTail, pinToBubble, holdHeight > 0, let id = model.messages.last(where: { $0.role == .user })?.id {
            proxy.scrollTo(rowKey(id), anchor: .top)
        } else {
            proxy.scrollTo("bottom", anchor: .bottom)
        }
    }

    /// The page changed width (an iPhone Duo folding or unfolding, the
    /// list beside it shown or hidden). Every row re-wraps, and a long
    /// lazy conversation re-estimates the rows it has not laid out: left
    /// alone its offset jumped to the top and the follow then flew the
    /// page down through the whole conversation to the end. A reader at
    /// the end stays at the end; one reading further up keeps the row
    /// that was at the top. The move is the resize's, not the reader's
    /// pull, so it never drops the follow — nor turns it on: the target is
    /// decided once, from the place the reader had at rest before the fold
    /// (see `ResizeAnchor`), and a frame that passes near the end while
    /// the rows re-measure no longer hands the page to the follow.
    private func keepPlace(_ proxy: ScrollViewProxy) {
        let now = Date()
        let startInteraction = scrollMemo.interactionGen
        scrollMemo.resizedUntil = now.addingTimeInterval(ResizeAnchor.settle)
        scrollMemo.widthRound += 1
        let round = scrollMemo.widthRound
        let order = Dictionary(model.messages.enumerated().map { ($1.id, $0) }, uniquingKeysWith: { a, _ in a })
        let target = scrollMemo.anchor.beginWidthChange(following: follow, now: now) { order[$0] }
        Log.view.info("width change \(model.threadId.suffix(8)) target=\(String(describing: target)) follow=\(follow)")
        func settle() {
            guard round == scrollMemo.widthRound, !dragging, scrollMemo.interactionGen == startInteraction else { return }
            switch target {
            case .row(let id): proxy.scrollTo(rowKey(id), anchor: .top)
            case .end:
                guard follow else { return }
                pin(proxy)
            case .none: break
            }
        }
        var t = Transaction()
        t.disablesAnimations = true
        // Not synchronously: this runs from a geometry callback, inside the
        // layout pass, and a scrollTo there hangs iOS 27.0 (see the
        // viewport re-pin). The first settle is the next main-actor turn.
        Task { @MainActor in
            withTransaction(t) { settle() }
            // Again as the rows re-measure at the new width.
            for delay in [30, 90, 180, 300, 400] {
                try? await Task.sleep(for: .milliseconds(delay))
                withTransaction(t) { settle() }
            }
        }
    }

    /// The marker `AssistantRow` puts where a reply's answer begins (the
    /// first text after its last thinking or tool row).
    static func answerAnchor(_ messageId: String) -> String { "answer-\(messageId)" }

    /// Re-runs the landing once the page has a loaded conversation.
    /// And once each fetch lands: a notification's landing waits for one
    /// requested after the tap.
    private var landingKey: String {
        "\(app.landOnAnswerThreadId == model.threadId)-\(model.loaded)-\(model.messages.isEmpty)-\(model.freshAt?.timeIntervalSince1970 ?? 0)"
    }

    /// A tapped notification, or a reply this phone has not shown yet: the
    /// reader came for the reply, so the page opens at the start of its
    /// answer, with the thinking and tool rows above it, not at the end of
    /// a long answer (Been). A reply still being written keeps the end, and
    /// so does one that is all tool rows (it has no answer marker).
    private func landOnAnswer(_ proxy: ScrollViewProxy) {
        guard !model.isGenerating,
              !dragging,
              let last = model.messages.last, last.role == .assistant else { return }
        let startInteraction = scrollMemo.interactionGen
        Log.view.info("landing on answer \(model.threadId.suffix(8)) message=\(last.id.suffix(8))")
        pinToBubble = false
        follow = false
        proxy.scrollTo(Self.answerAnchor(last.id), anchor: .top)
        // Again once the rows above have re-measured.
        Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(250))
            guard !dragging, scrollMemo.interactionGen == startInteraction else { return }
            proxy.scrollTo(Self.answerAnchor(last.id), anchor: .top)
            // The page sat at its end when the first scroll was asked for,
            // and the geometry pass that saw it there handed the pin back.
            follow = false
            try? await Task.sleep(for: .milliseconds(300))
            logLayout("landed")
            guard !dragging, scrollMemo.interactionGen == startInteraction, model.messages.last?.id == last.id else { return }
            // The answer's start must be on screen now. On a phone the page
            // came to rest where the lazy stack had realized no row: all
            // blank but the composer, until the reader unfolded the tool
            // rows above (Been, a reply after 19 tool calls). No page rests
            // like that: back to the end, where the page always lays out.
            let y = AnswerProbe.minY[last.id]
            guard !Self.answerOnScreen(y, viewport: viewport) else { return }
            Log.view.error("landing left the answer off screen \(model.threadId.suffix(8)) y=\(y.map { Int($0) } ?? -1) viewport=\(Int(viewport)); back to the end")
            follow = true
            proxy.scrollTo("bottom", anchor: .bottom)
            try? await Task.sleep(for: .milliseconds(400))
            rescueBlankRows(proxy)
        }
    }

    /// Whether an answer marker last laid out inside the reading area.
    static func answerOnScreen(_ y: CGFloat?, viewport: CGFloat) -> Bool {
        guard let y, viewport > 0 else { return viewport <= 0 }
        return y > -40 && y < viewport
    }

    /// One line of layout truth for the connection log, so a "no
    /// messages" report from a phone carries the numbers that decide
    /// whether anything was on screen.
    private func logLayout(_ why: String) {
        Log.view.info("\(why) \(model.threadId.suffix(8)) messages=\(model.messages.count) loaded=\(model.loaded) generating=\(model.isGenerating) viewport=\(Int(viewport)) insets=\(Int(scrollMemo.insetTop))/\(Int(scrollMemo.insetBottom)) content=\(Int(scrollMemo.minY))…\(Int(scrollMemo.maxY)) tail=\(Int(tailHeight)) hold=\(Int(holdHeight)) holdTail=\(holdTail) follow=\(follow) atBottom=\(atBottom)")
    }

    /// The page moved or resized with no finger on it, no scroll running,
    /// nothing streaming and no keyboard resize under way: exactly what a
    /// reader sees as "I touched it and the text flew" (Been, iOS 27, a
    /// last reply full of quotes). The simulator never does it, so the
    /// phone's connection log has to carry the numbers.
    private func noteUnrequested(_ what: @autoclosure () -> String) {
        guard model.loaded, !model.isGenerating, !dragging, !scrollMemo.scrolling,
              Date() >= scrollMemo.resizedUntil, Date() >= scrollMemo.quietSince,
              scrollMemo.jumpLogs < 30 else { return }
        scrollMemo.jumpLogs += 1
        let what = what()
        Log.view.error("unrequested move \(what) \(model.threadId.suffix(8)) viewport=\(Int(viewport)) tail=\(Int(tailHeight)) follow=\(follow) atBottom=\(atBottom) holdTail=\(holdTail)")
    }

    /// Messages in the model but no row on screen is the one state this
    /// page must never rest in. Should the conversation ever sit above the
    /// reading area again (a pin that overshot, a layout pass that did not
    /// run), say so in the log and scroll to the end marker, which lives
    /// outside the lazy stack and so always resolves; failing that, rebuild.
    private func rescueBlankRows(_ proxy: ScrollViewProxy?) {
        guard !model.messages.isEmpty, !dragging, !scrollMemo.scrolling,
              scrollMemo.onScreen, scenePhase == .active,
              rowsOffScreen else { return }
        Log.view.error("rows not on screen \(model.threadId.suffix(8)) messages=\(model.messages.count) shown=\(scrollMemo.shown.count) targets=\(scrollMemo.visibleTargets.count) follow=\(follow) content=\(Int(scrollMemo.minY))…\(Int(scrollMemo.maxY)) viewport=\(Int(viewport)); nudging")
        rescueProxy = proxy ?? rescueProxy
        // Never yank a scrolled-up reader back to the bottom (Discord: jujuxia).
        // While following, nudge to the end marker; while reading history, nudge
        // the scroll view 1pt in place so the lazy stack realizes rows where the
        // reader actually is.
        if follow {
            rescueProxy?.scrollTo("bottom", anchor: .bottom)
        } else {
            scrollMemo.nudgeScrollView()
        }
        Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(150))
            // A bottom pin can be a no-op when UIKit believes the offset is
            // already at the end; a 1pt offset bounce wakes an unrealized lazy stack.
            if !model.messages.isEmpty, rowsOffScreen {
                scrollMemo.nudgeScrollView()
            }
            try? await Task.sleep(for: .milliseconds(200))
            logLayout("after nudge")
            // The nudge did not bring a row on screen. A lazy stack whose
            // rows all sit outside the visible region realizes none of
            // them and never re-measures, so no scroll can reach them
            // (1.28, iOS 27: threads opening blank after the newest
            // exchange moved into the lazy stack). Only a fresh scroll
            // view lays the page out again.
            // At most one rebuild every 5s, and stop after 3 fruitless rebuilds.
            guard !model.messages.isEmpty, !dragging, !scrollMemo.scrolling,
                  scrollMemo.onScreen, scenePhase == .active,
                  rowsOffScreen, scrollMemo.fruitlessRebuilds < 3 else { return }
            guard Date().timeIntervalSince(scrollMemo.rebuiltAt) > 5 else {
                // Too soon after the last rebuild: look again once it may.
                checkBlankSoon("rebuild retry", after: 3000)
                return
            }
            let restoreId: String? = follow ? nil : {
                let order = Dictionary(model.messages.enumerated().map { ($1.id, $0) }, uniquingKeysWith: { a, _ in a })
                return scrollMemo.anchor.lastTopRow { order[$0] }
            }()
            scrollMemo.rebuiltAt = Date()
            scrollMemo.fruitlessRebuilds += 1
            let nextGen = rescueGeneration &+ 1
            scrollMemo.resetShown(generation: nextGen)
            rescueGeneration = nextGen
            Log.view.error("rows still off screen \(model.threadId.suffix(8)); rebuilding the page (\(rescueGeneration)) restore=\(restoreId?.suffix(8) ?? "end")")
            if let restoreId {
                try? await Task.sleep(for: .milliseconds(80))
                guard !follow, !dragging else { return }
                var t = Transaction()
                t.disablesAnimations = true
                withTransaction(t) { rescueProxy?.scrollTo(rowKey(restoreId), anchor: .top) }
            }
            try? await Task.sleep(for: .milliseconds(500))
            logLayout("after rebuild")
            rescueBlankRows(nil)
        }
    }

    /// The page may have gone blank while the reader sat on it: the last row
    /// left the screen, a scroll came to rest, the keyboard resized the
    /// page, or the app came back. Looked at once things have settled;
    /// never under a finger or a running scroll, which realize rows of
    /// their own.
    private func checkBlankSoon(_ why: String, after ms: Int = 350) {
        scrollMemo.blankCheck?.cancel()
        scrollMemo.blankCheck = Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(ms))
            // Only the page in sight: one with a page pushed over it lost
            // its rows to `onDisappear`, not to a layout gone wrong, and a
            // rescue there would take the reader's place away for Back.
            guard !Task.isCancelled, !dragging, !scrollMemo.scrolling,
                  scrollMemo.onScreen, scenePhase == .active,
                  !model.messages.isEmpty, rowsOffScreen else { return }
            Log.view.error("page went blank (\(why)) \(model.threadId.suffix(8))")
            rescueBlankRows(nil)
        }
    }

    /// A row's report that it is on screen or no longer: the last one
    /// leaving asks whether the page is blank. Keyed by `r.id` (`sendKey`)
    /// and tagged by scroll-view generation so optimistic→server swaps and
    /// stale teardown callbacks never corrupt `shown`.
    private func rowShown(_ key: String, _ on: Bool, generation: Int) {
        if scrollMemo.row(key, shown: on, generation: generation), !scrollMemo.anyRowShown {
            checkBlankSoon("no row shown")
        }
    }

    /// The conversation's frame says no row can be visible: it is too short
    /// to hold one, ends above the reading area, or starts below it. Or,
    /// on iOS 18+, neither `onRowShown` nor `onVisibleRows` reports a row on screen.
    private var rowsOffScreen: Bool {
        let height = scrollMemo.maxY - scrollMemo.minY
        if height < 40 || scrollMemo.maxY < 0 || (viewport > 0 && scrollMemo.minY > viewport) { return true }
        if #available(iOS 18, *), viewport > 0, !scrollMemo.anyRowShown { return true }
        return false
    }

    /// Where `bottomBand` puts the composer: in a `safeAreaBar` on iOS
    /// 26.1+, which only takes touches inside its own frame.
    private static var composerInBar: Bool {
        if #available(iOS 26.1, *) { return true }
        return false
    }

    /// Space under the composer's field. Over the home indicator it rests
    /// on the safe area itself, as Messages' field does, rather than 8pt
    /// above it; on the keyboard, or a screen with no indicator, it keeps
    /// its 8pt. Beside a sidebar (regular width) it ends on the sidebar's
    /// search field's line instead (BottomLine), sunk into the band as
    /// that field is: an iPad's bar ends 16pt off the screen's edge in
    /// both columns. Always from the window's inset, never a measured one.
    ///
    /// Whether the keyboard is up comes from the window's keyboard guide
    /// (KeyboardDocked), as the sidebar's search beside it asks: with a
    /// third-party keyboard on an iPad the two once disagreed and stood
    /// 12pt apart. Never from the chat's measured inset: that fed back
    /// (on iOS 27.0, as the keyboard went down the inset passed 50, the
    /// gap went 8 → 0, the band got 8pt shorter, the keyboard's overlap
    /// 8pt longer, the inset back over 50 — and with Back or Send holding
    /// the keyboard part way down, SwiftUI laid the page out for ever;
    /// Discord: Ian). The guide's window knows nothing of the page.
    private var composerBottomGap: CGFloat {
        let keyboard = DevFlags.keyboardInset > 0 || devKeyboard > 0 || keyboardDocked
        let home = Self.windowBottomInset
        let rest = sizeClass == .regular ? BottomLine.gap(homeInset: home, keyboard: false) : 0
        return !keyboard && home > 0 && home < 50 ? rest : 8
    }

    /// The key window's bottom safe area: the home indicator, never the keyboard.
    private static var windowBottomInset: CGFloat { BottomLine.homeInset }

    /// Back to the end of the conversation, floating just above the composer.
    /// In a bar (iOS 26.1+) it floats over the page instead: offset above
    /// the bar it drew but never got the tap, which went to the rows under
    /// it. Before 26.1 it rides on the band, whose fade would otherwise be
    /// drawn over it.
    @ViewBuilder
    private func toEndButton(inBand: Bool) -> some View {
        if inBand != Self.composerInBar {
            HStack(spacing: 8) {
                if showsHideKeyboard {
                    Button {
                        Haptics.selection()
                        hideKeyboard()
                    } label: {
                        Image(systemName: "keyboard.chevron.compact.down")
                            .font(.footnote.weight(.semibold))
                            .foregroundStyle(Theme.Text.primary)
                            .frame(width: 36, height: 36)
                            .floatingChrome(Circle(), interactive: false)
                            .contentShape(Circle())
                    }
                    .buttonStyle(.pressable)
                    .transition(.scale(scale: 0.9, anchor: .bottom).combined(with: .opacity))
                    .accessibilityLabel("Hide Keyboard")
                    .accessibilityIdentifier("chatHideKeyboard")
                }
                if !follow {
                    let showCount = !model.isGenerating && unseenBelow > 0
                    let labelText = model.isGenerating ? "Follow live reply" : showCount ? "Jump to \(unseenBelow) new" : "Scroll to bottom"
                    Button {
                        Haptics.selection()
                        pinToBubble = false
                        unseenBelow = 0
                        scrollMemo.userInteracted = false
                        withAnimation(Motion.snappy) { follow = true }
                        toEndTick &+= 1
                    } label: {
                        toEndButtonLabel(showCount: showCount)
                    }
                    .buttonStyle(.pressable)
                    .transition(.scale(scale: 0.6).combined(with: .opacity))
                    .accessibilityLabel(labelText)
                }
            }
            .animation(Motion.snappy, value: showsHideKeyboard)
            .padding(.trailing, 16)
            // Its bottom 8pt above the band's top.
            .padding(.bottom, inBand ? 0 : 8)
            .offset(y: inBand ? -(36 + 8) : 0)
        }
    }

    /// An iPhone's keyboard has no key that puts it away, and a new chat
    /// (which opens with it up) has no conversation to tap or drag to let it
    /// go: a button over the composer's corner does, while the field is
    /// being typed in. Not with a hardware keyboard (nothing on screen to
    /// put away), nor over an iPad's docked keyboard, which has its own key.
    private var showsHideKeyboard: Bool {
        guard model.composerFocused, GCKeyboard.coalesced == nil else { return false }
        return UIDevice.current.userInterfaceIdiom != .pad || !keyboardDocked
    }

    @ViewBuilder
    private func toEndButtonLabel(showCount: Bool) -> some View {
        let widened = showCount || model.isGenerating
        HStack(spacing: 5) {
            if model.isGenerating {
                BreathingDot(color: Theme.Text.primary.opacity(0.65), size: 6, breathing: !reduceMotion)
            }
            Image(systemName: "arrow.down")
                .font(.footnote.weight(.semibold))
            if showCount {
                Text("\(unseenBelow)")
                    .font(.caption.weight(.semibold).monospacedDigit())
            }
        }
        .foregroundStyle(Theme.Text.primary)
        .padding(.horizontal, widened ? 12 : 0)
        .frame(minWidth: 36, minHeight: 36)
        .floatingChrome(Capsule(), interactive: false)
        .contentShape(Capsule())
    }

    /// The running turn's capsules (how long it has worked, the subagents
    /// still out), on the scroll-to-end button's line at the other end
    /// (see toEndButton for the two homes).
    @ViewBuilder
    private func statusRow(inBand: Bool) -> some View {
        if !personalChat, inBand != Self.composerInBar {
            TurnStatusCapsules(model: model) { showSubagents = true }
                .padding(.leading, 16)
                .padding(.bottom, inBand ? 0 : 8)
                .offset(y: inBand ? -(36 + 8) : 0)
        }
    }

    var body: some View {
        chatBody
            .modifier(UnseenBelowModifier(
                follow: follow,
                count: model.messages.count,
                loaded: model.loaded,
                lastIsUser: model.messages.last?.role == .user,
                unseenBelow: $unseenBelow
            ))
    }

    @ViewBuilder
    private var chatScrollLayer: some View {
        // Found once per render: both halves below need it, and each lookup
        // walks the whole conversation.
        let split = tailStart
        let capped = split < model.messages.count && model.messages[split].role != .user
        let historyStart = Self.historyStart(split: split, floor: historyFloor)
        // Also once per render, never per row (each is a walk or a lookup
        // over the whole conversation).
        let walked = Self.walked(model.messages, from: historyStart)
        // The messages that open with a time stamp, handed to every row: as
        // a property read inside each row it was rebuilt per row.
        let stamps = personalChat ? PersonalStamp.stamped(walked) : []
        let pats = patsPlaced(walked)
        let lastId = model.messages.last?.id
        // Rows are keyed by send, not by id (postmortem/364): the server's
        // row taking the sent bubble's place is the same row.
        let rows = RowKeys.keyed(model.messages)
        let scrollGen = rescueGeneration
        // The personal conversation shows no tool calls or thinking, so it
        // has no fold-all button: one there folded what couldn't be seen and
        // read as broken (Discord: tangcuyu).
        let folds = personalChat ? [:] : TurnFold.turns(walked, generating: model.isGenerating)
        let recoveryRepeats = RecoveryMessage.repeats(walked)
        let compactions = CompactionInline.place(walked)
        let steerStates = SteeringDeliveryState.states(in: model.messages, generating: model.isGenerating)
        // A long thread is held a page at a time: the rail marks every
        // message sent on its path (ThreadModel.fetchTurns), not only those.
        let loadedMarks = personalChat ? [] : model.messages.filter { $0.role == .user && !$0.id.isEmpty }.map { TurnRailMark(id: $0.id, text: $0.plainText) }
        let firstLoadedUserId = loadedMarks.first?.id
        let marks = personalChat ? [] : TurnRailMark.merged(
            loadedMarks,
            all: model.earlierCount > 0 ? model.allTurns : nil)
        let marksKey = TurnRailMarksKey(marks)
        ZStack(alignment: .bottom) {
            ScrollViewReader { proxy in
                ScrollView {
                    // PM-269 (iOS 27 blank threads): nothing in here may size
                    // itself from a measurement of this scroll view. The old
                    // floor (`minHeight: viewport - 16`) and hold
                    // (`padding(.bottom, viewport - tail - …)`) both fed a
                    // @State measured by onGeometryChange back into layout;
                    // on iOS 27 that second pass never ran, the floor stayed
                    // at the first (pre-bars, ~150pt taller) measurement,
                    // the bottom anchor pushed the whole short conversation
                    // above the top edge, and a lazy stack that is off screen
                    // realizes no row at all — a blank page that only a
                    // fresh view could cure. Both are container-relative
                    // frames now (the scroll view's own length, resolved in
                    // the same layout pass). With nothing sized from a
                    // measurement, the bottom anchor keeps the end, and so
                    // the newest exchange, in the reading area.
                    ZStack(alignment: .top) {
                        // A conversation shorter than the reading area starts
                        // at the top like any page, instead of being pushed
                        // down against the composer by the bottom anchor.
                        Color.clear.containerRelativeFrame(.vertical) { length, _ in max(0, length - 16) }
                        // One lazy stack places every row, the newest exchange
                        // included. The exchange used to be a plain stack
                        // after the lazy one, placed at the height the lazy
                        // stack reported; on iOS 27 that height lags where
                        // its rows actually draw (the keyboard resizing the
                        // page, rows re-measuring), and the newest reply was
                        // drawn over the one before it (Been, 1.26: "再次出现
                        // 重叠"). Rows of one stack cannot overlap each other.
                        // The end marker alone stays outside the lazy stack
                        // (1.28 had it inside, and some threads opened blank
                        // on iOS 27): a pin to it resolves even when the stack
                        // has realized no row, and a 1pt clear marker cannot
                        // overlap anything.
                        VStack(alignment: .leading, spacing: 0) {
                            LazyVStack(alignment: .leading, spacing: Theme.Spacing.messageGap) {
                                if historyStart > 0 || model.earlierCount > 0 {
                                    Button {
                                        guard historyStart < model.messages.count else { return }
                                        let first = model.messages[historyStart].id
                                        if historyStart > 0 {
                                            setFloor(max(0, historyStart - Self.historyPage))
                                            // Keep the reader on the row that was on top.
                                            DispatchQueue.main.async { proxy.scrollTo(rowKey(first), anchor: .top) }
                                            return
                                        }
                                        // Every held row is showing: the Mac has the
                                        // earlier ones (a long thread opens with its
                                        // last page).
                                        Task {
                                            let added = await model.loadEarlier()
                                            guard added > 0 else { return }
                                            setFloor(max(0, added - Self.historyPage))
                                            DispatchQueue.main.async { proxy.scrollTo(rowKey(first), anchor: .top) }
                                        }
                                    } label: {
                                        if model.loadingEarlier {
                                            ProgressView().controlSize(.small)
                                        } else {
                                            Text("Load earlier messages").font(.footnote)
                                        }
                                    }
                                    .disabled(model.loadingEarlier)
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 6)
                                }
                                ForEach(rows[historyStart..<split]) { r in
                                    let m = r.message
                                    MessageRow(message: m, isLast: false, generating: model.isGenerating, stamped: stamps.contains(m.id), pats: pats.lines(above: m.id), turnFold: folds[m.id] ?? [], recoveryRepeat: recoveryRepeats.contains(m.id), compaction: compactions.byReply[m.id], compactionInlined: compactions.inlined.contains(m.id), steerState: steerStates[m.id])
                                        .equatable()
                                        .sendRippleRow()
                                        .environment(\.citeMark, markedRow == m.id ? citeMark : nil)
                                        .background { ReplyFlash(on: flashedRow == m.id, impactToken: impactRow == m.id ? impactToken : 0) }
                                        .id(r.id)
                                        .turnRailProbe(m.role == .user ? m.id : nil, in: "chatScroll") { railReport($0, $1, marks, firstLoadedUserId: firstLoadedUserId) }
                                        .onRowShown { rowShown(r.id, $0, generation: scrollGen) }
                                        .onDisappear { rowShown(r.id, false, generation: scrollGen) }
                                }
                                ZStack(alignment: .top) {
                                    // The hold: while the newest exchange is
                                    // pinned to the top, it is at least the
                                    // reading area tall (top padding, the gap to
                                    // the sentinel, the sentinel, bottom padding).
                                    // Never taller than the measured reading area
                                    // without the keyboard (`readingArea`): a
                                    // container length that still counts an inset
                                    // leaves blank room under the reply. The
                                    // measurement only caps — if it lags, the
                                    // container length alone sizes it.
                                    Color.clear.containerRelativeFrame(.vertical) { length, _ in
                                        let area = min(length + DevFlags.holdExtra, readingArea > 0 ? readingArea : .infinity)
                                        return holdTail && !capped ? max(0, area - 8 - Theme.Spacing.messageGap - 1 - 8) : 0
                                    }
                                    VStack(alignment: .leading, spacing: Theme.Spacing.messageGap) {
                                        ForEach(rows.suffix(from: min(split, rows.count))) { r in
                                            let m = r.message
                                            MessageRow(message: m, isLast: m.id == lastId, generating: model.isGenerating, stamped: stamps.contains(m.id), pats: pats.lines(above: m.id), turnFold: folds[m.id] ?? [], recoveryRepeat: recoveryRepeats.contains(m.id), compaction: compactions.byReply[m.id], compactionInlined: compactions.inlined.contains(m.id), steerState: steerStates[m.id])
                                                .equatable()
                                                .sendRippleRow()
                                                .environment(\.citeMark, markedRow == m.id ? citeMark : nil)
                                                .background { ReplyFlash(on: flashedRow == m.id, impactToken: impactRow == m.id ? impactToken : 0) }
                                                .id(r.id)
                                                .turnRailProbe(m.role == .user ? m.id : nil, in: "chatScroll") { railReport($0, $1, marks, firstLoadedUserId: firstLoadedUserId) }
                                                // Not targets of the lazy stack (they share
                                                // one child of it), so each says when it is
                                                // on screen: a width change keeps a reader
                                                // in the newest exchange where they were.
                                                .onRowVisibility { scrollMemo.anchor.tailRow(m.id, visible: $0, now: Date()) }
                                                .onDisappear { scrollMemo.anchor.tailRow(m.id, visible: false, now: Date()) }
                                                .onRowShown { rowShown(r.id, $0, generation: scrollGen) }
                                                .onDisappear { rowShown(r.id, false, generation: scrollGen) }
                                        }
                                        // A pat with no message after it yet.
                                        PersonalPatLines(count: pats.tail.count)
                                        // The personal chat murmurs by her badge instead.
                                        if !personalChat, model.isGenerating, model.retryStatus != nil || model.messages.last?.role != .assistant || model.messages.last?.isPostedWhole == true {
                                            ThinkingIndicator(retry: model.retryStatus).padding(.horizontal, Theme.Spacing.gutter)
                                        }
                                        if let err = model.lastError {
                                            // A message that never left: change it or drop it, not only resend.
                                            let unsent = model.unsentId != nil
                                            ErrorRow(text: err,
                                                     edit: unsent ? { model.editUnsent() } : nil,
                                                     delete: unsent ? { model.discardUnsent() } : nil) { Task { await model.retryLast() } }
                                        }
                                        if model.stoppedUnprocessedSteerCount > 0 && !model.isGenerating {
                                            StoppedSteersRow(
                                                count: model.stoppedUnprocessedSteerCount,
                                                send: { Task { await model.regenerateFromEnd() } },
                                                dismiss: { model.dismissStoppedSteerNotice() }
                                            )
                                        }
                                    }
                                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { h in
                                        // The newest exchange changing height at
                                        // rest, with nothing streaming, is the
                                        // layout disagreeing with itself; say so.
                                        if abs(h - tailHeight) > 4, tailHeight > 0 { noteUnrequested("tail \(Int(tailHeight))→\(Int(h))") }
                                        tailHeight = h
                                    }
                                }
                                // A jump's way into the newest exchange: its rows'
                                // ids only resolve once this child is laid out.
                                .id(Self.tailKey)
                            }
                            .scrollTargetLayout()
                        Color.clear.frame(height: 1).id("bottom")
                            .background { TouchRippleProbe() }
                            .background {
                                ScrollViewFinder {
                                    railGrip.attach($0)
                                    scrollMemo.scrollView = $0
                                }
                            }
                        }
                        // Where the conversation sits in the reading area —
                        // exact, on every scroll and every growth.
                        .onGeometryChange(for: CGRect.self) { $0.frame(in: .named("chatScroll")) } action: { frame in
                            let near = frame.maxY - viewport <= Self.bottomSlack
                            // The top edge moving DOWN while the end is out of
                            // reach can only be the reader pulling toward older
                            // content: growth extends the bottom, a pin to the
                            // bottom moves the top up, and a shrink that keeps
                            // the bottom anchored keeps `near`. This catches a
                            // scroll the drag gesture below did not see.
                            // Not while the reading area is being resized (the
                            // keyboard): the page moves then without the reader,
                            // and taking that for a pull dropped the pin.
                            let farAboveEnd = viewport > 0 && frame.maxY - viewport > Self.bottomSlack * 3
                            let pulledUp = frame.minY > scrollMemo.minY + 1 && (Date() >= scrollMemo.resizedUntil || farAboveEnd)
                            // A flick that lands on the end overshoots and bounces
                            // back: the top edge rises while ticks grow the tail
                            // past the slack before the pin catches up. Only while
                            // streaming and still close to the end is that settling;
                            // pulling well above the end or while idle always drops follow.
                            let settling = model.isGenerating && (scrollMemo.near || scrollMemo.overscrolled) && !farAboveEnd
                            if abs(frame.maxY - scrollMemo.maxY) > 24 || abs(frame.height - (scrollMemo.maxY - scrollMemo.minY)) > 24 {
                                noteUnrequested("content \(Int(scrollMemo.minY))…\(Int(scrollMemo.maxY)) → \(Int(frame.minY))…\(Int(frame.maxY))")
                            }
                            scrollMemo.minY = frame.minY
                            scrollMemo.maxY = frame.maxY
                            scrollMemo.near = near
                            scrollMemo.overscrolled = frame.maxY < viewport - 0.5
                            let atVeryEnd = viewport > 0 && frame.maxY - viewport <= 4
                            if near != atBottom { withAnimation(Motion.snappy) { atBottom = near } }
                            if !near, pulledUp, !settling, follow {
                                if pinToBubble { pinToBubble = false }
                                scrollMemo.noteUserInteraction()
                                withAnimation(Motion.snappy) { follow = false }
                            }
                            // Only resume follow automatically when at rest at the very end
                            // (never while decelerating or merely inside bottomSlack; Discord: jujuxia).
                            if atVeryEnd, !dragging, !scrollMemo.scrolling, !follow, scrollMemo.anchor.mayEngageFollow(Date()) {
                                withAnimation(Motion.snappy) { follow = true }
                            }
                        }
                    }
                    .padding(.top, 8)
                    .padding(.bottom, 8)
                    .readableColumn()
                    .padding(.leading, sideInsets.leading)
                    .padding(.trailing, sideInsets.trailing)
                }
                .ignoresSafeArea(.container, edges: .horizontal)
                .onGeometryChange(for: SideInsets.self) { SideInsets(leading: $0.safeAreaInsets.leading, trailing: $0.safeAreaInsets.trailing) } action: { sideInsets = $0 }
                // No fade under the composer: rows run under its glass the
                // way they do in Messages, instead of a blurred band that
                // took the last lines of the conversation.
                .chatScrollEdges(bottom: false)
                .trackpadScrollable()
                .background(Theme.Personal.page.ignoresSafeArea())
                .overlay {
                    // Empty states sit in the middle of the reading area, not
                    // at the top of an empty scroll view.
                    Group {
                    if model.messages.isEmpty {
                        if !model.loaded {
                            if let err = model.loadError {
                                ContentUnavailableView {
                                    Label("Couldn't load", systemImage: "exclamationmark.triangle")
                                } description: {
                                    Text(err)
                                } actions: {
                                    Button("Try Again") { app.resume(); model.load() }
                                        .buttonStyle(.bordered)
                                }
                            } else {
                                LoadingHint(status: app.status)
                            }
                        } else {
                            EmptyThreadHint()
                        }
                    }
                    }
                    // No sideInsets padding here: an overlay's content still
                    // sees the page's safe area even though the scroll view
                    // ignores it, so padding by the rail again put the empty
                    // state a rail-width/2 left of the reading area's centre.
                }
                .turnRail(marks, current: railCurrent, grip: railGrip, hold: { railHeld = $0 }) { id in
                    railRevealTask?.cancel()
                    railRevealTask = nil
                    if model.isListed(id) {
                        model.jump(to: id, top: true)
                    } else {
                        // Not held yet: earlier pages are read until it is.
                        railRevealTask = Task { await model.reveal(id, pages: 100, top: true) }
                    }
                }
                .task(id: personalChat || model.earlierCount == 0 ? "" : (model.messages.last(where: { $0.role == .user })?.id ?? "-")) {
                    if !personalChat { await model.fetchTurns() }
                }
                .modifier(TurnRailSync(marksKey: marksKey, atBottom: atBottom, viewport: viewport) {
                    syncRailCurrent(marks, firstLoadedUserId: firstLoadedUserId)
                } onLeave: {
                    railRevealTask?.cancel()
                    railRevealTask = nil
                })
                // A sent message's wave runs up through the rows from the composer.
                .sendRippleHost(ripple)
                // A finger sliding over it leaves a wake through the rows.
                .touchRippleHost(touchRipples)
                .devRippleTimer { ripple = SendRipple(id: ripple.id &+ 1, origin: CGPoint(x: composerFrame.midX, y: composerFrame.minY)) }
                .coordinateSpace(.named("chatScroll"))
                .scrollDismissesKeyboard(.interactively)
                // The end of the conversation clears the turn's capsules
                // that float over it while a reply runs.
                .contentMargins(.bottom, model.isGenerating && !personalChat ? 44 : 0, for: .scrollContent)
                // A tap anywhere in the conversation puts the keyboard away.
                .simultaneousGesture(TapGesture().onEnded { hideKeyboard() })
                // Runs alongside the scroll view's own pan: a pull toward
                // older content releases the stream's grip at once; lifting
                // the finger at the bottom hands it back.
                .simultaneousGesture(
                    DragGesture(minimumDistance: 6)
                        .onChanged { value in
                            // A finger on the message rail is picking a
                            // message, not scrolling: its jump owns follow.
                            if railHeld { return }
                            // Every touch-move lands here; a write of the
                            // same value still re-renders the whole chat.
                            if !dragging {
                                dragging = true
                                scrollMemo.noteUserInteraction()
                            }
                            if pinToBubble { pinToBubble = false }
                            if value.translation.height > 0, value.translation.height > abs(value.translation.width), follow {
                                withAnimation(Motion.snappy) { follow = false }
                            }
                        }
                        .onEnded { _ in
                            // On iOS 18+, `onScrollDrag` owns the full
                            // `.interacting -> .decelerating -> .idle` lifecycle.
                            // Ending here on finger-lift while decelerating upward
                            // flipped `follow` back on while still near bottom (Discord: jujuxia).
                            // If the scroll view never started moving (e.g. a sideways
                            // drag on iPad), clear `dragging` so pins aren't left blocked.
                            if #available(iOS 18, *) {
                                if !scrollMemo.scrolling { dragging = false }
                                return
                            }
                            dragging = false
                            if railHeld { return }
                            if scrollMemo.atRestEnd(viewport: viewport), !follow { withAnimation(Motion.snappy) { follow = true } }
                        }
                )
                .chatScrollAnchor(following: follow)
                // A fresh identity re-runs the whole layout from the bottom
                // anchor; only `rescueBlankRows` ever changes it.
                .id(rescueGeneration)
                .onScrollMovement { moving in
                    scrollMemo.scrolling = moving
                    if !moving, !scrollMemo.anyRowShown { checkBlankSoon("scroll at rest") }
                }
                .onVisibleRows { ids in
                    scrollMemo.setVisibleTargets(ids, generation: scrollGen)
                    scrollMemo.anchor.headRows(ids, now: Date())
                }
                // The scroll view's own pan often never reaches the drag
                // gesture above, and then every streamed token pinned the
                // end back under a reader trying to scroll up. The scroll
                // phase always sees the finger: taking hold stops following,
                // and coming to rest at the very end resumes it.
                .onScrollDrag { held in
                    if held {
                        if !dragging { dragging = true }
                        scrollMemo.noteUserInteraction()
                        if pinToBubble { pinToBubble = false }
                        if follow { follow = false }
                    } else {
                        dragging = false
                        if railHeld { return }
                        if scrollMemo.atRestEnd(viewport: viewport), !follow { withAnimation(Motion.snappy) { follow = true } }
                    }
                }
                // The scroll view's own height is already the safe region
                // (the composer and keyboard insets are outside it); its
                // width spans the side insets, which come off.
                .onGeometryChange(for: [CGFloat].self) { [$0.size.height, $0.safeAreaInsets.top, $0.safeAreaInsets.bottom, $0.size.width - $0.safeAreaInsets.leading - $0.safeAreaInsets.trailing] } action: { v in
                    scrollMemo.insetTop = v[1]
                    scrollMemo.insetBottom = v[2]
                    if v[3] != paneWidth {
                        let resized = paneWidth > 0
                        paneWidth = v[3]
                        if resized { keepPlace(proxy) }
                    }
                    if v[0] != viewport {
                        // Covers the keyboard's animation and the lazy rows
                        // re-estimating their heights after it.
                        if viewport > 0 { scrollMemo.resizedUntil = Date().addingTimeInterval(1.5) }
                        viewport = v[0]
                        // Only once the bars are in (the first pass measures
                        // without them), and never while the keyboard is up.
                        if v[1] > 0, v[0] > readingArea { readingArea = v[0] }
                        logLayout("viewport")
                        // A reader at the end stays at the end when the
                        // keyboard comes or goes. Left alone, the lazy stack
                        // re-resolved its offset against estimated row
                        // heights and the page jumped to the first message
                        // (Tom: "滑到最底部…点一下屏幕或者在聊天框里面输入文字，
                        // 聊天界面从底部会向上滚动"). Again once the rows have
                        // re-measured.
                        // Never scroll from inside this callback: it runs in
                        // the layout pass, and on iOS 27.0 a scrollTo there
                        // re-enters that pass for good. The home opening on
                        // Alma's conversation hung at launch (watchdog
                        // 0x8BADF00D) the moment the header's height settled.
                        // The next main-actor turn is after the commit.
                        // A send's scroll still gliding (the keyboard goes
                        // down right after a send) is carried on, never cut:
                        // a plain pin here snapped its last stretch.
                        if follow, !dragging {
                            let startInteraction = scrollMemo.interactionGen
                            Task { @MainActor in
                                guard scrollMemo.interactionGen == startInteraction else { return }
                                repin(proxy)
                                try? await Task.sleep(for: .milliseconds(350))
                                guard scrollMemo.interactionGen == startInteraction else { return }
                                repin(proxy)
                            }
                        }
                        // The lazy stack re-resolving against estimated
                        // heights can leave the page above or below every
                        // row; look once the keyboard's resize has played.
                        checkBlankSoon("viewport", after: 700)
                    }
                }
                .onChange(of: model.streamTick) { _, _ in
                    // Never under a finger: a pin mid-drag fights the reader.
                    if follow, !dragging { pinSoon(proxy, animated: false) }
                }
                .onAppear {
                    rescueProxy = proxy
                    #if DEBUG
                    ScrollStress.startIfAsked()
                    #endif
                }
                .task(id: landingKey) {
                    guard model.loaded, !model.messages.isEmpty else { return }
                    // The rows on screen now: from here the start stays put.
                    if heldTail == nil { setTail(Self.tailStart(model.messages)) }
                    if historyFloor == nil { setFloor(Self.historyStart(split: Self.tailStart(model.messages), floor: nil)) }
                    let fromNotification = app.landOnAnswerThreadId == model.threadId
                    // A page already open when the notification was tapped
                    // holds what it had before (the reply cut off at the
                    // lock, or not there at all). Landing on that turned
                    // follow off, so the reply the fetch then brought grew
                    // below the screen: the reader saw no new message. Wait
                    // for a fetch asked for since the tap.
                    if fromNotification, !model.isFresh(since: app.landOnAnswerAskedAt) { return }
                    // An unread reply decides once per visit, on the first
                    // loaded list; a notification tap always does.
                    guard fromNotification || !landingChecked else { return }
                    landingChecked = true
                    guard fromNotification || ReadMarks.hasUnreadReply(model) else { return }
                    // After the rows have laid out from the bottom anchor.
                    try? await Task.sleep(for: .milliseconds(350))
                    guard !Task.isCancelled else { return }
                    if app.landOnAnswerThreadId == model.threadId { app.landOnAnswerThreadId = nil }
                    // Do not hijack a reader who already scrolled up before load settled (Discord: jujuxia).
                    if !fromNotification, (scrollMemo.userInteracted || dragging || !follow) { return }
                    landOnAnswer(proxy)
                }
                .onChange(of: model.messages.count) { old, new in
                    // A mark the list outgrew moves once, to the tail's own
                    // start, and holds again from there.
                    if let mark = heldTail, Self.heldTailStart(model.messages, mark: mark) != mark {
                        setTail(Self.tailStart(model.messages))
                    }
                    // A new row mid-turn (the reply after a tool call) must
                    // not yank a reader who has scrolled up to re-read.
                    Task { @MainActor in
                        // After the row has laid out, so the numbers are real.
                        try? await Task.sleep(for: .milliseconds(120))
                        logLayout("messages \(old)→\(new)")
                        checkBlankSoon("messages changed", after: 400)
                    }
                    guard follow else { return }
                    pinSoon(proxy, animated: true)
                }
                .onChange(of: model.jumpRequest) { _, request in
                    guard let request, let index = model.messages.firstIndex(where: { $0.id == request.messageId }) else { return }
                    // Older than the rows the lazy stack holds: hold enough
                    // to include it, then go there once it is laid out.
                    let split = tailStart
                    if index < Self.historyStart(split: split, floor: historyFloor) { setFloor(index) }
                    // The reader asked to be up there: no follow pulls them back.
                    pinToBubble = false
                    follow = false
                    // A mark still showing from the jump before goes now.
                    markedRow = nil
                    citeMark = nil
                    // In the newest exchange: its rows share one child of the
                    // lazy stack and can't be found while it is off screen, so
                    // the first scroll goes to that child (Discord: Been: the
                    // rail's last tick, the last message sent, never jumped).
                    let inTail = index >= split
                    Task { @MainActor in
                        // Reduce Motion: there at once, no glide past the rows between.
                        let glide: Animation? = reduceMotion ? nil : Motion.settle
                        let anchor: UnitPoint = request.top ? .top : .center
                        withAnimation(glide) {
                            if inTail { proxy.scrollTo(Self.tailKey, anchor: .top) } else { proxy.scrollTo(rowKey(request.messageId), anchor: anchor) }
                        }
                        // Again once the rows passed on the way have measured.
                        try? await Task.sleep(for: .milliseconds(350))
                        guard model.jumpRequest == request else { return }
                        if !dragging { withAnimation(glide) { proxy.scrollTo(rowKey(request.messageId), anchor: anchor) } }
                        // Impact frame: crisp 2-frame quiet monochrome hairline
                        // lock-in on landing (for both Turn Rail & quote jumps).
                        impactRow = request.messageId
                        impactToken &+= 1
                        if request.top { return }
                        // A cite marks its passage in the source (as the
                        // desktop does); a reply, or a passage that can't be
                        // found there, lights the whole row.
                        if let cite = request.cite, Self.marksPassage(cite, in: model.messages.first(where: { $0.id == request.messageId })) {
                            markedRow = request.messageId
                            await CiteMark.play(cite, current: { model.jumpRequest == request }) { mark in
                                citeMark = mark
                                if mark == nil { markedRow = nil }
                            }
                            return
                        }
                        flashedRow = request.messageId
                        try? await Task.sleep(for: .milliseconds(1060))
                        if flashedRow == request.messageId { flashedRow = nil }
                    }
                }
                .onChange(of: model.sendTick) { _, _ in
                    ripple = SendRipple(id: ripple.id &+ 1, origin: CGPoint(x: composerFrame.midX, y: composerFrame.minY))
                    holdTail = Self.holdsSentExchange(personal: personalChat)
                    holdSpent = false
                    pinToBubble = holdTail
                    scrollMemo.userInteracted = false
                    follow = true
                    scrollMemo.glideUntil = Date().addingTimeInterval(1.2)
                    pinSoon(proxy, animated: true)
                }
                .onChange(of: holdHeight) { _, _ in
                    // The hold is sized after the new message lays out;
                    // keep the pin so the message lands at the top.
                    // Never from here at once: holdHeight is read off the
                    // viewport and the tail, both measured in the layout
                    // pass, and a scrollTo there re-enters it for good on
                    // iOS 27.0 (see the viewport re-pin). Sending now puts
                    // the keyboard away, so the viewport changes on every
                    // frame of its animation right after a send: the app
                    // froze on Send with the caret still blinking (Discord:
                    // Ian). Once per main-actor turn, after the commit.
                    guard holdTail, follow else { return }
                    pinSoon(proxy, animated: false)
                }
                .onChange(of: model.turnEndTick) { _, _ in
                    // The finished reply is laid out differently from the
                    // streamed one (highlighting, pagers, the server's final
                    // snapshot). If the reader was at the bottom, keep them
                    // there once that final layout has landed.
                    holdSpent = holdTail
                    guard follow else { return }
                    Task { @MainActor in
                        for delay in [0, 250] {
                            try? await Task.sleep(for: .milliseconds(delay))
                            withAnimation(Motion.settle) { pin(proxy) }
                        }
                        releaseHoldSoon(proxy)
                        // Once the finished reply has settled at the end.
                        try? await Task.sleep(for: .milliseconds(600))
                        rewindHistory(proxy)
                    }
                }
                .onChange(of: follow) { _, now in
                    // A reader who scrolled away during the reply and comes
                    // back to the end finds it closed up, not a screen of
                    // blank under the last line.
                    if now, holdSpent { releaseHoldSoon(proxy) }
                }
                .onChange(of: toEndTick) { _, _ in
                    withAnimation(Motion.settle) { proxy.scrollTo("bottom", anchor: .bottom) }
                    // Again once the rows passed on the way have
                    // measured: a long way down through the lazy
                    // stack lands short of the end otherwise.
                    Task { @MainActor in
                        try? await Task.sleep(for: .milliseconds(400))
                        if follow, !dragging { proxy.scrollTo("bottom", anchor: .bottom) }
                    }
                }
            }
        }
    }

    private var chatContent: some View {
        chatScrollLayer
        .overlay {
            if showsScreenPIP {
                ScreenPIP(live: model.workspace.screen) {
                    showScreenFull = true
                } onClose: {
                    withAnimation(Motion.snappy) { screenPIPDismissed = true }
                }
                .transition(.scale(scale: 0.8).combined(with: .opacity))
            } else if showsBrowserPIP {
                BrowserPIP(live: model.workspace.browser, threadId: model.threadId) {
                    workspaceTab = .browser
                    showWorkspace = true
                } onClose: {
                    withAnimation(Motion.snappy) { browserPIPDismissed = true }
                }
                .transition(.scale(scale: 0.8).combined(with: .opacity))
            }
        }
        // Inside the safe area, so above the composer's bar.
        // Aligned to the composer's column, as on the band.
        .overlay(alignment: .bottom) {
            ZStack(alignment: .bottom) {
                statusRow(inBand: false)
                    .frame(maxWidth: .infinity, alignment: .leading)
                // A long conversation takes seconds to copy (1,669 messages:
                // 13 s): say it is on its way once the menu has closed
                // (Discord: Taichi94).
                if model.branching {
                    BranchingCapsule()
                        .padding(.bottom, 8)
                        .transition(.opacity.combined(with: .scale(scale: 0.95)))
                }
                toEndButton(inBand: false)
                    .frame(maxWidth: .infinity, alignment: .trailing)
            }
            .readableColumn()
            .animation(Motion.snappy, value: model.branching)
        }
        .onChange(of: agentInBrowser) { _, now in
            if now, !browserPIPArmed { withAnimation(Motion.snappy) { browserPIPArmed = true } }
        }
        .leadLinks(lead, context: leadContext, allowsLeadMode: true, sheetShown: $leadShown)
        .leadHandOff(context: leadContext, isPresented: $handOffShown)
        .sheet(isPresented: $scheduleShown) {
            ScheduledSendSheet(current: model.thread?.scheduledSend, schedule: { text, at in
                await app.setScheduledSend(model.threadId, text: text, at: at)
            }, cancel: {
                Task { await app.setScheduledSend(model.threadId, text: nil) }
            })
        }
        .legion(legion, context: personalChat ? nil : LegionContext.alma(model.threadId), sheetShown: $legionShown)
        .bottomBand(page: Theme.Personal.page) {
            VStack(spacing: 8) {
                // The squad this chat is in, over the composer; it says
                // more than the threads it leads, so it stands for them.
                if !personalChat, legion.shows, let v = legion.view {
                    LegionBar(view: v) { legionShown = true }
                        .padding(.horizontal, Theme.Spacing.gutter)
                        .transition(.floatUp)
                } else if !personalChat, lead.showsStrip, let links = lead.links {
                    // The threads this chat leads, over the composer.
                    LeadStrip(links: links) { leadShown = true }
                        .padding(.horizontal, Theme.Spacing.gutter)
                        .transition(.floatUp)
                }
                if !personalChat, let send = model.thread?.scheduledSend {
                    ScheduledSendStrip(send: send, edit: { scheduleShown = true }, sendNow: {
                        Task { await app.setScheduledSend(model.threadId, text: send.text) }
                    }, cancel: {
                        Task { await app.setScheduledSend(model.threadId, text: nil) }
                    })
                    .padding(.horizontal, Theme.Spacing.gutter)
                    .transition(.floatUp)
                }
                // Sunk (a negative gap), the composer rests on a shallower safe
                // area (below) with nothing under it.
                ComposerView(model: model, bottomGap: max(0, composerBottomGap), placeholder: isLead ? Lead.placeholder : nil,
                             more: personalChat ? nil : AnyView(chatMenu(model: false)))
                    .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { composerFrame = $0 }
            }
            .animation(Lead.enter, value: lead.showsStrip)
            .animation(Lead.enter, value: legion.shows)
            .animation(Lead.enter, value: model.thread?.scheduledSend)
            .readableColumn()
            // On the band, not the scroll view: there the band's fade
            // is drawn over it and dims its lower half.
            .overlay(alignment: .topTrailing) { toEndButton(inBand: true) }
            .overlay(alignment: .topLeading) { statusRow(inBand: true) }
        }
        // A send's words fly from the composer to their bubble, over both.
        .overlay {
            SendFlightLayer(flight: model.flight, bubble: SendFlightBubble(inset: CGSize(width: 15, height: 10), radius: 20, fill: Theme.Personal.glassLight)) { words in
                MentionWords(segments: [.text(words)])
                    .font(.message)
                    .foregroundStyle(Theme.Personal.ink)
            }
            .ignoresSafeArea()
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if DevFlags.keyboardInset > 0 || devKeyboard > 0 { Color.clear.frame(height: max(DevFlags.keyboardInset, devKeyboard)) }
        }
        // Sunk into the home indicator's strip, the chat's safe area ends on
        // BottomLine instead of the window's: the band's bar sits on it, its
        // frame reaching as low as its glass. On iOS 26.1+ a bar takes
        // touches only inside the safe area it rests on, so a composer
        // pushed past it (ignoring the safe area, or a negative padding)
        // looked right and left its lowest 4pt dead. The keyboard is read
        // from the window (KeyboardDocked), so this can't flip the gap back.
        .safeAreaPadding(.bottom, composerBottomGap < 0 ? max(0, Self.windowBottomInset + composerBottomGap) : 0)
        .ignoresSafeArea(.container, edges: composerBottomGap < 0 ? .bottom : [])
        .modifier(KeyboardDocked(docked: $keyboardDocked))
        .onChange(of: keyboardDocked) { _, _ in
            checkBlankSoon("keyboard", after: 600)
        }
        #if DEBUG
        .onReceive(NotificationCenter.default.publisher(for: .almaDevComposerFocus)) { note in
            guard DevFlags.fakeKeyboard > 0 else { return }
            withAnimation(.spring(duration: 0.35, bounce: 0)) { devKeyboard = (note.object as? Bool) == true ? DevFlags.fakeKeyboard : 0 }
        }
        #endif
    }

    private var chatBody: some View {
        chatContent
        .environment(lightbox)
        .onAppear { [model] in
            lightbox.gallery = {
                model.messages.flatMap { $0.parts }
                    .filter { $0.kind == .file && ($0.mediaType ?? "").hasPrefix("image/") }
                    .compactMap(\.url)
            }
        }
        .environment(model)
        .environment(model.workspace)
        .environment(model.flight)
        .fullScreenCover(isPresented: $showScreenFull) {
            ScreenFullView(live: model.workspace.screen) { showScreenFull = false }
        }
        .fullScreenCover(item: $lightbox.item) { item in
            ImageLightboxView(item: item, dismiss: { lightbox.item = nil }, onEdit: applyImageEdit)
                .presentationBackground(.clear)
        }
        // Alma's own conversation shows her, not a title.
        .navigationTitle(personalChat ? "" : ChatThread.displayTitle(model.title))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if !headerInPage {
                // ChatGPT-style: the title is the model switch. Alma's own
                // conversation has her at the top instead. The capsule is its
                // own glass: no shared bar platter behind it.
                //
                // On a phone it is a leading item, beside the back button, not
                // the principal one: during a back swipe the bar's items hold
                // still and fade while the principal slides off with the page,
                // so the capsule left the back button behind and ran under the
                // trailing glass (Discord: Been, "< 键貌似被分离出来了"). As a
                // leading item the back button, capsule and trailing glass go
                // together, and the capsule is inset to the bar's middle
                // (placedTitle). A leading item is offered next to no
                // width, so the capsule takes its own (still capped by the
                // room), and an empty principal keeps the bar from drawing the
                // navigation title as text there.
                ToolbarItem(placement: .topBarLeading) { backReplies }
                if #available(iOS 26.0, *) {
                    ToolbarItem(placement: titleOnLeading ? .topBarLeading : .principal) { if !personalChat { placedTitle } }
                        .sharedBackgroundVisibility(.hidden)
                } else {
                    ToolbarItem(placement: titleOnLeading ? .topBarLeading : .principal) { if !personalChat { placedTitle } }
                }
                if titleOnLeading && !personalChat {
                    ToolbarItem(placement: .principal) { Color.clear.frame(width: 1, height: 1).accessibilityHidden(true) }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    // Only once the chat has delegated: most never do.
                    if model.hasSubagentCalls {
                        Button {
                            Haptics.selection()
                            showSubagents = true
                        } label: {
                            Image(systemName: "person.2")
                        }
                        .accessibilityLabel("Subagents")
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    if showsWorkspaceButton {
                        Button {
                            Haptics.selection()
                            showWorkspace = true
                        } label: {
                            Image(systemName: "folder")
                                .overlay(alignment: .topTrailing) {
                                    // A quiet dot once this chat has written files.
                                    if model.workspace.hasChanges {
                                        Circle().fill(Theme.accent).frame(width: 6, height: 6).offset(x: 3, y: -2)
                                    }
                                }
                        }
                        .accessibilityLabel("Workspace")
                    }
                }
            }
        }
        .toolbar(headerInPage ? .hidden : .automatic, for: .navigationBar)
        // …and a hidden bar takes the edge swipe back with it: keep it.
        .background { if headerInPage { EdgeSwipeBack().frame(width: 0, height: 0) } }
        .topBand { if headerInPage { pageHeader } }
        .sheet(isPresented: $showModelPicker) { ModelPickerView(threadId: model.thread?.id, threadModel: model.thread?.model, threadEffort: model.thread?.reasoningEffort, threadFast: model.thread?.fastMode) }
        .renameThreadSheet($rename)
        .sheet(isPresented: $showSubagents) { SubagentListSheet(threadId: model.threadId).environment(model) }
        .pageSheet(isPresented: $showWorkspace, onDismiss: { workspaceTab = DevFlags.workspaceTab }) {
            WorkspaceSheet(ws: model.workspace, tab: $workspaceTab, onImageEdit: applyWorkspaceImageEdit)
        }
        .task(id: workspaceId) {
            model.workspace.bind(workspaceId: workspaceId)
            await model.workspace.loadChanges()
        }
        .onChange(of: model.workspace.openRequest) { _, req in
            if req != nil, !showWorkspace { showWorkspace = true }
        }
        .onChange(of: model.workspace.sheetRequested, initial: true) { _, asked in
            guard asked else { return }
            model.workspace.sheetRequested = false
            showWorkspace = true
        }
        .onChange(of: model.isGenerating) { _, generating in
            // The turn just ended: pick up whatever it wrote.
            if !generating { Task { await model.workspace.loadChanges() } }
            if !generating { readSpokenReply() }
            // A closed thumbnail stays closed for the turn, not for good.
            if generating {
                screenPIPDismissed = false
                browserPIPDismissed = false
                // The last turn's page is old news; it comes back if this
                // turn opens one.
                browserPIPArmed = false
            }
        }
        .onAppear {
            Log.chat.info("chat view appear \(model.threadId) messages=\(model.messages.count) loaded=\(model.loaded)")
            scrollMemo.onScreen = true
            lease.bind(model, app: app)
            app.attach(model)
            app.visibleThread = model
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(400))
                logLayout("settled")
                scrollMemo.quietSince = Date().addingTimeInterval(1.0)
                checkBlankSoon("opened", after: 400)
                // And once the fresh fetch has had time to land: it may
                // bring the same rows (no count change to look again on).
                try? await Task.sleep(for: .milliseconds(2200))
                if !scrollMemo.anyRowShown { checkBlankSoon("after fetch", after: 100) }
            }
        }
        .onChange(of: app.connectionGeneration) { _, _ in
            // A new link while this page is up: own the registry slot again
            // so events reach it, and fetch what the old link never delivered.
            app.attach(model)
            if model.needsLoad { model.load() }
        }
        .onChange(of: scenePhase) { _, phase in
            // Leaving the app on this page counts as having seen its reply.
            if phase == .background {
                ReadMarks.markSeen(model)
                // Out of sight: the page comes back laid out from the end.
                rewindHistory(nil)
            } else if phase == .active {
                // The history window folded back while away, with no proxy
                // to pin or look with: look now.
                checkBlankSoon("back in the app", after: 500)
            }
        }
        // A reply the Mac posts whole after the turn (or with none running).
        .onChange(of: model.messages.last?.id) { _, _ in
            if !model.isGenerating { readSpokenReply() }
        }
        .onDisappear {
            Log.chat.info("chat view disappear \(model.threadId) messages=\(model.messages.count)")
            scrollMemo.onScreen = false
            scrollMemo.blankCheck?.cancel()
            scrollMemo.blankCheck = nil
            // Leaving the conversation ends her reading (and the wait for one).
            VoiceOut.shared.leave(thread: model.threadId)
            ReadMarks.markSeen(model)
            if app.visibleThread === model { app.visibleThread = nil }
            // Not released here: a page pushed over this one (a session
            // chip, a thread link) hides it too, and a release made the
            // parent build a fresh, empty model, so Back landed at the end
            // instead of the reader's place. The lease lets go when the
            // page itself goes.
        }
        .onChange(of: ObjectIdentifier(model)) { _, _ in
            lease.bind(model, app: app)
            app.attach(model)
            scrollMemo.userInteracted = false
            scrollMemo.fruitlessRebuilds = 0
            // The page kept, another chat in it (the New Replies dot beside
            // Back opens its one chat in place): that chat is the one being
            // read now. Left as the one before, its reply stayed under New
            // Replies after it was read (Discord: Been).
            app.visibleThread = model
            // Reset per-conversation scroll and visibility bookkeeping so the
            // previous thread's row ids never mask a blank layout on the new one.
            let nextGen = rescueGeneration &+ 1
            scrollMemo.resetShown(generation: nextGen)
            scrollMemo.minY = 0
            scrollMemo.maxY = 0
            rescueGeneration = nextGen
            follow = true
            atBottom = true
            holdTail = false
            pinToBubble = false
            holdSpent = false
            landingChecked = false
            unseenBelow = 0
            checkBlankSoon("switched thread", after: 600)
        }
        .task {
            #if DEBUG
            if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "models" { showModelPicker = true }
            if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "workspace" { showWorkspace = true }
            if let file = ProcessInfo.processInfo.environment["ALMA_DEV_OPEN_FILE"], !file.isEmpty {
                try? await Task.sleep(for: .seconds(2))
                model.workspace.openRequest = .file(file)
            }
            if DevFlags.screenFull { showScreenFull = true }
            if !DevFlags.subagents.isEmpty { showSubagents = true }
            if DevFlags.annotate { await devOpenAnnotator() }
            #endif
        }
    }

    /// Annotate & Edit from the lightbox: the marked-up image goes into
    /// the Mac's gallery cache and a message asks the AI to edit it there,
    /// the same message the desktop sends, so both apps show the card.
    private func applyImageEdit(_ result: ImageAnnotation.Result) async throws {
        try await sendImageEdit(result) { lightbox.item = nil }
    }

    /// Same edit from an image opened in the workspace sheet (a file the
    /// agent wrote, say): the sheet closes so the message is seen going out.
    private func applyWorkspaceImageEdit(_ result: ImageAnnotation.Result) async throws {
        try await sendImageEdit(result) { showWorkspace = false }
    }

    /// Upload the marked-up image and send the edit instruction as a message,
    /// closing whatever presented the annotator once the upload is in.
    private func sendImageEdit(_ result: ImageAnnotation.Result, close: @MainActor () -> Void) async throws {
        guard let api = app.api else { throw APIError(status: 0, message: String(localized: "Not connected to the computer.")) }
        let uploaded = try await api.uploadImage(result.data, mediaType: result.mediaType)
        let text = ImageEditInstruction.build(marks: result.marks, note: result.note, sourcePath: uploaded.filePath)
        Haptics.notify(.success)
        close()
        await model.send(text: text, files: [(mediaType: result.mediaType, dataURL: uploaded.url, filename: result.filename)])
    }

    #if DEBUG
    /// Wait for the thread's first image, then open it already annotating.
    private func devOpenAnnotator() async {
        for _ in 0..<40 {
            if let url = model.messages.lazy.flatMap(\.parts).first(where: { $0.kind == .file && ($0.mediaType ?? "").hasPrefix("image/") })?.url,
               let image = await ImageCache.shared.image(for: url, api: app.api) {
                lightbox.show(image, url: url, annotating: true)
                return
            }
            try? await Task.sleep(for: .milliseconds(250))
        }
    }
    #endif
}

/// Whether the system keyboard is on screen, fed by its show/hide notifications.
@MainActor
final class KeyboardPresence {
    static let shared = KeyboardPresence()
    private(set) var visible = false
    private var tokens: [NSObjectProtocol] = []

    func start() {
        guard tokens.isEmpty else { return }
        let center = NotificationCenter.default
        tokens.append(center.addObserver(forName: UIResponder.keyboardWillShowNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { KeyboardPresence.shared.visible = true }
        })
        tokens.append(center.addObserver(forName: UIResponder.keyboardWillHideNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { KeyboardPresence.shared.visible = false }
        })
    }
}

/// Resigns the first responder only while the keyboard is up. A tap anywhere in
/// the conversation calls this; sending resignFirstResponder with no keyboard
/// shown made iOS 27 scroll the conversation to whatever took over (Been: "点屏幕
/// 的任何位置都会飞", only when the last reply ends in selectable markdown).
@MainActor
func hideKeyboard() {
    KeyboardPresence.shared.start()
    guard KeyboardPresence.shared.visible else { return }
    UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
}

/// The spinner says why it is spinning once the link is the reason: a
/// page that waits on a tunnel still being dialled must not look hung.
extension ChatView {
    fileprivate func syncRailCurrent(_ marks: [TurnRailMark], firstLoadedUserId: String?) {
        let now = railTracker.current(marks: marks, viewport: viewport, atEnd: atBottom, firstLoadedId: firstLoadedUserId)
        if now != railCurrent { railCurrent = now }
    }

    fileprivate func railReport(_ id: String, _ top: CGFloat, _ marks: [TurnRailMark], firstLoadedUserId: String?) {
        let now = railTracker.report(id, top: top, marks: marks, viewport: viewport, atEnd: atBottom, firstLoadedId: firstLoadedUserId)
        if now != railCurrent { railCurrent = now }
    }
}

private struct TurnRailSync: ViewModifier {
    let marksKey: TurnRailMarksKey
    let atBottom: Bool
    let viewport: CGFloat
    let sync: () -> Void
    let onLeave: () -> Void

    func body(content: Content) -> some View {
        content
            .onChange(of: atBottom) { sync() }
            .onChange(of: viewport) { sync() }
            .onChange(of: marksKey, initial: true) { sync() }
            .onDisappear { onLeave() }
    }
}

private struct LoadingHint: View {
    let status: ConnectionStatus

    var body: some View {
        VStack(spacing: 10) {
            ProgressView()
            switch status {
            case .connecting:
                Text("Connecting to your computer…").font(.footnote).foregroundStyle(.secondary)
            case .offline(let msg):
                Text(msg).font(.footnote).foregroundStyle(.secondary)
            case .online, .unpaired:
                EmptyView()
            }
        }
    }
}

private struct EmptyThreadHint: View {
    var body: some View {
        VStack(spacing: 8) {
            Image(systemName: "bubble.left.and.bubble.right").font(.title2).foregroundStyle(.tertiary)
            Text("Ask your computer anything.").font(.subheadline).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity)
    }
}

/// While a reply has no parts yet (or while an upstream retry is in progress):
/// the desktop's thinking orb beside either a shimmering "Thinking…" or the
/// live amber retry countdown status.
struct ThinkingIndicator: View {
    var retry: RetryStatus? = nil

    var body: some View {
        if let retry {
            TimelineView(.explicit(retry.countdownSchedule())) { ctx in
                let label = retry.formattedLabel(now: ctx.date)
                HStack(spacing: 8) {
                    ThinkingOrb(size: 16)
                    Text(label)
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(Theme.Personal.ochre)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                .padding(.vertical, 4)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(label)
            }
        } else {
            HStack(spacing: 8) {
                ThinkingOrb(size: 16)
                Text("Thinking…")
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(.secondary)
                    .shimmer(active: true)
            }
            .padding(.vertical, 4)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("Thinking")
        }
    }
}

struct StoppedSteersRow: View {
    let count: Int
    let send: () -> Void
    let dismiss: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            Image(systemName: "exclamationmark.circle")
                .foregroundStyle(Theme.Personal.ochre)
            Group {
                if count == 1 {
                    Text("1 steering message had not reached the model")
                } else {
                    Text("\(count) steering messages had not reached the model")
                }
            }
            .font(.subheadline)
            .foregroundStyle(.secondary)
            Spacer(minLength: 8)
            Button {
                Haptics.impact(.light)
                send()
            } label: {
                Text("Send to model")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Theme.accent)
            }
            .buttonStyle(.plain)
            Button {
                Haptics.selection()
                dismiss()
            } label: {
                Image(systemName: "xmark")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Theme.Text.secondary)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Dismiss")
        }
        .padding(12)
        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .padding(.horizontal, Theme.Spacing.gutter)
    }
}

struct ErrorRow: View {
    let text: String
    /// An unsent message: back into the composer, or dropped.
    var edit: (() -> Void)? = nil
    var delete: (() -> Void)? = nil
    let retry: () -> Void
    @State private var confirmingDelete = false
    @State private var detailsOpen = false
    @State private var copied = false

    var body: some View {
        let split = ErrorDisclosure.split(text)
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: "exclamationmark.circle").foregroundStyle(Theme.Text.destructive)
                VStack(alignment: .leading, spacing: 4) {
                    Text(split.headline).font(.subheadline).foregroundStyle(.secondary)
                    if let detail = split.detail {
                        HStack(spacing: 12) {
                            Button {
                                Haptics.selection()
                                withAnimation(Motion.snappy) { detailsOpen.toggle() }
                            } label: {
                                Text(detailsOpen ? "Hide details" : "Details")
                                    .font(.caption.weight(.medium))
                                    .foregroundStyle(Theme.Text.secondary)
                            }
                            .buttonStyle(.plain)
                            if detailsOpen {
                                Button {
                                    UIPasteboard.general.string = detail
                                    Haptics.selection()
                                    copied = true
                                    Task { @MainActor in
                                        try? await Task.sleep(for: .seconds(1.5))
                                        copied = false
                                    }
                                } label: {
                                    Text(copied ? "Copied" : "Copy")
                                        .font(.caption.weight(.medium))
                                        .foregroundStyle(Theme.Text.secondary)
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }
                Spacer()
                HStack(spacing: 18) {
                    if let edit {
                        Button {
                            Haptics.selection()
                            edit()
                        } label: { Image(systemName: "pencil") }
                        .accessibilityLabel("Edit")
                    }
                    if delete != nil {
                        Button { confirmingDelete = true } label: { Image(systemName: "trash") }
                            .foregroundStyle(Theme.Text.destructive)
                            .accessibilityLabel("Delete")
                    }
                    Button("Retry", action: retry)
                }
                .font(.subheadline.weight(.semibold))
                .buttonStyle(.borderless)
            }
            if detailsOpen, let detail = split.detail {
                Text(detail)
                    .font(.system(.caption, design: .monospaced))
                    .foregroundStyle(Theme.Text.secondary)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(8)
                    .background(Theme.Text.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .strokeBorder(Theme.Text.primary.opacity(0.1), lineWidth: 0.5)
                    )
            }
        }
        .confirmationDialog("Delete this message?", isPresented: $confirmingDelete, titleVisibility: .visible) {
            Button("Delete", role: .destructive) {
                Haptics.impact(.medium)
                delete?()
            }
        }
        .padding(12)
        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .padding(.horizontal, Theme.Spacing.gutter)
    }
}

/// Mutable scroll bookkeeping that must not invalidate the view.
final class ScrollMemo {
    var minY: CGFloat = 0
    var maxY: CGFloat = 0
    var insetTop: CGFloat = 0
    var insetBottom: CGFloat = 0
    /// Last frame ended within `bottomSlack` of the end.
    var near = true
    /// Last frame had the end above the viewport's bottom (bounce).
    var overscrolled = false
    /// Until then the page moves because the reading area was resized (the
    /// keyboard coming or going resizes the hold), not because the reader
    /// pulled it.
    var resizedUntil = Date.distantPast
    /// The scroll view is moving on its own account (a finger, a fling, a
    /// programmatic scroll). iOS 18+ only; older systems never set it.
    var scrolling = false
    /// Diagnostics: moves nobody asked for, logged so a phone we cannot
    /// run (iOS 27) can show us what its layout did. Capped per view.
    var jumpLogs = 0
    var quietSince = Date.distantFuture
    /// The rows on screen (iOS 18+), so a page that changes width can put
    /// the same row back at the top.
    var anchor = ResizeAnchor()
    /// Rows showing any sliver on screen (iOS 18+, from `onRowShown`).
    var shown: Set<String> = []
    /// Current scroll-view generation; teardown callbacks from older generations
    /// are ignored so they cannot remove newly visible rows from `shown`.
    var shownGeneration = 0
    /// Whether this ChatView is currently on screen.
    var onScreen = false
    /// Rows reported visible by `onVisibleRows` (`scrollTargetLayout`).
    var visibleTargets: Set<String> = []
    /// Underlying UIScrollView for a 1pt offset nudge when a lazy stack stalls.
    weak var scrollView: UIScrollView?
    /// Whether the reader has touched/scrolled this visit (blocks late auto-landing).
    var userInteracted = false
    var interactionGen = 0
    /// Consecutive blank-page rebuilds without any row appearing.
    var fruitlessRebuilds = 0
    /// The last time a blank page was rebuilt (`rescueBlankRows`).
    var rebuiltAt = Date.distantPast
    /// A pending look for a blank page (`checkBlankSoon`).
    var blankCheck: Task<Void, Never>?
    var anyRowShown: Bool { !shown.isEmpty || !visibleTargets.isEmpty }
    func noteUserInteraction() {
        userInteracted = true
        interactionGen &+= 1
    }
    /// Records row visibility for `generation`. Returns true when the last
    /// visible row of the active generation just left the screen.
    @discardableResult
    func row(_ key: String, shown on: Bool, generation: Int? = nil) -> Bool {
        if let generation, generation != shownGeneration { return false }
        if on {
            shown.insert(key)
            fruitlessRebuilds = 0
            return false
        }
        return shown.remove(key) != nil && shown.isEmpty
    }
    func setVisibleTargets(_ ids: [String], generation: Int? = nil) {
        if let generation, generation != shownGeneration { return }
        visibleTargets = Set(ids)
        if !visibleTargets.isEmpty { fruitlessRebuilds = 0 }
    }
    func resetShown(generation: Int) {
        shownGeneration = generation
        shown.removeAll()
        visibleTargets.removeAll()
    }
    func atRestEnd(viewport: CGFloat) -> Bool {
        viewport > 0 && maxY - viewport <= 4
    }
    /// A 1pt scroll offset bounce, clamped to the scrollable range, to make
    /// an unrealized SwiftUI LazyVStack re-measure at the current offset.
    @MainActor
    func nudgeScrollView() {
        guard let s = scrollView else { return }
        let top = -s.adjustedContentInset.top
        let bottom = max(top, s.contentSize.height + s.adjustedContentInset.bottom - s.bounds.height)
        let y = min(max(s.contentOffset.y, top), bottom)
        let step: CGFloat = y + 1 <= bottom ? 1 : -1
        s.setContentOffset(CGPoint(x: s.contentOffset.x, y: y + step), animated: false)
        s.setContentOffset(CGPoint(x: s.contentOffset.x, y: y), animated: false)
        s.layoutIfNeeded()
    }
    var widthRound = 0
    /// A `pinSoon` waiting for the next main-actor turn, and whether any
    /// of the changes that asked for it wanted it animated.
    var pinQueued = false
    var pinAnimated = false
    /// Until then a pin glides like the send's own: the keyboard going
    /// down re-sizes the hold on every frame of a send, and a re-pin that
    /// jumped there cut the send's scroll short, so the conversation above
    /// vanished in one frame under the words flying up.
    var glideUntil = Date.distantPast
}

/// Which finished reply each conversation last showed on this phone, so a
/// conversation opened from the list can tell a reply the reader has not
/// seen (it finished after they left, or on the Mac) and open at its start.
/// Kept per phone: what the Mac's window showed says nothing about what was
/// read here.
enum ReadMarks {
    private static let seenKey = "chat.seenReplies"
    private static let sinceKey = "chat.seenRepliesSince"
    private static let cap = 800

    /// Called as the reader leaves a page. A reply still being written is
    /// not seen yet: its end arrives after they have gone.
    @MainActor static func markSeen(_ model: ThreadModel) {
        guard model.loaded, !model.isGenerating,
              let last = model.messages.last, last.role == .assistant, !last.isOptimistic else { return }
        let key = MacScope.key(seenKey, model.mac)
        var seen = UserDefaults.standard.dictionary(forKey: key) as? [String: String] ?? [:]
        guard seen[model.threadId] != last.id else { return }
        seen[model.threadId] = last.id
        // Bounded: a forgotten mark only means that conversation falls
        // back to the `since` rule.
        if seen.count > cap {
            for key in seen.keys.shuffled().prefix(seen.count - cap * 3 / 4) where key != model.threadId { seen[key] = nil }
        }
        UserDefaults.standard.set(seen, forKey: key)
    }

    /// The last message is a finished reply this phone has not shown. In a
    /// conversation never opened here, only a reply written after this
    /// phone started keeping marks counts, so updating the app does not
    /// make every old conversation jump.
    @MainActor static func hasUnreadReply(_ model: ThreadModel) -> Bool {
        guard !model.isGenerating, let last = model.messages.last, last.role == .assistant else { return false }
        let seen = UserDefaults.standard.dictionary(forKey: MacScope.key(seenKey, model.mac)) as? [String: String] ?? [:]
        if let mark = seen[model.threadId] { return mark != last.id }
        return last.createdAt > since(model.mac)
    }

    /// When this phone started keeping marks for that computer: a computer
    /// paired later starts from its pairing, not from every old reply.
    private static func since(_ mac: String?) -> Date {
        let key = MacScope.key(sinceKey, mac)
        if let d = UserDefaults.standard.object(forKey: key) as? Date { return d }
        let now = Date()
        UserDefaults.standard.set(now, forKey: key)
        return now
    }
}


extension ChatView {
    /// Whether a cite's passage can be marked in its source row (iOS 18's
    /// text renderer draws the mark): else the row lights up.
    static func marksPassage(_ cite: Cite, in m: ChatMessage?) -> Bool {
        guard let m else { return false }
        return CiteMark.marks(cite, inMarkdown: m.role == .user ? MessageText.parse(m.plainText, skills: m.metadata.slashSelectedSkills).plain : m.plainText)
    }
}

/// The light behind a row a reply's quote (or a cite) jumped to: in fast,
/// held to be read, out fast, so the eye lands on the right message. A
/// fade only, so Reduce Motion keeps it.
struct ReplyFlash: View {
    let on: Bool
    var impactToken: Int = 0
    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .fill(Theme.accent.opacity(0.14))
                .padding(.horizontal, 6)
                .padding(.vertical, -4)
                .opacity(on ? 1 : 0)
                .animation(.timingCurve(0.23, 1, 0.32, 1, duration: on ? 0.16 : 0.28), value: on)
            ImpactFrame(token: impactToken)
        }
        .allowsHitTesting(false)
    }
}

private struct UnseenBelowModifier: ViewModifier {
    let follow: Bool
    let count: Int
    let loaded: Bool
    let lastIsUser: Bool
    @Binding var unseenBelow: Int

    func body(content: Content) -> some View {
        content
            .onChange(of: follow) { _, now in
                if now { unseenBelow = 0 }
            }
            .onChange(of: count) { oldCount, newCount in
                if newCount > oldCount, !follow, loaded, !lastIsUser {
                    unseenBelow += (newCount - oldCount)
                }
            }
    }
}

extension EnvironmentValues {
    /// Set on a chat pushed over Alma's home on a phone, where the pages
    /// draw their own headers (ChatView.headerInPage).
    @Entry var chatHeaderInPage = false
}
