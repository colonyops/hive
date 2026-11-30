---
kind: changed
---

**A scheduled chat ends itself with `hive chat end`.** The chat finds the app's own `hive` first on its `PATH`. Breaking: `POST /api/sessions/end` and `HIVE_AGENT_SESSION_END_URL` are gone, and a scheduled chat is told to end itself only when the `hive` command is installed at this version. A scheduled chat that started before the update cannot end itself: close it by hand.
