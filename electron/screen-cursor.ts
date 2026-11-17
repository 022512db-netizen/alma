/**
 * Who draws the pointer on the phone's view of the Mac: exactly one of them.
 *
 * Touch mode: the phone draws nothing, so the Mac's own cursor stays in the
 * picture (video and screenshots alike) and on the Mac.
 *
 * Mouse mode (and the laptop layout, which turns it on): the phone draws the
 * pointer itself, at the finger, at once, in the Mac's cursor shape. The
 * Mac's cursor baked into the picture would be a second one, trailing it by
 * the video's delay. So the picture leaves it out — ScreenCaptureKit's
 * showsCursor, in the native bridge's display capture and in the helper's
 * screenshots. When the picture on the phone comes from a capture that
 * cannot leave it out (Chromium's bridge page, an older helper), the phone
 * draws nothing and the Mac's cursor in the picture is the pointer: hiding
 * it on the Mac instead did not hold on every macOS, and left two.
 *
 * The phone draws its pointer only when told `pointer` {phone: true}: a
 * Mac that never says (an older one) keeps its own cursor as the one.
 */

export interface ScreenCursorState {
    /** The phone draws its own pointer (it said `mouse_mode` on). */
    phonePointer: boolean;
    /** The phone sees the bridge's own display capture (WebRTC up, kind 'display'). */
    videoNative: boolean;
    /** That capture leaves the cursor out when asked (the source said hidesCursor). */
    videoHidesCursor: boolean;
    /** The helper's last screenshot honoured `shows_cursor` (it said so). */
    shotsHideCursor: boolean;
}

export interface ScreenCursorPlan {
    /** The display capture's `cursor`: false leaves the Mac's cursor out of the video. */
    videoCursor: boolean;
    /** The helper screenshots' `shows_cursor`. */
    shotCursor: boolean;
    /** The phone draws the pointer: the picture has none of its own. */
    phoneDraws: boolean;
}

export function screenCursorPlan(s: ScreenCursorState): ScreenCursorPlan {
    if (!s.phonePointer) return { videoCursor: true, shotCursor: true, phoneDraws: false };
    const pictureLeavesItOut = s.videoNative ? s.videoHidesCursor : s.shotsHideCursor;
    return { videoCursor: false, shotCursor: false, phoneDraws: pictureLeavesItOut };
}
