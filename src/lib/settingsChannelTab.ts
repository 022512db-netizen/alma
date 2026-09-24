/**
 * Deep link from a Settings anchor to one channel's sub-tab: `channels#email`
 * (e.g. from a new-mail notification) opens Channels on the Email tab.
 */

const CHANNEL_TABS = ['telegram', 'discord', 'feishu', 'lark', 'weixin', 'email'];
export const CHANNEL_TAB_EVENT = 'settings:channel-tab';

// Held until ChannelsSettings mounts when the Channels page is not open yet.
let pendingChannelTab: string | null = null;

export function peekPendingChannelTab(): string | null {
    return pendingChannelTab;
}

/** The requested channel tab, cleared once read. */
export function takePendingChannelTab(): string | null {
    const tab = pendingChannelTab;
    pendingChannelTab = null;
    return tab;
}

/** Route `channels#<channel>` to that channel's tab. False for any other anchor (an element id to scroll to). */
export function routeChannelAnchor(tab: string, anchor: string): boolean {
    if (tab !== 'channels' || !CHANNEL_TABS.includes(anchor)) return false;
    pendingChannelTab = anchor;
    window.dispatchEvent(new CustomEvent(CHANNEL_TAB_EVENT, { detail: anchor }));
    return true;
}
