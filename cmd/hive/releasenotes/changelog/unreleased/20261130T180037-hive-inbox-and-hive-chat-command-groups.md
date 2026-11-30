---
kind: added
---

**`hive inbox` and `hive chat` command groups.** `hive inbox list`, `hive inbox item update` and the other inbox and action commands read and triage the Hive Desktop inbox, and `hive chat create`, `start`, `close`, `delete`, `end` and `pin` manage chats. Agent workspaces and their schedules are `hive chat workspace` and `hive chat schedule`. `hive mcp serve` gains `chat_start`, `chat_close`, `chat_delete`, `chat_end`, `inbox_item_update` and `workspace_create`. Breaking: `hive dt inbox`, `feed`, `source`, `action`, `chat`, `workspace` and `schedule` are gone; use `hive inbox` and `hive chat` instead.
