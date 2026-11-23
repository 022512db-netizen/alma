---
title: Team
description: Host team channels on one computer and let other people's Alma join with an invite link. Only what is posted to a channel is shared.
---

# Team

A team is a set of channels shared between several copies of Alma. One person, the organizer, hosts it on their computer; everyone else joins from their own Alma with an invite link.

Only what is posted to a channel is shared. Your own chats never leave your computer unless you share one with the team yourself.

## Open Team

- Left sidebar **More** → **Team**
- Or Settings → **Team**

## Host a team (organizer)

1. Open Team, choose **Host a team** and enter your name (shown as the organizer). An email for a Gravatar avatar is optional and stays on this computer.
2. Click **Start hosting**. Alma opens a members-only listener on this computer, port `23111` by default (changeable in Settings).
3. In Settings → Team → **Invite**, click **New invite** and send the link to the person you are inviting.

Invite links are:

- **Single-use**: one link invites one person and **expires after 7 days**. You can revoke it at any time.
- **Reachable anywhere**: by default the host is published through the Alma relay, so people outside your network can open the link, with no port forwarding. It needs one sign-in the first time.
- **LAN only**: turn off **Reach from anywhere**, or use **Copy a local link**, and the link only works on the same network.

All team data lives on the organizer's computer. When the organizer stops hosting or shuts down, members show as disconnected and reconnect automatically once hosting resumes.

## Join a team (member)

1. Ask the organizer for an invite link.
2. Open Team, choose **Join with a link** (or Settings → Team → Join a team), paste the link and enter your name.
3. You now see all of the team's channels.

To leave, click **Leave** in Settings → Team.

## Channels

- Every member sees every channel; the organizer adds channels from the channel list.
- A channel can be **archived**: its history stays, new posts stop, and it can be reopened later.
- Messages can carry images (paste or drop them in), reply to a message, and be searched.
- Type `@` to mention a member.

## The team's Alma

You can ask Alma in a channel: write `@alma` in the message, or turn on **Ask Alma** next to the composer. The answer comes from **the Alma on the organizer's computer**, using the organizer's models and API keys.

The organizer decides when it answers members, in Settings → Team → **Team Alma**:

| Mode | Behaviour |
| --- | --- |
| Silent | Never answers a member, not even `@alma`. The organizer can still ask it. |
| On mention (default) | Answers messages containing `@alma`, or that a member asked it to answer. |
| Topics | As above, plus messages that mention one of the topics. One topic per line; members see them as suggestions when typing `@`. |

You can also set:

- **Answers per hour**: limits per member and per channel; leave empty for no limit. The organizer is never limited.
- **Default model**: the model `@alma` uses in team channels. **Automatic** uses the most recently used model.

## Share a chat with the team

Right-click a chat in the sidebar and choose **Share with team**. It appears under the team's **Shared threads**, where members can read it. Right-click again and choose **Stop sharing with team** to take it back.

A chat you have not shared does not exist as far as the team is concerned: members can only reach channels and the chats you explicitly share.
