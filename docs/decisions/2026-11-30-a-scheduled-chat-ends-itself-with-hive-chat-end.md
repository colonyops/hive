# A scheduled chat ends itself with hive chat end

- **Status:** accepted
- **Date:** 2026-11-30

## Context

A scheduled chat ends itself with the token its launch handed it
([a-scheduled-chat-ends-itself-through-a-capability-token-its-launch-handed-it](2026-09-05-a-scheduled-chat-ends-itself-through-a-capability-token-its-launch-handed-it.md)).
That ADR sent the token to `POST /api/sessions/end` on the desktop's loopback
server, through a `curl` the prompt spelled out. When the hive daemon runs the
chats, there is no desktop loopback server to post to, and on a server there
is none at all.

## Decision

**`hive chat end` replaces the route.** It runs the engine operation
`chat.end`, which takes the token, so the CLI reaches whichever process runs
the chats the same way it reaches every other chat operation.
`HIVE_AGENT_SESSION_END_URL` and `POST /api/sessions/end` are gone.

**The launch puts the host's hive first in the chat's PATH.** The export is
part of the command line, not the session's environment, because the login
shell the line runs in rebuilds PATH from the user's profile (and
`path_helper` on macOS) first. A chat then runs the hive its host knows, at
the host's version, whatever the login PATH says.

The token, the grace before the delete, and deleting rather than closing
stand as the earlier ADR records them.

## Consequences

- A host with no usable hive binary does not tell a scheduled chat to end
  itself, as a desktop with the loopback server off did before.
- `hive chat end` reads the token from `HIVE_AGENT_SESSION_TOKEN`, so the
  prompt names a command with no arguments.
- The export is POSIX syntax. A login shell that is not POSIX (fish,
  nushell, csh) gets no prefix, and its chat runs the `hive` its login PATH
  finds.
- A chat also gets `HIVE_DATA_DIR`, so its hive commands reach the data dir
  of the host that launched it, a development instance included.
- `hive chat end` reaches the desktop on its loopback server. With that
  server off, a scheduled chat is not told to end itself, as before.
