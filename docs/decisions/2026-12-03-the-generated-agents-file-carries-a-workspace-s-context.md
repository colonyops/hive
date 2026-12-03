# The generated agents file carries a workspace's context

- **Status:** accepted
- **Date:** 2026-12-03

## Context

A workspace's agent instructions came only from `AGENTS.md`, which the user
authors and Hive never edits
(ADR a-created-workspace-starts-with-an-agents-md-scaffold). The app had no way
to give a workspace standing context (conventions, goals, links) without the
user editing files in the directory. Hive cannot write that context into
`AGENTS.md`: a generated block inside an authored file is the merge model
ADR workspace-directories-are-generated-and-disposable declines.

## Decision

1. **`AGENTS.gen.md` is a generated file.** `agentws.Generate` renders it on
   every open from a Go template embedded in `agentws`
   (`templates/AGENTS.gen.md.tmpl`): Hive's framing of the workspace, then the
   manifest's `context:` under a `## Context` heading when it is set. The
   context is template data and is never parsed as a template.
2. **The context is a manifest key.** `context:` in `agent-workspace.yaml`
   holds the prose the workspace editor writes, as a literal block. This
   deviates on purpose from ADR workspace-directories-are-generated-and-disposable
   §3 ("no `system_prompt` field"): the editor owns the manifest's fields and
   edits them in place, and a second authored file would need its own writer
   and watcher for one string. `AGENTS.md` stays the home for prose a user
   writes by hand.
3. **`AGENTS.md` imports it.** The scaffold and the seeded hive workspace
   carry an `@AGENTS.gen.md` line. When an existing `AGENTS.md` has no import
   outside a code fence, an open adds the line under its title. That line is
   the only edit Hive makes to `AGENTS.md`. Hive does not recreate a deleted
   `AGENTS.md`. `CLAUDE.md` is a copy of `AGENTS.md`. When Hive cannot write
   `AGENTS.md`, `CLAUDE.md` gets the import on its end instead and the open
   reports a problem. With no `AGENTS.md`, `CLAUDE.md` is the bare import. An
   evicted `.AGENTS.md.icloud` still leaves `CLAUDE.md` untouched.
4. **The manifest version is 6.** The migration from 5 changes nothing else.
   A build that predates `context:` then refuses the manifest as newer instead
   of as an unknown key.
5. **The framing moves out of the scaffold.** The scaffold keeps the title, the
   import, and the Purpose section. The framing paragraph is in the template,
   so a change to it reaches every workspace on its next open.

## Consequences

- Claude Code resolves the import. codex and pi do not resolve `@` imports;
  the scaffold tells the agent to read `AGENTS.gen.md`, and a workspace whose
  `AGENTS.md` has no such line gives those agents no context.
- Removing the import from `AGENTS.md` does not opt out: the next open adds
  it back. An empty context leaves only the framing.
- This amends ADR a-created-workspace-starts-with-an-agents-md-scaffold, which
  said nothing regenerates `AGENTS.md`.
