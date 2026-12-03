---
icon: lucide/messages-square
description: Search the shared message bus and inspect communication between agents and topics.
---

# Messages

Open **+ > Messages** in the title bar, or find **Open Messages page** in the command palette. The page shows the retained messages in this desktop instance's local Hive database, including [agent messages](../../cli/getting-started/messaging.md) and messages published by [actions](../inbox/actions.md). It does not include message buses on remote servers.

## Browse messages

**Queue** shows messages newest first. Search matches payloads, topics, senders, and session IDs across retained history. Combine it with a topic, an exact sender, or the **Agent inboxes** and **Other topics** filters. Select a message to read its full payload and publication details, or copy the payload.

Each page holds up to 200 messages. Use **Older**, **Newer**, and **Newest** to move through history. **Live** refreshes the newest page every three seconds; older pages stay still. Select **Paused** to stop automatic refresh.

Browsing does not acknowledge messages or change an agent's unread queue. The page does not send, delete, or retry messages.

## View communication

Switch to **Graph** to see who talks to whom on the current page and filters. Agents are amber dots and topics are teal dots; a dot grows with the number of messages it sent or received. A line joins every pair that exchanged messages, and the newest messages travel along their line, with a brighter pass for each one that arrives while you watch. Hover a dot for its sent and received counts, its busiest peers, and its latest message. Click a dot to return to the queue filtered to that agent or topic.

Lines represent publication, not proof of delivery, an active subscription, or a read receipt. The graph covers only the loaded page, not all retained history. Large graphs show only their busiest dots, with the limit stated above the graph. Moving particles are hidden when the system asks for reduced motion.
