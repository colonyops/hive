# The pipeline has one owner per data directory

- **Status:** proposed
- **Date:** 2026-11-29

## Context

The producer, the flow engine, the output worker, the scheduler and retention were process singletons by construction only ([architecture](../architecture.md#the-shape)). Nothing stopped a second process on the same data directory, such as a dev build beside the installed app, from running them too. It polled every source again, routed the event log again, and its start marked the first process's running output commands as failed. The Linux D-Bus single-instance check does not cover macOS or a mock mode. The daemon will own the pipeline later ([plan](https://github.com/colonyops/hive/issues/710)), so whichever process runs it needs one rule that works across processes.

## Decision

**The process that holds an flock on `<dataDir>/desktop/pipeline.lock` owns the pipeline. Every other process on that directory only reads.**

- The owner takes the lock before it opens `desktop-pipeline.db` and keeps it until `Close`. It writes its pid into the file, which is advisory and only feeds the non-owner's message.
- Only the owner runs startup compaction and `RecoverInterruptedOutputCommands`. `queries.Open` no longer recovers.
- Only the owner starts the scheduler, the output worker, retention, the flow engine and the producer.
- A non-owner keeps its webhook listener up, because the HTTP API and terminal transport are mounted on it, but answers every delivery with 503. It refuses source refreshes and action runs as `unavailable`, naming the owner's pid. Reads and triage writes work as before, guarded by item revisions.
- `status_get` reports `pipeline.owner` and `pipeline.ownerPid`.

## Consequences

- A second desktop on one data directory shows the owner's inbox but does not ingest, route or run actions. Its feed updates only when it re-reads, because change events are in-process.
- A crashed owner releases the lock with its process, so the next start takes over. The next owner also recovers whatever the crashed one left running.
- The daemon can take the same lock when it owns the pipeline, with no change to this rule.
