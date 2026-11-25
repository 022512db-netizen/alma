// The composer's text field. SwiftUI's TextField pastes text only, so a
// screenshot on the clipboard could not reach the agent; this text view
// takes images from Paste (the edit menu or a hardware ⌘V) as attachments
// and grows with its text like the field it replaces.

import SwiftUI
import UIKit

struct AgentComposerField: UIViewRepresentable {
    @Binding var text: String
    var placeholder: String
    var maxLines = 8
    /// Raised to put the cursor in the field.
    var focusRequest = 0
    /// Return on a hardware keyboard; Shift-Return still breaks the line.
    var onReturn: (() -> Void)? = nil
    /// Esc on a hardware keyboard; true when it was used.
    var onEscape: (() -> Bool)? = nil
    /// The cursor left the field (a tap outside put the keyboard away).
    var onEndEditing: (() -> Void)? = nil
    var onPasteImages: ([UIImage]) -> Void

    func makeUIView(context: Context) -> PastingTextView {
        let view = PastingTextView()
        view.delegate = context.coordinator
        view.backgroundColor = .clear
        view.font = .preferredFont(forTextStyle: .body)
        view.adjustsFontForContentSizeCategory = true
        view.textContainerInset = .zero
        view.textContainer.lineFragmentPadding = 0
        view.isScrollEnabled = false
        view.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        // What's typed here is often a command or a path (`cd some/dir`).
        // The keyboard's help rewrites it: an inline prediction is taken on
        // Space, so a path it learned gains a directory level; autocorrect,
        // capitals and smart quotes break commands the same way.
        view.autocorrectionType = .no
        view.autocapitalizationType = .none
        view.spellCheckingType = .no
        view.smartQuotesType = .no
        view.smartDashesType = .no
        view.smartInsertDeleteType = .no
        view.inlinePredictionType = .no
        view.onPasteImages = onPasteImages
        view.onEscape = onEscape
        view.placeholder.text = placeholder
        view.text = text
        return view
    }

    func updateUIView(_ view: PastingTextView, context: Context) {
        context.coordinator.parent = self
        view.onPasteImages = onPasteImages
        view.onEscape = onEscape
        if context.coordinator.focusRequest != focusRequest {
            context.coordinator.focusRequest = focusRequest
            DispatchQueue.main.async { view.becomeFirstResponder() }
        }
        view.placeholder.text = placeholder
        if view.text != text {
            view.text = text
            // Typing undo recorded against the old text must not outlive it:
            // undone after the text was set here (cleared after a send), it
            // edits ranges past the end and aborts in NSTextStorage
            // (TestFlight crash, iPad 26.7, the shortcut bar's Undo).
            view.undoManager?.removeAllActions()
            view.updatePlaceholder()
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView view: PastingTextView, context: Context) -> CGSize? {
        let width = proposal.width ?? 200
        let line = view.font?.lineHeight ?? 22
        let fitting = view.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height
        // Past the cap, or the room offered (a keyboard up on a short
        // screen), the text scrolls inside the field: the view turns its
        // scrolling on from the height it ends up with (`layoutSubviews`).
        var height = min(max(fitting, line), line * CGFloat(maxLines))
        if let offered = proposal.height, offered.isFinite { height = max(min(height, offered), line) }
        return CGSize(width: width, height: ceil(height))
    }

    func makeCoordinator() -> Coordinator { Coordinator(parent: self) }

    final class Coordinator: NSObject, UITextViewDelegate {
        var parent: AgentComposerField
        var focusRequest: Int
        init(parent: AgentComposerField) {
            self.parent = parent
            focusRequest = parent.focusRequest
        }

        func textView(_ view: UITextView, shouldChangeTextIn range: NSRange, replacementText text: String) -> Bool {
            // The on-screen keyboard's Return types a newline as before; a
            // hardware one, as on a Mac, sends.
            guard text == "\n", let view = view as? PastingTextView, view.hardwareReturn, let onReturn = parent.onReturn else { return true }
            view.hardwareReturn = false
            onReturn()
            return false
        }

        func textViewDidEndEditing(_ view: UITextView) {
            parent.onEndEditing?()
        }

        func textViewDidChange(_ view: UITextView) {
            parent.text = view.text
            (view as? PastingTextView)?.updatePlaceholder()
            view.invalidateIntrinsicContentSize()
        }
    }
}

final class PastingTextView: UITextView {
    var onPasteImages: (([UIImage]) -> Void)?
    var onEscape: (() -> Bool)?
    let placeholder = UILabel()
    /// A bare Return is down on a hardware keyboard, with no word being
    /// composed: the newline it is about to type is a send instead. While
    /// an input method composes, Return commits the word, not a newline.
    var hardwareReturn = false

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        if markedTextRange == nil, presses.contains(where: { $0.key?.keyCode == .keyboardEscape }), onEscape?() == true { return }
        if let key = presses.first(where: { $0.key?.keyCode == .keyboardReturnOrEnter })?.key {
            hardwareReturn = key.modifierFlags.isDisjoint(with: [.shift, .alternate, .control, .command]) && markedTextRange == nil
        }
        super.pressesBegan(presses, with: event)
    }

    override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        if presses.contains(where: { $0.key?.keyCode == .keyboardReturnOrEnter }) { hardwareReturn = false }
        super.pressesEnded(presses, with: event)
    }

    override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        if presses.contains(where: { $0.key?.keyCode == .keyboardReturnOrEnter }) { hardwareReturn = false }
        super.pressesCancelled(presses, with: event)
    }

    override init(frame: CGRect, textContainer: NSTextContainer?) {
        super.init(frame: frame, textContainer: textContainer)
        placeholder.font = .preferredFont(forTextStyle: .body)
        placeholder.adjustsFontForContentSizeCategory = true
        placeholder.textColor = .placeholderText
        placeholder.numberOfLines = 1
        placeholder.translatesAutoresizingMaskIntoConstraints = false
        addSubview(placeholder)
        NSLayoutConstraint.activate([
            placeholder.leadingAnchor.constraint(equalTo: leadingAnchor),
            placeholder.topAnchor.constraint(equalTo: topAnchor),
            placeholder.widthAnchor.constraint(lessThanOrEqualTo: widthAnchor),
        ])
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    func updatePlaceholder() { placeholder.isHidden = !text.isEmpty }

    /// Scrolls exactly when the text is taller than the field as laid out.
    /// Deciding from the line cap left the field unscrollable whenever it was
    /// given less room than that: what was below its edge could not be
    /// reached, and only the start of a long message showed.
    override func layoutSubviews() {
        super.layoutSubviews()
        guard bounds.width > 0 else { return }
        let needed = sizeThatFits(CGSize(width: bounds.width, height: .greatestFiniteMagnitude)).height
        let scrolls = needed > bounds.height + 0.5
        guard isScrollEnabled != scrolls else { return }
        isScrollEnabled = scrolls
        if scrolls {
            // Where the cursor is stays in view as the field starts scrolling.
            if isFirstResponder { scrollRangeToVisible(selectedRange) }
        } else {
            contentOffset = .zero
        }
    }

    override var text: String! {
        didSet { updatePlaceholder() }
    }

    override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
        // `hasImages` doesn't read the clipboard, so it shows no paste notice.
        if action == #selector(paste(_:)), UIPasteboard.general.hasImages { return true }
        return super.canPerformAction(action, withSender: sender)
    }

    override func paste(_ sender: Any?) {
        let board = UIPasteboard.general
        guard board.hasImages, let images = board.images, !images.isEmpty else {
            super.paste(sender)
            return
        }
        // A copied image often carries its file name or URL as text too;
        // the image is what was meant.
        onPasteImages?(images)
    }
}
