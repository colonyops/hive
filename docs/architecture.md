# Architecture

How Hive Desktop is structured and how it should grow. This is a standing
reference: read it before adding a subsystem, an entrypoint, or an extension
point, and treat the [rules](#rules-for-every-pr) as review criteria.

Companion documents: [`source-pipeline.md`](source-pipeline.md) describes the
pipeline's runtime behaviour; ADRs in [`decisions/`](decisions/) record
individual choices; this document describes the shape everything fits into.

> **Status: partly built.** The dependency rule, the wrapper idiom, and the
> consumer-defined-interface style hold today, and so does the core's shape:
> the `app`/`adapter` split (`cmd/desktop/internal/app/` is the core,
> `cmd/desktop/internal/adapter/wailsui/` holds every Wails service, `cmd/desktop/*.go` is
> `main()` plus build info), the `app.App` facade with one service per
> domain, `app.Error` with its `Kind` vocabulary, the typed `pipeline/events` bus,
> and `context.Context` first on every core method.
>
> Several of those are enforced rather than reviewed: `depguard` fails a core
> package that imports Wails or an adapter, and one rule per shared layer
> fails an import that points up the [layers](#layers-and-the-dependency-rule);
> `forbidigo` fails `application.Get`,
> `context.Background` or an `emit*` helper outside the adapter, `containedctx`
> fails a stored request context, and `mise run desktop:check:bindings` fails a
> service that moved without regenerating its bindings.
>
> The flow engine runs in Go: `internal/hive/pipeline/runtime` owns graph execution,
> `runtime/js` implements the `ScriptRuntime` port with goja, and
> `runtime.Engine` — constructed by `pipeline.Runner` and driven from `App` — runs it: a runner
> per enabled flow, reinstalled on a flows change, draining the log on every
> append (ADRs goja-script-runtime and flow-engine-in-go). The browser engine is gone, and with it the six
> RPCs that existed only to feed it. Flow execution no longer depends on a
> window being open.
>
> Source connectors are declared: `internal/hive/pipeline/sources` holds a registry of
> `connector.Descriptor`s — type, title, pull/push mode, stability, declared
> capabilities, config schema — and `connector.Factory` constructs instances
> where their dependencies live. The producer reads a capability off the
> instance instead of type-asserting for it, and `flow`'s node registry and
> `runtime`'s behaviour registry both derive their source entries from it, so
> adding a connector is a change to `sources/` alone (ADR source-connector-registry). GitHub's
> connector owns its HTTP client end to end (`sources/github/ghclient`) rather
> than sharing a client with the CLI (ADR owned-github-client).
>
> Credentials are keyed by account: `platform/credentials` stores a value per
> `Ref{Provider, Account}` in the OS keychain with a separate index of refs,
> a source node names the account it fetches as, and lookup is generic while
> acquisition stays with the connector. GitHub is one connector among them
> rather than a login — nothing is gated on being connected to it, and
> Settings ▸ Integrations is a projection of the same registry (ADR credential-store).
>
> Desktop configuration is one nested typed schema: startup resolves safe
> defaults, YAML and `HIVE_DESKTOP_*` overrides once, then injects the
> resulting settings and immutable path snapshot. Development state is local to
> each worktree under `.hive-desktop/` (ADR desktop-configuration).
>
> The agent-facing surface is MCP: `cmd/desktop/internal/adapter/mcpsrv` serves the app's
> capabilities as tools over `app.App`, on the loopback API server
> (`cmd/desktop/internal/app/loopback`, on by default, `http.api_port`), apart from the
> webhook listener's port (ADR agent-http-api, ADR the-desktop-api-has-its-own-loopback-listener). It is
> stateless, so it holds nothing between requests and joins no lifecycle, and
> it is unauthenticated behind the loopback bind because it runs nothing a
> caller writes: the one process it starts is the user's shell in a detached
> window of the caller's own Code session, with no command
> (ADR mcp-replaces-the-agent-facing-http-api, ADR a-code-session-is-a-panel-layout-that-the-tree-mirrors-and-tmux-follows). It replaced the REST control surface that preceded it, whose
> routes and generated OpenAPI document are deleted rather than deprecated —
> `tools/list`, inferred from the same Go types the handlers take, is what
> makes it self-describing now. Every tool is a spec in `internal/ops`, and
> `hive dt` builds a CLI command from the same spec (ADR every-operation-is-declared-once-as-a-spec-in-internal-ops-and-each-surface-is-built-from-it).
>
> `cmd/desktop/internal/adapter/httpapi` remains, narrowed to two things that are not an
> agent surface: the Wails frontend's terminal, pop-up-terminal and
> agent-workspace control planes under `/api/terminal/` (token-guarded, because
> each spawns a process), and `/api/status` + `/api/version` as the plain-GET
> liveness probe. The full REST + SSE product surface is still absent.
>
> Terminal mode is the second driving transport: `internal/platform/tmux/control` is a
> transport-free tmux control-mode client with an App-owned lifecycle,
> `app.TerminalsService` is the slug-keyed driving service, `httpapi` carries
> both the REST control plane and the per-session binary WebSocket data plane on
> the same loopback server, and the wailsui `TerminalService` gates the feature
> and bootstraps the webview (ADR terminal-transport). See
> [Terminal sessions](#terminal-sessions).
>
> Agent workspaces are a third driving surface, behind the same terminal
> transport rather than a new one: `internal/hive/chats/agentws` owns a
> generated-and-disposable on-disk root (ADR workspace-directories-are-generated-and-disposable) and drives sessions as tmux
> sessions named `agentws-<terminal id>` — not hive ones, but riding the same
> `tmuxcc.Manager` and tmux stream a hive session's terminal does, which is
> what lets a session survive an app restart (ADR agent-workspace-sessions-are-tmux-sessions). The persisted random terminal id avoids row-id collisions across isolated databases
> (ADR agent-workspace-tmux-sessions-use-persisted-random-ids); its control plane
> rides `httpapi`'s `/api/terminal/` prefix and authenticates per handler
> because it spawns processes too. `internal/hive/chats/mcpcatalog` is the shipped
> MCP server registry it wires workspaces against. See
> [Agent workspaces](#agent-workspaces).
>
> Not yet built: the plugs-managed lifecycle (attempted; blocked on appkit —
> see [Background lifecycle](#background-lifecycle)). New work should move
> toward this shape rather than extending the current one.

## The shape

One headless core, several thin adapters, all in one process.

```text
                    ┌──────────────────────────────┐
   Wails UI ───────►│                              │
   HTTP API ───────►│      cmd/desktop/internal/app (core)     │──► SQLite, GitHub, keychain,
   MCP server ─────►│   no transport, no globals   │    tmux, filesystem
   embedded agent ─►│                              │
                    └──────────────────────────────┘
```

Everything runs inside the desktop binary. The producer, the output worker,
the flow engine, the scheduler and retention run in one process per data
directory: the one that holds the flock on `<dataDir>/desktop/pipeline.lock`
(ADR the-pipeline-has-one-owner-per-data-directory). `pipeline.Claim` takes
the lock right after the database opens, and the claim is released after the
database closes. `pipeline.Runner` runs the work, and `App` runs one Runner
in-process. A second process on the
same directory only reads; running them twice would double-poll sources and
re-execute actions. Adapters are in-process callers of the same `App`, not
clients over a wire.

The hive daemon can own the pipeline too. With `experimental.daemon` on in
`config.yaml` it tries the lock before its first Hello answers, on each claims
tick and after a config reload, and while it holds the lock
it builds what `App` builds, through the same code (`pipeline.Connectors`,
`pipeline.OpenActions` and `OpenFlows`, `chats.OpenWorkspaces`, the Runner,
the webhook listener on the saved `http.port`, `chats.Service` on its own tmux
control manager), and lists `pipeline` and `chats` in Hello. It never takes
the lock while a live desktop from before the lock runs, which it reads from
`endpoint.json`: a desktop that takes the lock writes `"pipeline": "owner"`
there. With the flag off it hosts nothing and closes what it hosts, because a
desktop with the flag off never becomes its client.

With the flag on, the desktop is the daemon's pipeline client (ADR
with-experimental-daemon-on-the-hive-daemon-owns-the-pipeline-and-hive-desktop-is-its-client).
`App.New` says Hello, which spawns the daemon, before `pipeline.Claim`, so the
daemon gets the free lock. `App.PipelineClient` holds while the lock holder is
the daemon's pid. A client reads and writes rows in the shared store itself
and sends only what a reader refuses to the daemon: a source refresh through
`source.refresh` and an action run through `DaemonService.InvokeAction`, a
desktop-only RPC with no MCP or CLI operation. `DaemonService.Watch` streams
the hosted pipeline's bus events (the set in
`internal/hive/pipeline/events/relay.go`); the client's relay
(`pipeline_relay.go`) publishes them on its own bus and delivers each
`NotificationRequested` through its own gate. A client leaves the webhook
port to the daemon. It still waits for the lock, so when the daemon stops the
desktop takes over, starts its webhook listener and rewrites `endpoint.json`
(`Runner.OnTakeover`).

A server's chats reach the desktop through `DaemonService.ChatCall`, a second
desktop-only RPC. It carries one `chats.Backend` method (a name and its JSON)
to the chats the server's daemon hosts; `internal/hive/chats/chatwire` holds
the one method table both ends read, and `daemonclient.Client.Chats` is the
remote `Backend`. It edits workspace grants and the MCP catalogue, so no MCP
tool or CLI command maps to it (ADR a-workspace-declares-its-own-authority).
A process that runs as the user can still dial the socket, as it can edit
the workspace files themselves; the socket's mode is the boundary (ADR
hive-desktop-reaches-a-server-s-chats-through-one-desktop-only-chatcall-rpc).

`hive` (the CLI/TUI in `cmd/hive`) is the other program in the same
repository. Both run on the hive engine under `internal/`. The CLI does
not import the desktop. The desktop imports one CLI package, `cmd/hive/cli`,
because its executable runs the CLI when invoked as `hive` (ADR hive-desktop-s-executable-runs-the-hive-cli-when-invoked-as-hive). When this document says "CLI", it means `hive dt`: the
hive CLI's commands for the desktop's operations, built from the same specs
the desktop mounts (ADR every-operation-is-declared-once-as-a-spec-in-internal-ops-and-each-surface-is-built-from-it).

### Named patterns

Each row is a canonical pattern name plus the local rule that specialises it.
The name is there so the shape can be recognised and reused without deriving
it; the rule is there because the name alone never determines the constraint
that actually matters here. **Use these names in code review, commit messages,
and doc comments** — a pattern that is named consistently gets built
consistently.

Provenance is marked where it helps: (GoF) Gang of Four, (DDD)
Domain-Driven Design, (Go) an idiom specific to the language.

**Structure — how the app is divided**

| Pattern | Where it applies | The rule here |
| --- | --- | --- |
| **Ports & Adapters** / Hexagonal | the `app` ↔ `adapter` boundary | Driven ports (core → outside) get an interface defined in `app`. Driving ports (outside → core) get **no interface** — adapters depend on concrete types. See [the Go amendment](#the-go-amendment-to-hexagonal). |
| **Facade** (GoF) — as Application Service | `app.App` | One entry point aggregating per-domain services, so a caller never cherry-picks raw dependencies. Mirrors the CLI's `cmd/hive/internal/app/app.go`: *"App is the central entry point for all hive operations."* |
| **Store** (Repository, PoEAA) | `pipeline/store/stores`, one type per persisted **aggregate root** | One aggregate's persistence behind hand-written domain types; it publishes nothing and knows nothing about `app.Error`. The placement rules and the transaction contract are in [Stores and services](#stores-and-services). |
| **Adapter** (GoF) | `wailsui`, `httpapi`, `mcpsrv` | A bound method builds a request and calls a service. More than ~5 lines of logic means it belongs in `app`. Transport vocabulary — status codes, exit codes, wire encodings — stops here. |
| **Error chain** (httpkit `errchain`) | every HTTP surface: `httpapi`, devserver control | Handlers are `func(w, r) error` behind one `internal/web/mid.Errors` middleware that maps error types to responses exactly once — no handler writes a status inline. Input enters only through `internal/web/extractors` (`Body` decode + the struct's criterio `Validate`). Per-resource `ctrl_*.go` files, routes registered in one place. See ADR http-handler-conventions. |
| **Operation catalog** | `internal/ops`, `mcpsrv`, `cmd/hive/internal/opscli` | An operation is one `ops.Spec[In]` in `internal/ops/<toolset>`: a noun-first name, owner, effect, toolset, typed input, typed constraints and guidance. `mcpsrv` mounts each spec with `mcpops.Mount` and a thin handler into `App`, which may supply the output type; `opscli` builds a CLI command from the same spec: below a namespace, each word of the resource a nested group, then the verb (`diff_review.put` is `hive dt diff review put`; ADR generated-cli-commands-nest-each-word-of-an-operation-s-resource-as-a-group-below-a-namespace). Input schemas are *inferred from the spec's input type*, never hand-written, so a tool cannot advertise a field its handler does not accept. Tests fail when a spec is missing from `catalog.All()`, when a server does not serve exactly its catalog tools, and when an op has no command (ADR every-operation-is-declared-once-as-a-spec-in-internal-ops-and-each-surface-is-built-from-it). An *engine* operation (`Owner: ops.OwnerEngine`) has its handler in `internal/hive/engineops` instead: the desktop mounts that table, and the CLI runs it in-process with no desktop, or on a server's daemon, which serves the same table over MCP at `/mcp` beside its Connect services (ADR the-daemon-serves-engine-operations-over-mcp-on-its-socket-and-hello-carries-the-catalog-version), below the `hc`, `msg`, `todo`, `drive`, `session`, `inbox` or `chat` group a table in `cmd/hive` maps its resource to (`task_comment.create` is `hive hc comment create`, `schedule.put` is `hive chat schedule put`; ADR engine-operations-run-from-one-handler-table-that-the-desktop-mounts-and-the-hive-cli-calls-in-process). The inbox, action-read, agent workspace, schedule and chat operations are engine operations that run on a *host* rather than on `hive.Engine`: their handlers call `inboxapi.API` and `chatapi.API` through `engineops.Hosts`. The process that owns the pipeline and runs the chats passes `inboxapi.NewLocal` and `chatapi.NewLocal` over its own pipeline and chats (the desktop: `App.InboxAPI`, `App.ChatsAPI`; the daemon: its pipeline host). The CLI and `hive mcp serve` pass `pipelineHosts`: `NewDaemon` when the local daemon's Hello lists the capability, and otherwise `NewDesktopForward`, which calls the same tool on the running desktop. They ask on every call, because the owner can change. A process with no host answers `unavailable`. A chat's scope follows the same `Owner` field: the daemon writes a chat's hive MCP entries with the toolsets that hold an engine operation and `hive mcp serve --engine-only`, which drops the desktop operations and runs the rest on its own engine, so a chat the daemon starts, on a laptop or a server, gets no desktop tool; a chat the desktop starts keeps its catalogue (ADR a-chat-the-hive-daemon-starts-gets-the-engine-owned-tools-only). In the CLI, a chat operation's `id` may be `<server>:<id>`, which picks the server as a qualified caller does. A store type whose `jsonschema` tags were written for the OpenAPI reflector cannot be a tool's input or output type: the SDK's inferrer rejects a `WORD=`-prefixed tag, and `json.RawMessage` infers as an array. Declare an adapter-local type and convert at the seam. Three contracts hold across the whole surface, because an agent has no UI to disambiguate from: an id that resolves to nothing is `not_found` and never an empty collection; a mutation's answer is never a constant, so a caller can tell it happened; and a field whose size the *source* decides — an item payload, an event detail, a dry run's messages — is behind a `detail` argument that defaults to omitting it, with the level echoed on the answer. See ADR mcp-replaces-the-agent-facing-http-api. |
| **Data-plane mount** | streaming surfaces on the loopback server: the terminal WebSocket | A surface that streams bytes is a raw `http.Handler` mounted at its own prefix via `App.MountAPI` — never a row in the errchain operations table, which cannot frame a hijacked socket. Its request/response half stays REST on `httpapi`; only what needs latency or backpressure rides the socket. It authenticates itself if it must, because the errchain surface around it is deliberately unauthenticated. See ADR terminal-transport. |
| **Shared Kernel** (DDD) | `internal/`, the hive engine | One model both programs run on. `app` calls `hive.Engine` and its services directly, and domain types (`session.Session`, `hc.Item`) may appear in any `app` signature. Where a transport needs another shape, the adapter converts (`wailsui`, `mcpsrv`), never `app`. A change here changes both programs, and CI builds and tests both. See [Layers and the dependency rule](#layers-and-the-dependency-rule) and ADR both-programs-run-on-one-layered-hive-engine. |

**Behaviour — how variation is handled**

| Pattern | Where it applies | The rule here |
| --- | --- | --- |
| **Strategy** (GoF) | action executors, event delivery, script runtimes | One implementation per variant behind one interface, selected by a registry lookup — never a `switch` that grows a case per type. For event delivery the strategy is *constructed*, not an enum: `events.Coalesce()` / `events.Buffer(n)`, so "coalesce with a queue size" is unrepresentable rather than merely wrong. |
| **Command** (GoF) | action dispatch | An `output_command` row is the durable identity, state, and diagnostics for one item action. Automatic rows carry replayable payloads; manual inputs stay process-local and interrupted manual runs never replay. The non-rerun `UNIQUE (action_id, key)` index and active-command partial index prevent an already-run or concurrent action from re-firing -- treat both as load-bearing. Attempts execute only under token-guarded claims (ADR action-commands-use-durable-claims-and-bounded-dispatch-lanes). An attempt of an `actions.yml` action writes its ordered line log through the `RunLog` on its execution context; an executor never opens its own log (ADR action-runs-keep-a-line-log-written-through-the-execution-context). |
| **Registry** | the [extension points](#extension-points) | An explicit map keyed by a type string, declared in one file, with per-type config carrying its own `Validate`. Never `init()` self-registration — `gochecknoinits` is enabled. A registry used for enumeration (the operation catalog, which MCP tool listing and CLI generation both walk) carries *metadata only*, never dispatch. |
| **Factory Method** (GoF) | node config decoding, connector instances | The registry stores a constructor, not an instance. `func() NodeConfig` must return a **distinct** value per call because the decoder mutates it in place. For connectors, a `Descriptor` (schema, capabilities, stability) is what gets registered; instances are constructed per-use from parsed config. |
| **Observer** (GoF) — typed and payload-carrying | core → adapters | Core events carry payloads and each subscriber declares a delivery policy. The Wails adapter degrades them to wake-up signals; **the core never does**, because an MCP client cannot cheaply "re-read the service" and a streaming consumer needs the delta. |
| **Declared capabilities** | connectors, any pluggable type | A type states what it supports. Never `if s, ok := x.(Backfiller)` — sniffing hides capability from the editor, the docs, and an LLM, all of which need to know before calling. |
| **Unit of Work** (PoEAA) | operations spanning two domains | The transaction is ambient on the `context`, not a parameter threaded through every signature. A store method begins `db := db.Ctx(ctx)` and thereby joins whatever transaction is already open; `WithinTx` **joins** an ambient transaction rather than nesting, because SQLite has none and a second `BEGIN IMMEDIATE` deadlocks against the first. Only the outermost caller commits. The contract holds for each database on its own: `hive.db` and `desktop-pipeline.db` each have `Ctx` and `WithinTx`, a transaction is ambient only for the pool that opened it, and no unit of work spans both. |

**Modelling and Go idiom**

| Pattern | Where it applies | The rule here |
| --- | --- | --- |
| **Value Object** (DDD) | `Ref{Provider, Account}`, `Sink` | Immutable, compared by value, self-validating, no identity of its own. A credential reference is a `Ref`, never a bare string. Credential *values* are plain strings — see [Credentials](#credentials). |
| **Consumer-defined interfaces** (Go) | every dependency edge | The interface belongs to the package that *uses* it, not the one that implements it. Keep it to the methods actually called. House style: `ingest.Appender`, `OutputCommandStore`, `FlowLister`, `flow.Refs`. Never define an interface "for mocking" on the implementor side. |
| **Single declaration, many consumers** | node and action types, later connector config | One Go declaration — schema plus prose — feeds the editor form, the node drawer, and an LLM. A bijection test fails if a registered type has no doc. ADR go-owned-llm-prompts. This is the pattern every new extension point should extend. |
| **Typed errors, mapped once per adapter** | every boundary | Core returns an error carrying a `Kind`; each adapter maps `Kind` to its own vocabulary exactly once. Nothing anywhere matches on error *text*. |
| **Options struct** (Go) | store and subsystem constructors | `queries.DefaultOpenOptions()`, `stores.Options{Logger: …}`. A new optional dependency is a field on the options struct, not a new constructor. |
| **One owner per data directory** | producer, output worker, flow engine, scheduler, retention | Constructed once by `pipeline.Runner`, which `App` or the daemon's pipeline host builds and injects, and started only by the process that holds `pipeline.lock` (ADR the-pipeline-has-one-owner-per-data-directory). Deliberately **not** GoF Singleton: no global access point and no lazy self-construction — the constraint is "exactly one runs", not "anyone can reach it". Two would double-poll sources and re-execute actions. |

### Which pattern governs what

An agent adding a feature should be able to find its shape here without
reading the whole document. Left column is what you are building; right
column is the section that specifies it.

| Building… | Patterns that govern it | Specified in |
| --- | --- | --- |
| A new **node type** | Registry, Factory Method, Single declaration | [Extension points](#extension-points) |
| A new **action type** | Registry, Command, Strategy (the `Executor`) | [Extension points](#extension-points) |
| A new **source connector** | Factory Method (`Descriptor` → instance), Declared capabilities, Value Object (credential `Ref`) | [Source connectors](#source-connectors) |
| A new **MCP server type** | Registry, Single declaration (`Descriptor` + `mcpcatalog/docs/<type>.md`) | [Extension points](#extension-points) |
| A new **script language** | Strategy behind the `ScriptRuntime` port, Registry | [Script nodes](#script-nodes) |
| A new **bound method / RPC** | Facade, Adapter, Typed errors | [Placement rules](#placement-rules), rules 1–4 |
| A new **HTTP, MCP or CLI surface** | Adapter, Ports & Adapters (driving side — no interface) | [The Go amendment](#the-go-amendment-to-hexagonal) |
| A new **agent capability** | Operation catalog — one spec in `internal/ops/<toolset>` and one `mcpops.Mount` line with a thin `App` call; the `hive dt` command follows. An engine capability is one spec and one `bind` line in `engineops.Handlers.Ops()` (a `hosted` line and an `inboxapi` or `chatapi` method for an inbox or chat one); the `hive <resource> <verb>` command and the desktop tool follow | ADR every-operation-is-declared-once-as-a-spec-in-internal-ops-and-each-surface-is-built-from-it, ADR engine-operations-run-from-one-handler-table-that-the-desktop-mounts-and-the-hive-cli-calls-in-process |
| A new **HTTP endpoint** | Error chain — `errchain` handler, `internal/web/extractors` input, `ctrl_*.go` + routes in one place. Only for the frontend's own transport: an agent capability is a tool | ADR http-handler-conventions, ADR mcp-replaces-the-agent-facing-http-api |
| A new **streaming endpoint** (WebSocket/SSE) | Data-plane mount — raw handler at its own prefix, REST control plane beside it | [Terminal sessions](#terminal-sessions), ADR terminal-transport |
| A new **event** | Observer — payload in core, degraded to a wake-up in `wailsui` | [Events](#events) |
| A new **background subsystem** | One owner per data directory, App-owned lifecycle (plugs once unblocked) | [Background lifecycle](#background-lifecycle) |
| A new **metric, span, or log field** | Package-level instrument via `platform/observe` against the global provider; bounded attributes only; a span is a trigger or a wait; the SDK stays in `app/telemetry` | [Telemetry](#telemetry), ADR a-span-is-a-trigger-or-a-wait-and-its-count-per-trigger-is-bounded-by-configuration |
| A new **scheduled/recurring launch** | Registry-free, One owner per data directory, App-owned lifecycle, Consumer-defined interfaces, Store | [Scheduled chats](#scheduled-chats), ADR scheduled-chats-are-declared-in-the-workspace-manifest-and-their-run-state-lives-in-sqlite |
| A new **app mode** | Closed union over sibling active flags — never an `else` branch | [App modes](#app-modes) |
| A new **persisted field** | Config-vs-data boundary; Value Object for anything secret-bearing. A secret-bearing field holds an `internal/platform/secrets` reference, never a value | [Config versus data](#config-versus-data), [Credentials](#credentials) |
| A new **persisted entity** | Store, Unit of Work, Options struct, Consumer-defined interface | [Stores and services](#stores-and-services) |
| An operation **spanning two domains** | Unit of Work — `db.Ctx(ctx)` to join the ambient transaction, never a second one | [Config versus data](#config-versus-data) |
| A new **dependency on something outside** | Consumer-defined interface in the package that calls it | [Layers and the dependency rule](#layers-and-the-dependency-rule) |
| Anything touching a **shared `internal/` package** | Shared Kernel — put it in the layer its path names, import only downward, change it with the CLI in mind | [Layers and the dependency rule](#layers-and-the-dependency-rule) |
| A new **outbound HTTP call from a source** | `sources/sourcehttp` over `appkit/httpclient` — never a bespoke client | [Source HTTP](#source-http) |
| A new **command the app spawns on the user's behalf** | Resolved environment — `execenv` supplies `Cmd.Env` and resolves the binary; never the inherited PATH, and never a login shell in place of it | [Subprocess environment](#subprocess-environment) |
| A change to the **external Hive config** | In-place `yaml.Node` edit through `internal/config`'s writer; `hive.Engine.Reload` so the running process sees it | [The external Hive config](#the-external-hive-config) |
| A **breaking config schema change** | Forward-only YAML migration runner (per-file `version:`, comment-not-preserving rewrite, backup under StateDir) | [Config versus data](#config-versus-data), ADR yaml-config-migration |

If what you are building is not on this list, it is probably a service method
on `App` — see [Placement rules](#placement-rules).

### The Go amendment to hexagonal

Go's own guidance is that [interfaces belong in the package that *uses*
them](https://go.dev/wiki/CodeReviewComments#interfaces). Applied to the two
port kinds, that splits:

- **Driven ports** (core → outside: stores, HTTP clients, keychain, notifier,
  script runtimes) — interfaces **defined in `app`**, because `app` is the
  consumer. Implementations live in adapters or infrastructure packages and
  satisfy them structurally.
- **Driving ports** (outside → core: Wails, HTTP, MCP) — **no interface**.
  Adapters depend on `*app.App` and the concrete service types directly.

There is no `type FlowService interface` in this codebase. If one appears,
something has gone wrong.

### What we deliberately do not do

- **No command bus / mediator.** Handlers are concrete fields on `App`;
  dispatch is a direct method call so it stays type-safe and traceable. If a
  registry is needed to enumerate operations (MCP tool listing, CLI
  generation), it carries *metadata only* — never dispatch.
- **No `core/` + `adapters/` + `ports/` taxonomy inside the core.** Packages
  under `app/` are named for their domain (`flow`, `inbox`, `ingest`), not
  their layer.
- **No dynamically loaded plugins.** No `.so`, no out-of-process gRPC
  plugins. Extension points are compile-time registries. Revisit only if a
  third party needs to ship a connector.
- **No interfaces "for mocking" on the implementor side.** Define the narrow
  interface where it is consumed; the concrete type satisfies it for free.

## Layers and the dependency rule

```text
desktop adapter/*  ──►  desktop app/*        cmd/hive/internal/*     programs
                             │                     │
                             └──────────┬──────────┘
                                        ▼
                                  internal/hive                        engine
                                        ▼
            internal/platform    internal/store    internal/config     drivers, hive.db, config
                                        ▼
                                 internal/domain                       models and ports
                                        ▼
                                      pkg/                             kit
```

Dependencies point down. A program may import any shared layer except the
stores, not only the engine: the desktop needs `platform/tmux/control` for terminal streaming and
`platform/sqlite` for its own database. Nothing in `internal/` imports a
program. Go's `internal` visibility keeps `cmd/hive/internal` and
`cmd/desktop/internal`, and `cmd/drive-server/internal` apart.
`cli-no-desktop-deps` keeps the CLI off the desktop's dependencies, and
`drive-server-no-program-deps` keeps the drive server off both programs, the
Wails runtime, and the terminal UI libraries (ADR
hive-drive-server-is-a-multi-tenant-program-with-one-sqlite-database-per-user).

`internal/` is the hive engine both programs run on (ADR
both-programs-run-on-one-layered-hive-engine). A package's path names its
layer, and one `depguard` rule per layer matches the path, so a new package
needs no lint edit:

| Layer | Path | Holds | May import | Rule |
| --- | --- | --- | --- | --- |
| Kit | `pkg/` | Hive-agnostic helpers: `atomicfile`, `executil`, `pathutil`, `tmpl`, `buildinfo` | stdlib, third party except charm and Wails | `kit-is-hive-agnostic` |
| Domain | `internal/domain/` | Models, rules, enums, sentinel errors, and the ports the engine needs. No I/O, no config | `pkg/`, other `domain/*` | `domain-is-pure` |
| Platform | `internal/platform/` | Drivers for one outside system each: git, tmux, SQLite, process inspection, the login-shell environment, credentials, secrets, the OTel API, the directory-tree file watcher (`fswatch`) | `pkg/`, `domain/`, other `platform/*` | `platform-is-a-driver` |
| Store | `internal/store/` | `hive.db`: sqlc output, migrations, one store per aggregate | `pkg/`, `domain/`, `platform/sqlite` | `store-is-persistence` |
| Config | `internal/config/` | The engine sections of `config.yaml`: load, validate, the comment-preserving writer | `pkg/`, `domain/` | `config-is-data` |
| Operations | `internal/ops/` | The operation catalog: one spec per operation, grouped by toolset, plus the MCP binder `mcpops` | `pkg/`, `domain/`, `platform/observe`, other `ops/*` | `ops-is-a-contract` |
| Web | `internal/web/` | Shared HTTP plumbing every program's HTTP surface uses: the error wire shape, `mid/` middleware, `extractors/` input decoding | everything except `hive/` and `store/` | `web-is-plumbing` |
| Engine | `internal/hive/` | One subpackage per application service (`drive` owns the document tree under the context root), the event bus, and `hive.Engine`, which composes them | everything above | |
| Pipeline | `internal/hive/pipeline/` | The inbox pipeline's own module: `desktop-pipeline.db` (`store/`), `settings.yaml` (`settings/`), the Runner and its lock, the pipeline bus, the producer (`ingest/`), the flow engine (`runtime/`), the output worker (`dispatch/`), the flow schema (`flow/`), the actions catalog (`actions/`), the source connectors and their registry (`sources/`), and the leaves the connectors share. It keeps its own store and settings, so `store-is-persistence` and `config-is-data` do not apply to it, and the desktop may import it | everything the engine may import | |
| Chats | `internal/hive/chats/` | The chat backend: agent workspaces (`agentws/`), schedules (`schedule/`), the shipped MCP catalog (`mcpcatalog/`), skills and prompts. It persists through the pipeline's store. `chats.Service` launches, resumes, ends and lists chats on a `Terminals` port and never attaches; the desktop's `AgentWorkspacesService` attaches panes, resizes them, reads their screens, and hands everything else to it | everything the engine may import, and `pipeline/` | |
| Engine consumers | `internal/hive/sessionapi`, `daemon`, `daemon/daemonpath`, `daemonclient`, `servers`, `hivetest` | Code both programs share that runs on a whole `hive.Engine`: the session API over the engine or over RPC, the hive daemon that serves it and can host the pipeline and the chats, the socket and lock paths a client finds it by, the fleet of the local session API and each remote server, and the engine test fakes | everything above, including the engine root | |
| Programs | `cmd/hive/internal/`, `cmd/desktop/internal/`, `cmd/drive-server/internal/` | Input, rendering, program-only features, program-only config | any shared layer except the stores, their own tree | `core`, `programs-use-services`, `cli-no-desktop-deps`, `desktop-no-cli-deps`, `drive-server-no-program-deps` |

`shared-surface-free` keeps charm, Wails and both programs out of all of
`internal/`.

The engine takes its drivers as `hive.Ports` and builds the config-derived
services on `New` and on each `Reload`. Engine subpackages never import the
engine root, so the root composes them without a cycle. Engine consumers are
the exception: they take a built `hive.Engine` (or a `hive.Runtime`) and wrap
or serve it, so they import the root, and the root never imports them. A
package belongs there only when the engine has no reason to call it. A service declares
the ports it consumes, and `platform` and `store` satisfy them structurally,
the [Go amendment](#the-go-amendment-to-hexagonal) applied to the engine.

`hive.StartRuntime` is the one startup path for the engine, and both
programs call it. The returned `hive.Runtime` owns what lives for the whole
process: `hive.db`, the event bus and its goroutine, the engine, and the KV
sweep. The program supplies the rest as `hive.Ports` (executor, multiplexer,
pane source, logger, data dir, output styler and streams, credentials) and
keeps its own tmux, environment, and output adapters. A failed startup step
closes what the earlier steps opened. `Runtime.Close` is idempotent: it stops
the drive watcher, cancels and joins the bus and the sweep, and only then
closes `hive.db`. A config reload goes through `Engine().Reload` and keeps
every runtime resource. A new database-bound shared service or background job
belongs in the engine or the runtime, never in one program's composition
root. The CLI does not start the runtime for shell completion or `hive init`.

Loggers are passed down, never global: depguard denies the zerolog global
logger in the whole module, because no program assigns it. A `zerolog.Logger`
is the first parameter of what takes one, or the second after a
`context.Context`. Both programs build their root logger with
`logutils.NewRoot`, the one construction point for the shared output contract,
and default to `<hive-data-dir>/hive.log`. Each composition root picks its
sinks and hooks in `logutils.Options`, and decides whether a log file it
cannot open is fatal: `NewRoot` returns the error beside a logger over the
remaining sinks. The file rotates at 10 MiB and keeps three backups; every hive process appends to it, so rotation runs under a file lock and a writer reopens the path when another process rotated it (ADR [hive-log-rotates-by-size-under-a-file-lock-shared-by-every-hive-process](decisions/2026-10-10-hive-log-rotates-by-size-under-a-file-lock-shared-by-every-hive-process.md)). The roots inject `hive-cli` or `hive-desktop`, which the root
logger carries as `service_name` so a reader can split the shared stream. A component labels the logger it is given
with `logutils.Component`, which adds `cmp=<name>`, so one filter narrows a log
to one component. The engine and the programs hand out a logger with no `cmp`
label, because zerolog appends fields and a second label would repeat the key.

The desktop webview logs into the same stream. Frontend code logs through
`createLogger(name)` in `src/lib/log.ts`, never `console`, and a global
catcher sends uncaught errors, unhandled rejections, and Vue errors the same
way. Entries cross one binding in batches and the core writes them through the
root logger as `cmp=webview.<name>`, bounded and rate-limited. Wails' own
system log is the root logger too, through `zerolog.NewSlogHandler`
(ADR [webview-logs-and-uncaught-errors-are-written-to-hive-log-through-the-root-logger](decisions/2026-10-10-webview-logs-and-uncaught-errors-are-written-to-hive-log-through-the-root-logger.md)).

Inside the desktop, `adapter` imports `app` and `app` imports the shared
layers; `app` never imports `adapter`, Wails, or any transport package. An
`app` package that needs something from the outside declares an interface and
takes it as a constructor parameter. Domain types cross freely into `app`
signatures. Where a transport needs a different shape (camelCase JSON, a
narrower tool schema) the adapter converts. A projection `app` builds itself
(`SessionRisk`, `ItemSessionView`, `ActionRunView`) has one definition, with
camelCase `json` tags, and the adapters return it as is; only a domain type
gets an adapter copy, because its own tags are the CLI's JSON contract.

A change the desktop needs in a shared package is made there, in the same PR,
with the CLI in mind. A program reaches `hive.db` state through a
`hive.Engine` accessor, which returns a service or, where a service would add
no policy, the domain port. `programs-use-services` denies `internal/store` to
production program code; the handle (`store/db`) and the migration runner
(`store/migrate`) stay allowed.

## Directory structure

```text
cmd/hive/                         # the hive CLI/TUI
  releasenotes/                   # the CLI's embedded changelog
  internal/                       # CLI-only: app/ (composition root over
                                  #   hive.Engine), config/ (the CLI sections of
                                  #   config.yaml), commands/, tui/, action/,
                                  #   theme/, plugins/, sources/
cmd/tools/                        # repo-wide tooling: adr, release
web/packages/ui/                  # @hive/ui: theme, base CSS, and UI primitives
                                  #   shared by the desktop frontend and web UIs
                                  #   (Shared frontend package)
package.json  package-lock.json   # the repo-root npm workspace
main.go  go.mod                   # one module for every program

cmd/drive-server/                 # Hive Drive Server: `hive-drive-server`, the shared-document server
  main.go                         # urfave/cli root: serve
  tasks.toml                      # the drive-server:* mise tasks
  dev/drive-server.yaml           # the dev policy set `drive-server:dev` loads
  frontend/                       # the embedded Vue SPA
  internal/
    config/                       # Config, Policy, Size: env, flags, and drive-server.yaml
    app/                          # composition root: the appkit/plugs manager
    core/                         # accounts, sign-in, tokens, documents, shares, comments
    live/                         # the in-memory hub: document streams and presence
    store/                        # control/ (control.db), userdb/ (users/<id>.db)
    httpapi/                      # ServeMux routes over httpkit errchain and internal/web/mid
    guard/                        # rate limits and client IP
    mail/                         # the SMTP sender and the outbox

cmd/desktop/                      # Wails app package — stays `main`, stays here
  main.go                         # bootstrap → build App → mount adapters → run
  buildinfo.go                    # version/commit/channel
  tasks.toml                      # the desktop:* mise tasks
  devtools/                       # dev settings → Wails/Vite environment bridge
  devserver/                      # the dev GitHub proxy and event simulator
  releasenotes/                   # the desktop's embedded changelog
  build/  e2e/  frontend/  grafana/  scripts/
    frontend/src/stores/          # shared frontend state, one defineStore per
                                  #   file (frontend/src/stores/README.md)
    frontend/src/pipeline/
      nodes/*/                    # config.ts, editor.vue, index.ts — editor only.
                                  #   Help text is NOT here; it comes from the Go
                                  #   schema package via the @nodedocs alias.
      lib/  fields/               # canvas and form primitives

cmd/desktop/internal/
  devproxy/                       # the address-and-health contract devserver and devtools share
  app/                            # THE CORE. No Wails, no transport, no globals.
    app.go                        # App facade
    errors.go                     # Error{Kind, Msg, Err}; Kind enum
    inbox_service.go              # item queries, triage, action-item decoding
                                  #   over store/ — no separate inbox/ package
    fonts/                        # the installed-family scan the app and
                                  #   terminal font pickers read — every family
                                  #   plus the fixed-pitch subset, one cached
                                  #   pass (ADRs terminal-typography-is-configurable,
                                  #   the-app-s-faces-are-picked-from-installed-fonts-not-from-a-bundled-set)
    hivewatch/                    # the poller for hive.db state another process writes
    loopback/                     # the loopback API server: httpapi, mcpsrv, terminal
                                  #   streams, pprof, metrics on http.api_port
    applets/                      # applet.yaml, catalog, built-ins, the window.hive script
    hiveconf/                     # reads the external Hive config back as
                                  #   written, not merged; writes go through
                                  #   internal/config
    ptyterm/                      # ephemeral terminals: a PTY and the process on
                                  #   the far end, id-keyed, dying with the app —
                                  #   what the pop-up runs on (ADR ephemeral-popup-terminals)
    perf/                         # UI performance spans -> a size-capped JSONL
                                  #   file; development-gated, no aggregation
                                  #   and no dependencies (ADR ui-performance-spans-are-recorded-to-jsonl).
                                  #   The terminal's probes and scenarios sit in
                                  #   the frontend and cmd/tools/perfreport reads
                                  #   the file (ADR terminal-performance-is-measured-by-scenarios-that-run-inside-the-page)
    telemetry/                    # the app's own metrics, logs and traces over
                                  #   OTLP, profiles over Pyroscope, and the local
                                  #   /metrics scrape; the only package that
                                  #   imports either telemetry SDK and owns their
                                  #   process-wide lifecycle

  adapter/                        # driving adapters, all in-process
    wailsui/                      # Wails service structs; the only Wails imports
      events.go                   # bus subscriber → Emit, per-event delivery policy
      windowservice.go  tray.go  focusstate.go  updater.go  notify.go
      terminalservice.go          # Available + Endpoint: the terminal's gate and
                                  #   webview bootstrap (ADR terminal-transport)
      e2e/                        # state-reset and smoke middleware
    httpapi/                      # Mounted via ServeHTTP at a Route on the
                                  #   loopback API server, apart from the webhook
                                  #   listener (ADR the-desktop-api-has-its-own-loopback-listener), in the errchain
                                  #   shape (ADR http-handler-conventions): routes.go + ctrl_*.go per
                                  #   resource, one operations table backing the
                                  #   mux. NOT an agent surface — that moved to
                                  #   mcpsrv (ADR mcp-replaces-the-agent-facing-http-api). What is left: the terminal
                                  #   control plane as rows on that table, its
                                  #   per-session WebSocket data plane as a separate
                                  #   raw mount (ADR terminal-transport), the agent-workspace
                                  #   control plane under the same /api/terminal/
                                  #   prefix authenticating per handler because it
                                  #   spawns processes too (ADR a-workspace-declares-its-own-authority), and
                                  #   /api/status + /api/version as the plain-GET
                                  #   liveness probe
    mcpsrv/                       # THE AGENT SURFACE: tools over App, served over
                                  #   Streamable HTTP at /mcp on that same loopback
                                  #   server (ADR mcp-replaces-the-agent-facing-http-api). tools.go mounts
                                  #   the catalog specs of internal/ops; tool_*.go
                                  #   per domain hold outputs and thin App calls;
                                  #   errors.go maps app.Kind once. Stateless, so
                                  #   no session outlives a request and there is no
                                  #   lifecycle to unwind; unauthenticated behind
                                  #   the loopback bind because nothing here runs
                                  #   a command a caller writes

pkg/                              # kit: hive-agnostic helpers (atomicfile,
                                  #   executil, pathutil, tmpl, buildinfo, ...)

internal/                         # the hive engine both programs run on (see
                                  #   Layers and the dependency rule)
  domain/                         # pure models and ports: session, hc,
                                  #   messaging, terminal (+ assess/, status/,
                                  #   content/), multiplexer, agent (the one
                                  #   agent catalog), kv, todo, notify, review,
                                  #   validate
  platform/                       # drivers, one outside system each
    git/  workspace/              #   git commands; repository scan + fsnotify
    tmux/                         #   exec/ (tmuxexec, one-shot commands),
                                  #   status/ (tmuxstatus, pane status source),
                                  #   control/ (tmuxcc, the control-mode client:
                                  #   line framer, command FIFO, %output decode,
                                  #   one client per slug, fan-out broker — no
                                  #   transport, no UI), bin/ (tmuxbin, where the
                                  #   binary is: paths.tmux, then PATH, then
                                  #   package prefixes; ADR tmux-discovery)
    fswatch/                      #   one fsnotify watch per directory, re-walked
                                  #   on directory create, debounced to changed
                                  #   directories; Change{Dirs}, Changes(),
                                  #   Close() are the backend-neutral contract
    proc/                         #   process inspection: process/, classifier/
    sqlite/                       #   Open: DSN, pragmas, _txlock=immediate, pool;
                                  #   hive.db and desktop-pipeline.db both use it
    execenv/                      #   the environment the user's own commands run
                                  #   in: the login shell's PATH, then this
                                  #   process's, then those prefixes (ADR subprocess-environment),
                                  #   plus the shell's other variables where
                                  #   this process defines none (ADR a-subprocess-inherits-the-whole-shell-environment-not-just-its-path)
    promptfile/                   #   oversized agent prompts written privately
                                  #   outside argv, with a bounded read-and-delete instruction
    credentials/                  #   Ref{Provider, Account}, Store, keychain, index
    secrets/                      #   config holds a reference (env:, file:,
                                  #   op://) and this resolves it; a literal is
                                  #   rejected (ADR config-holds-secret-references-not-secrets-and-1password-is-one-of-the-sources)
    observe/                      #   the OTel API surface every other package
                                  #   calls: scope naming, Must, RecordError,
                                  #   StartConditionalSpan. No SDK, no
                                  #   abstraction (ADR a-package-declares-its-own-opentelemetry-instruments-against-the-global-provider)
    tmuxtest/                     #   real-tmux test helpers
  store/                          # hive.db: one store per aggregate
    db/                           #   sqlc output, migrations, the DB handle
    migrate/                      #   the SQL migration runner
  config/                         # the engine sections of config.yaml: load,
                                  #   validate, paths (the data-dir resolver),
                                  #   write.go (the comment-preserving writer
                                  #   hive init and first run share)
  web/                            # HTTP plumbing every program's HTTP surface shares
                                  #   (ADR http-handler-conventions): error wire shape, version
                                  #   handler; mid/ (error + logger middleware),
                                  #   extractors/ (Body/Query decode + validate)
  hive/                           # the engine
    engine.go                     #   hive.Engine: New(cfg, Ports), Reload(cfg),
                                  #   one accessor per service
    runtime.go                    #   hive.Runtime: StartRuntime opens hive.db, the
                                  #   bus, the engine, the KV sweep; Close unwinds
    events/                       #   the domain event bus
    session/  status/  hc/        #   one subpackage per application service
    pipeline/                     #   the inbox pipeline's own module, moving out
                                  #   of the desktop app in phases (D9 of the
                                  #   inbox-in-the-daemon plan)
      store/                      #     desktop-pipeline.db: models/ (domain
                                  #     types, no database import), queries/
                                  #     (sqlc output, DB handle, migrations),
                                  #     stores/ (aggregate persistence)
      settings/  configmigrate/   #     settings.yaml, paths, bootstrap pointer
                                  #     file; versioned config migrations
      events/                     #     the pipeline's typed bus
      jobs/  activity/            #     domain types, enums, Recorder ports
      runner.go                   #     Runner: builds, starts and stops the
                                  #     producer, engine, worker and retention
      connectors.go  config.go    #     the fetch layers and connect flows; the
                                  #     actions.yml and flows openers and watchers
      inbox.go  action_runs.go    #     read and triage, action runs, item
      item_sessions.go            #     sessions: what inboxapi.NewLocal serves
      activity.go  jobs.go        #     the activity and job recorders
      lock.go  ownership.go       #     pipeline.lock and the Claim on it: one
                                  #     owner per data dir
      executors.go  sources.go    #     the executor map; the connector factories
      ingest/                     #     producer loop, classification, absence,
                                  #     snapshots, retention; resolver.go maps the
                                  #     flow set to live connector instances
      runtime/                    #     graph engine
        runtime.go                #       package doc, Runner Options — no DB writes;
                                  #       durable KV reads via the KVReader port
        engine.go                 #       Engine: a runner per enabled flow —
                                  #       installs, wakes, reloads, drains
        graph.go  run.go          #       index a flow, execute a batch -> CommitBatch
        kv.go                     #       the commit-atomic node-KV buffer
        nodes.go                  #       what each node type does at run time
        filter.go  function.go    #       the two processing node types
        script.go                 #       ScriptRuntime / ScriptInstance ports + registry
        js/                       #       goja implementation
        testdata/parity/          #       the engine's own regression fixtures
      dispatch/                   #     output worker, Dispatcher, executors; also
                                  #     where SystemNotifier (the notify port) is
                                  #     declared — consumer-defined, no notify/ package
      flow/                       #     flow YAML: parse, validate, save, watch, layout
        docs/                     #       per-node-type markdown — read by the node
                                  #       drawer AND by an LLM (ADR go-owned-llm-prompts)
      actions/                    #     actions.yml catalog, editable model
        docs/                     #       per-action-type markdown
      sources/                    #     connector registry (registry.go), plus the
                                  #     leaves every connector shares:
                                  #     sourcehttp/ (ADR source-http-toolkit),
                                  #     itemtext/, canonical/, bindingstore/
        connector/                #       the vocabulary — a leaf, so a connector can
                                  #       name it without importing the registry back
        github/                   #       Descriptor + Config + Factory
          feed/                   #         fetch layer: per-account response cache,
                                  #         conditional requests, rate-limit cooldown
          ghclient/               #         the owned GitHub HTTP client (ADR owned-github-client)
        gitea/                    #       Descriptor + Config + Factory; Gitea and Forgejo
          giteaclient/            #         the owned Gitea HTTP client
        webhook/                  #       Descriptor + Config + Factory; local ingress
      icons/  slug/  sourcemark/  #     feed glyphs, slugs, webhook image marks
      dirwatch/                   #     the debounced directory watcher behind
                                  #     actions, flows and agentws hot-reload
    chats/                        #   the chat backend, moving out of the desktop
                                  #   app with the pipeline (D9)
      agentws/                    #     workspaces: manifests, the MCP and skill
                                  #     libraries, generation, the launch line
      schedule/                   #     cron specs and the scheduler loop
      mcpcatalog/                 #     the shipped MCP servers and their docs
      skills/  prompts/           #     SKILL.md rendering; the Go-owned LLM prompts
                                  #     (ADR go-owned-llm-prompts)
    inboxapi/  chatapi/           #   the seams the inbox and chat operations call:
                                  #   the API, its answers, NewLocal over the
                                  #   pipeline or chats.Service, NewDaemon, and
                                  #   the desktop forward
    refusal/                      #   the kind-carrying error the pipeline and
                                  #   chat services return
    messaging/  drive/            #   drive: the document tree under the context root
    todo/  gitstatus/  doctor/
  releasenotes/                   # release tooling, outside the layers: the
                                  #   changelog parser each program's embed feeds:
                                  #   <version>.md per release, unreleased/ one file
                                  #   per change so concurrent branches never
                                  #   conflict. `mise run changelog:new` writes one;
                                  #   promotion collapses every program's at once
                                  #   (ADRs release-notes-ship-inside-the-binary,
                                  #   release-notes-accumulate-as-fragments)
```

`cmd/tools/` and `cmd/desktop/{devtools,devserver}` hold developer tooling
that ships separately from the app. They are not where app entrypoints go;
every user-facing surface is an adapter inside the desktop binary.

### Placement rules

- A Wails service struct lives in `adapter/wailsui/`. No exceptions — every
  bound service belongs to the adapter.
- Anything a CLI, MCP tool, or HTTP handler would need lives in `app/`.
- GUI-only state (window focus, tray, native dialogs, the updater) is adapter
  code and stays there.
- Wire/DTO types shaped by a transport belong to that adapter, not to `app`.
  The exception is a projection `app` builds: it carries its `json` tags and
  is not copied.

## Extension points

Six registries, all the same shape: an explicit map keyed by a type string,
declared in one file, with per-type config carrying its own `Validate` when it
has per-type config.

| Extension | Registry | Adding one means |
| --- | --- | --- |
| **Node type** | `pipeline/flow` + `app/runtime` | config struct + `Inputs`/`Outputs`/`Validate` and one line in `flow`'s registry; one line in `runtime`'s behaviour registry saying what it does with a message (relay, sink, or process); `flow/docs/<type>.md`; plus `nodes/<type>/{config.ts,editor.vue,index.ts}` for the editor. A test fails if a type is in one registry and not the other |
| **Action type** | `pipeline/actions` | config struct + `Validate`, one registry line, `actions/docs/<type>.md`, an `Executor`, one dispatcher line, the editable-catalog branch, and the YAML writer branch (`actionNode` in `store.go`) — the writer and the editable catalog both fail closed on a registered type with no branch, enforced by a registry-ranging roundtrip test. **Envelope fields are not part of that checklist**: `targets`, `icon`, `applies_to`, `show_in_detail` and the declared `inputs` a new type inherits for free, because every type renders over the same `OutputData` (ADR action-declared-inputs, ADR actions-target-terminal-sessions-and-windows, ADR the-code-status-bar-offers-configured-actions-as-a-statusbar-target). A type that cannot serve a terminal target says so in `TerminalCapable`, beside `HeadlessCapable`, and `validateActions` refuses the declaration. A thing that does not dispatch at all is not an action type: the pop-up launchers are their own list in the same file, with their own struct and no envelope (ADR launchers-are-their-own-list-in-actions-yml) |
| **Source connector** | `pipeline/sources` | a `Descriptor`, a config struct with `Validate`, and a `Factory` — plus one line in `sources/registry.go` and one in `app`'s factory map. `flow`'s and `runtime`'s registries derive their entries, so neither is touched, and a test pins the Go registry against the frontend's `nodes/<type>/` directories. Still needs `flow/docs/<type>.md` and a `nodes/<type>/` editor entry until forms are schema-driven — but not a Settings ▸ Integrations entry: its presentation/drawer maps are an optional frontend nicety keyed by connector type, and a type they don't know still renders a generic card rather than being dropped (a spec pins that fallback), so a connector is functional in Settings before its presentation lands |
| **Script runtime** | `app/runtime` | a `ScriptRuntime` implementation and one registry line |
| **MCP server type** | `chats/mcpcatalog` | a `Descriptor` carrying a fixed `Server` (transport, command/args/env or url/headers) and one registry line, plus `mcpcatalog/docs/<type>.md` — a registry↔docs bijection test fails an entry with no doc. This is the connector precedent (`pipeline/sources`) extended minus its config factory: a shipped entry carries no per-workspace configuration in M1, so there is nothing for a factory to construct |

### Documentation is part of the declaration

Per-type prose lives beside the Go schema in `flow/docs/` and `actions/docs/`,
not in the frontend and not in a prompt template. The frontend reads those same
files through the `@nodedocs` Vite alias rather than keeping a copy, and a
registry↔docs bijection test fails if a registered type has no doc. Because
that text is read by both the node drawer and an LLM, it must stay free of
UI-only references like "the row below".

This is the pattern every extension point should follow, and it is the
strongest existing evidence for the direction in this document: one
declaration in Go, consumed across the language boundary, enforced by a test
rather than by discipline. Extend it — a source connector's config schema
should feed the editor form from the same source it already feeds the node
drawer from. Note that an MCP tool's input schema is *not* reflected from these
declarations: the SDK's inferrer reads the `jsonschema` tag differently and
rejects the invopop form, so `mcpsrv` declares its own input types (ADR mcp-replaces-the-agent-facing-http-api).

### Source connectors

The connector interface is the one most likely to age badly, so it is
specified rather than left to grow. ADR source-connector-registry records why.

- **Declaration is separate from instance.** `connector.Descriptor` carries
  type name, title, mode, stability level, declared capabilities, and a config
  factory. It is static data with no dependencies — which is what lets the
  registry hold it as package state and lets `flow` derive a node type from it.
  `connector.Factory` constructs instances, and is built in `app.New` where
  the dependencies exist.
- **The framework parses and validates config.** A connector supplies a config
  struct with `json`/`yaml`/`jsonschema` tags plus a `Validate() error` for
  cross-field rules. It never decodes YAML itself. The schema is reflected from
  the struct, so it cannot describe a field the struct lacks; it will feed the
  MCP tool input schema and, later, a schema-rendered editor form.
- **Pull and push are distinct.** GitHub, RSS, Grafana, and PostHog are pull;
  directory watchers and HTTP endpoints are push. The `Mode` on the descriptor
  is what separates them, and the resolver answers `PullInstances` and
  `PushInstances` from one walk — rather than forcing push sources to fake a
  blocking read.
- **Capabilities are declared, not sniffed.** No `if s, ok := src.(Backfiller)`
  — a connector states what it supports, and a test fails when a descriptor
  declares a capability its factory does not wire. Sniffing fails *open*: the
  assertion still compiles, the source still polls, and it silently ingests
  with no classifier and no absence confirmation.
- **Absence confirmation is batched, not per-item.** A connector's
  `AbsenceConfirmer` is asked once per tick over the whole absent set;
  verdicts return keyed by external id, not positionally, and a terminal
  verdict removes the item from the tracked set permanently. See ADR batched-absence-confirmation.
- **A failed `Produce` is not an empty snapshot.** A successful call is
  authoritative, so returning nil on a broken fetch archives every item the
  source owns. A connector that can fail partway decodes its whole result
  before the first `emit`, so a run cannot half-succeed — and where truncation
  is possible it fails rather than truncates, because truncated-but-parseable
  output *is* a short snapshot. ADR a-command-is-a-source.
- **A snapshot is authoritative; a window is not.** Where the provider drops
  old items as it adds new ones — a feed — the result is a *window*, and a
  connector over one declares neither `CapConfirmAbsence` nor `CapClassify`:
  an item that left it is old, not resolved. Such a connector must also never
  answer a conditional `304` with an empty result; it re-emits the window it
  cached alongside the validators, because an empty result is read as "the
  source published nothing" and archives everything (ADR an-rss-window-is-not-an-authoritative-set).
- **Cadence is a floor on the instance, not a second scheduler.** There is one
  ticker (`settings.polling.interval`); an instance whose cost does not suit it
  sets `Instance.MinInterval` and the producer skips it until it is due,
  quantized to the tick. Not drained is not drained-empty: `Produce` is not
  called, so nothing about the tracked set changes. `Producer.Refresh` — what a
  manual refresh calls — ignores every floor. Zero, the default, is every tick.
  Every pull connector's config offers the floor as `interval`; a pull
  connector that does not is a source a user cannot slow down, and a registry
  test fails for it.
- **A tick drains its due sources concurrently**, capped at
  `drainConcurrency`, through `appkit/concurrency`, but writes one at a time:
  SQLite has one writer, and the producer must not hold both pooled
  connections the UI reads through. Prefetch still runs first and alone. One
  source's failure never cancels another's drain. Whatever a connector's
  instances share — a fetcher, a cache — must be safe for concurrent use.
- **Two things outside the ticker drain the sources**, both through
  `app.SourcesService` and both forced. A user pressing refresh calls `Refresh`,
  which drops the fetch caches first: they asserted that something upstream
  changed. A flow change calls `Run` from `PublishFlowsUpdated`, which keeps
  them — an added or retyped source node has nothing cached under its query, and
  a deploy must not cost a full refetch of everything else. Without the second
  one an edited source produces nothing until the next tick, which is up to
  `settings.MinPollInterval` away and reads as a broken canvas.
- **Config references credentials, never embeds them.** See below.
- **Never mirror the upstream API's shape in connector config.** Provider
  vocabulary leaking into the flow schema is permanent.
- **A provider with no query language gets typed filter fields, validated
  here.** Do not invent a query string to parse. Enumerated values are checked
  in `Validate` rather than passed through, because a permissive API — Gitea
  answers an unknown `state` with an unfiltered page — turns a typo into a
  successful-looking wrong result rather than an error. Where the API
  intersects filters a user reads as a union, the connector composes the union
  from several requests and says what that costs (ADR the-gitea-connector-takes-typed-search-filters-not-a-query-string).
- **A payload the user shapes uses the canonical item contract, once.**
  `sources/canonical` holds the `state` vocabulary and the classifier that maps
  it to lifecycle. A connector whose payload is user-authored JSON (a webhook
  delivery, a command's stdout) names that classifier rather than interpreting
  "resolved" a second way — the same contract must mean the same thing whichever
  door an item came through.
- **A connector that runs the user's command runs a fixed string.** Nothing
  ingested may be templated into it: `sources.exec` is as trusted as the flow
  file it is written in, and only that. Config directories already carry
  `actions.yml`'s shell executor and `function` nodes' JavaScript, so the
  boundary is the directory, not the node — but a command built from fetched
  data would move it, which is why it is forbidden rather than discouraged
  (ADR a-command-is-a-source).

Connector type strings are namespaced — `sources.github`, `sources.webhook` —
so connectors group and sort together everywhere node types are enumerated:
the palette, `flow/docs/`, and the flows prompt. The other node types are not
namespaced by category, because a `sinks.` or `process.` prefix would declare
what [`CategoryOf`](#documentation-is-part-of-the-declaration) *derives* from
port counts, and a declared category can disagree with what the graph
validator enforces.

The registry is a package-level map in one file, so `sources` imports the
connector packages and they must not import it back. The vocabulary both sides
name therefore lives in a leaf, `sources/connector`.

## Cross-cutting conventions

### Context

Every core method takes `context.Context` as its first parameter. Adapters
pass the caller's context through. `context.Background()` inside a service
method is a bug — it makes CLI cancellation and HTTP deadlines impossible.

### Errors

Core returns a typed error carrying a `Kind`; each adapter maps `Kind` to its
own vocabulary exactly once — HTTP status, MCP error, CLI exit code, Wails
message. No HTTP status codes or transport concepts in `app/`. Nothing should
ever need to match on error *text*.

In the frontend, a failure the user has to act on is **raised, not rendered in
place**: `useErrorDialog().showError(...)` hands it to the single `ErrorDialog`
App.vue mounts, which shows the text in full and selectable, copies it, and
files a diagnostic report in one click. The bar is "this could be mistaken for
success" — a deploy that did not write, not a background poll that will retry.
Inline error text stays where a surface already has it; it is the record, not
the interrupt. See ADR
[a-failed-operation-the-user-must-act-on-raises-a-shared-error-dialog-not-an-inline-message](decisions/2026-08-07-a-failed-operation-the-user-must-act-on-raises-a-shared-error-dialog-not-an-inline-message.md).

### Stores and services

A **Store owns one aggregate's persistence.** It is built from `*queries.DB`.
Every method takes `context.Context` first, names the operation rather than the
entity, returns a hand-written domain type through a `mapXFromDb` mapper, and
publishes nothing. A generated sqlc row and `app.Error` stop at the store
boundary. `models` holds the types a package outside `data` constructs (a
commit batch, an item ref, a feed claim); `stores` holds the read shapes its
mappers produce and the inputs only a store method takes.

A **Service coordinates.** It holds stores and other services, maps store
errors onto `app.Error` kinds exactly once, publishes events, and owns work
that spans more than one aggregate. Only services hang off `App`, with two
exceptions for the e2e harness: `App.Stores` seeds fixtures and
`App.PipelineDB()` resets tables.

Placement has four clauses:

1. A store owns one aggregate root, not one table.
2. A store method may open its own transaction and call sibling stores when the
   operation is atomic and belongs to that aggregate.
3. A service opens `Stores.WithinTx(ctx, fn)` when an operation spans
   aggregates or carries policy, and holds the `Stores` aggregate to do so.
4. Whole-database maintenance stays on `queries.DB`.

Every store call goes through `.Ctx(ctx)`, including reads, so it joins an
ambient transaction. The database opens through `platform/sqlite.Open`, which
sets `_txlock=immediate` for `hive.db` as well, and has `MaxOpenConns: 2`; a nested `BEGIN IMMEDIATE` waits out `busy_timeout` for a
write lock its own caller holds and then fails with `SQLITE_BUSY`, so nothing
opens a second transaction. `Compact` is the exception: SQLite cannot run
`VACUUM` inside a transaction, so it runs on the pool.

`hive.db` keeps the same contract through `internal/store/db.DB`: its stores
begin with `db.Ctx(ctx)` and open units of work with `DB.WithinTx`. Both
wrappers delegate to `platform/sqlite.WithinTx`, which keys the ambient
transaction by its pool. A context that carries a `hive.db` transaction
therefore binds no `desktop-pipeline.db` query, and the reverse; a unit of
work on one database never commits or rolls back writes on the other. (ADR
[a-store-owns-one-entity-s-persistence-and-a-service-coordinates-over-stores](decisions/2026-09-05-a-store-owns-one-entity-s-persistence-and-a-service-coordinates-over-stores.md))

### Events

The core publishes **payload-carrying typed events** to `pipeline/events`.
Subscribers declare a delivery policy: coalesce-and-drop for a GUI that only
needs the latest state, buffered/blocking for a consumer that must see every
message.

The Wails adapter degrades most of these into the existing wake-up signals
(`log:appended`, `flows:updated`, …) where the frontend re-reads on receipt.
That contract is good for a GUI and stays. One event does not degrade:
`NotificationRaised` is delivered with `events.Buffer(32)` rather than
coalesced, and its payload crosses to the Wails event `notification:toast`
intact — a toast is the message itself, not a hint to go re-read something,
so there is nothing to degrade it to. This must not be pushed down into the
core generally: an MCP client cannot cheaply "re-read the service", and a
streaming CLI or SSE consumer needs the delta.

`application.Get()` must not appear outside `adapter/wailsui/`.

### Credentials

Secrets live in `platform/credentials`, keyed by `Ref{Provider, Account}` and
stored in the OS keychain. Two constraints drive the design:

- **Keychains do not enumerate.** `List()` needs a separate index of refs
  (`<StateDir>/credentials.json`); only the values live in the keychain, and
  the two are reconciled lazily rather than on every read. `Get` is what
  reconciles: a ref present in the index whose keychain entry is gone reads as
  `ErrNotFound` and is pruned. `List` — what Settings ▸ Integrations calls —
  does not: it trusts the index outright, because verifying every entry
  against the keychain would turn a screen that enumerates connectors into one
  macOS permission prompt per provider. The accepted tradeoff: a credential
  lost outside the app (revoked in Keychain Access, a backup restored without
  it) can still read as "Connected" in Integrations until the next `Get` — the
  next fetch — self-heals it. There is no verify-on-open; the stale window is
  the cost of not prompting.
- **Config holds refs, never tokens.** `flows/*.yaml` is explicitly
  dotfiles-managed, so a token in a node's config is a token in a git repo. A
  source node carries `credential: grafana/prod`, resolved at construction —
  and re-read on every use, so connecting, rotating or disconnecting an
  account takes effect on the next fetch with nothing to invalidate.

**Values are plain strings.** A redacting wrapper earns its place when secrets
are loaded from config and then flow through structs that get marshalled and
logged; "config holds refs, never tokens" means that path does not exist here.
A value's whole life is keychain → connector factory → provider client, and
none of those marshal it.

**Lookup is generic; only acquisition is provider-specific.** `Resolve`,
`Bind`, `ListProvider` and `EnvOverrideName` know no provider — the headless
override is derived from the provider name, so `HIVE_GITHUB_TOKEN` and
`HIVE_GRAFANA_TOKEN` both come for free. The override is provider-wide, not
per-account: while set, it authenticates every fetch for that provider
regardless of which account a source node names, which deliberately collapses
whatever multi-account isolation the store otherwise provides. That trade
serves one purpose — a headless run (CI, the server build, the e2e harness)
with one identity and no keychain to read — and is the wrong tool on a machine
actually juggling several accounts. Acquisition belongs to the connector:
GitHub's device flow lives in `pipeline/sources/github`, while Grafana is a
secret-marked config field with no state machine. A self-hosted provider binds
its host to the account at connect time and stores it beside the credential
(`grafana-stacks.json`, `posthog-projects.json`, `gitea-instances.json`), so
the account half of the ref names the host — `gitea/<host>-<login>` — and a
node cannot point one account's token at another server. `Connection` is declared by
the connector that implements it, not by `app` — a connector needing no state
machine declares none.

**Multi-account is the model, not an extension of it.** One fetcher per
account: a `feed.LiveProvider` holds one account's response cache,
conditional-request state and rate-limit cooldown, so two accounts sharing one
would serve each other's items and stall each other's fetches. That cache is
what "nothing to invalidate" above leaves out: an in-app connect or disconnect
calls `Fetchers.InvalidateAll` so the next fetch never serves a stale
account's data, but a token rotated outside the app — edited directly in the
OS keychain — is not observed until the cache's own TTL (one poll interval, by
default) elapses on its own.

**GitHub is a connector, not a login.** Nothing in the app is gated on being
connected to it. First run is Hive config → connect GitHub → notifications →
a chat with the agent: a profile named Default exists before the walk starts
(`FlowsService.EnsureProfile`, ADR first-run-ends-in-a-chat-with-the-agent-instead-of-asking-for-a-profile-name),
and connecting is what seeds its starter graph. Bypassing the connect step is
possible past a warning, and lands on a feed whose empty state points at
Settings ▸ Integrations — itself a projection of the connector registry, joined
to what the credential store holds. First run is recorded in
`settings.yaml` (`onboarding.completed`), never inferred. ADR credential-store
records why this is a new store rather than an extension of the CLI's
single-slot one.

### Config versus data

User-editable config (`flows/`, `actions.yml`, `settings.yaml`) lives under
`$XDG_CONFIG_HOME/hive/desktop/` so it can be dotfiles-managed. App-local
state (SQLite: items, triage, offsets, queued commands) lives under the data
dir. Palette recents are device-local usage data on the UI-state localStorage
path, never settings.yaml. Respect the boundary when adding persistence.

The version whose release notes the user has seen
(`<StateDir>/releasenotes.json`) is the boundary read the other way round: it
looks like a preference, but `settings.yaml` is shared between machines and
"I have read these notes" is a fact about one installation — acknowledging on
a laptop must not suppress the notes on a desktop that has yet to update
(ADR release-notes-ship-inside-the-binary).

The agent-workspace root (`AgentWorkspacesDir`, default
`<ConfigDir>/workspaces`) is the one place this boundary is deliberately
crossed: it resolves under the config root so it can be dotfiles-/iCloud-synced
like `flows/`, but the directory itself is not small text — an agent writes
into it and the generator reconciles disposable derived files alongside the
authored ones (ADR workspace-directories-are-generated-and-disposable) — because ADR profile-images's hash-in-config/blob-in-data
asset split does not apply to a directory the agent itself writes into (D3).

A profile's avatar is the worked example of an asset that straddles the two
(ADR profile-images): the normalized PNG is app-local state at
`<StateDir>/assets/profiles/<flow-id>.png` (`cmd/desktop/internal/app/profileimg`), while
the flow YAML records only its content hash (`image:`). Config stays small and
text; a reference with no file — a config synced to a machine without its data
dir — reads as no image and the rail falls back to the letter chip, never an
error. The reference is owned by `FlowsService`'s image methods, not the graph
editor: `FlowStore.Save` preserves whatever the loaded flow declares, since the
editor round-trips only `{id, name, enabled, nodes, wires}` and would otherwise
drop the key.

A source node's image mark (ADR webhook-source-image-marks) is the same asset shape with the
reference in a different place. Its normalized PNG is app-local state
(`internal/hive/pipeline/sourcemark`), keyed by **content hash** rather than by id because
it is uploaded before the graph save that records it; the node's
`image:` config carries that hash and round-trips through the editor like any
other node field, so — unlike the profile avatar — it needs no preserve-on-save
seam. A missing file falls back to the node's glyph, the same tolerance, and
orphaned blobs are left in place rather than reference-counted.

Carrying a mark is a **structural capability, not a connector list**: a
connector config that implements `MarkImage()`/`SetMarkImage(hash)` gets one,
which is how `flow.FlowStore.SetSourceImage` mutates it without naming a
connector and how the `sources.exec` and `sources.webhook` editors share one
picker (`pipeline/fields/MarkImageField.vue`) over one pair of RPCs on
`FlowsService`.

`settings.yaml` is a nested typed document with `polling`, `updates`,
`notifications`, `appearance`, `http`, `telemetry`, `keybindings`, and
`development` sections. Resolution is deterministic: safe compiled defaults, one
decoded and validated YAML document, then typed
`HIVE_DESKTOP_<NAMESPACE>_<FIELD>` process overrides followed by effective-value
validation. Missing config is safe: webhooks and pprof
are disabled, listener hosts are loopback, automatic ports are `0`, mock mode
is live, and debug pauses are zero. Environment overrides affect the effective
value but are never written into YAML by an unrelated settings edit. A key the
build does not declare is ignored and logged once at startup, so a file a
newer build wrote still starts this build and its updater
(ADR a-settings-yaml-key-the-build-does-not-declare-is-ignored-not-rejected).

`settings.yaml`, `flows/*.yaml`, and `actions.yml` each carry a top-level
`version:` and are migrated forward in place at startup by
`internal/hive/pipeline/configmigrate` (ADR yaml-config-migration) — a per-file, integer-versioned runner
distinct from the SQLite schema migrations (`internal/store/migrate`)
that track applied versions in a table.

Paths resolve before settings because the config root determines where
`settings.yaml` lives. The fixed XDG `bootstrap.yaml` stores only `data_dir`
and `config_dir`; explicit `HIVE_DESKTOP_DATA_DIR` and
`HIVE_DESKTOP_CONFIG_DIR` values win, then bootstrap, then XDG defaults.
`cmd/desktop/main.go` derives one immutable `settings.Paths` snapshot — data and
config roots plus state, flows, actions, settings, credential-index and log
locations — and injects it. `LogFile` follows `HiveDataDir`, not the desktop
state directory, so both programs append to the same file even when the
desktop keeps its own database elsewhere. Runtime services do not re-read path
environment variables.
`XDG_*`, Wails framework variables, credential secrets, build/release inputs,
and the CLI's own variables remain outside the desktop settings namespace.

Setup or `dev:prepare` creates or reuses the gitignored
`.hive-desktop/` directory in that worktree. Its config and data are isolated
from both the installed app and other worktrees; config symlink targets are
materialized rather than retained. The installed agent-workspace root is
snapshotted separately into `.hive-desktop/config/workspaces`, and `launch.env`
pins `HIVE_DESKTOP_AGENT_WORKSPACES_DIR` there so an installed iCloud/File
Provider location cannot leak into a dev process. `dev:fresh` reseeds
it and `dev:reset` removes it through marker-guarded deletion. An atomic
worktree lock serializes those operations, and destructive commands refuse
while either configured development server is active. `cmd/desktop/devtools prepare`
writes the resolved paths and ports to a gitignored, non-secret `launch.env`.
The `dev` mise task loads it followed by optional gitignored
`overrides.env`, then starts Wails through `cmd/desktop/devtools run`. Devtools itself
does not interpret developer overrides. `dev:onboarding` recreates a separate
`.hive-desktop-onboarding/` instance with blank config and data, then launches
live providers from `launch.onboarding.env`. It bypasses the development GitHub
proxy and does not load `overrides.env`, so it cannot inherit normal-development
paths. A worktree-specific OS keychain service keeps its real OAuth credentials
separate from the installed app and the normal development instance; recreation
deletes every indexed credential before it removes the instance.

`devtools run` supervises the dev runner because the runner does not supervise
itself on the way out (ADR shutdown-is-signalled-and-bounded): it puts the app and Vite in process groups of
their own, so a closing terminal signals neither, and the runner dies on SIGHUP
before it can tear them down — leaving the app running with no dev session
behind it. The supervisor answers the signal instead: it asks the app to shut
down, waits for `App.Close`, interrupts the runner, and sweeps what is left.
Rebuild-and-restart stays the runner's; only teardown moves.
Wails and Vite need ports before Go starts, so devtools resolves
`development.wails` and `development.vite` and bridges them to `WAILS_*`.
Wails hard-codes localhost in its frontend URL, so the Vite host is fixed to
`127.0.0.1`; the Wails server host may be any validated loopback address.
Normal development shares the OS keychain and fixed bootstrap pointer with the
installed app. The onboarding launch uses its isolated keychain service; other
tests that need credential isolation use mock mode.

### The external Hive config

The `hive` CLI's own config (`$XDG_CONFIG_HOME/hive/config.yaml`, or
`HIVE_CONFIG`) is not this app's file, and the desktop is the second writer of
it. It is still load-bearing here: hive's `SessionLaunchOptions` builds the new
session dialog's repository list from `workspaces` and its agent list from
`agents`, and neither has a useful default — an absent file means an empty
repository list and an invented `claude` profile.

First run therefore asks for those two values and writes them, and is the only
thing that writes them
(ADR hive-desktop-writes-the-hive-config-during-first-run-instead-of-requiring-a-hand-written-one).
Three rules hold for anything that touches this file:

- **Own two keys, `workspaces` and `agents`, and nothing else.** A file with
  keys in it is edited through its parsed `yaml.Node` tree (the
  `flow/yamldoc.go` pattern, in `internal/config/write.go`, which `hive init`
  shares), so comments, key
  order, and keys this build does not know survive; the deprecated
  `repo_dirs` is the one key it retires, because hive reads it in place of an
  empty `workspaces`. A file this app creates, or one that exists with no keys
  (the header `config.CreateFile` leaves for a hand edit), is rendered from the
  template, header included. Every write goes through `config.ApplyEdit`;
  `cmd/desktop/internal/app/hiveconf` only reads the file back.
- **Validate before writing.** Hive fails the whole config when
  `agents.default` or a `rules[].agent` names no profile, so an invalid write
  does not degrade the app, it stops the next launch. The writer checks the
  keys it owns; the app then runs hive's own loader over the written candidate
  before the rename, so anything else hive would refuse is a rejected edit
  rather than a fatal launch. Writes are atomic, follow a symlinked config to
  its target, and a rejected edit writes nothing.
- **Read the file, not the merged config,** when reporting what the user
  chose. `config.Load` fills in defaults, and a default reported as a choice is
  how "they already have a config" becomes wrong.

`App.ReloadHiveRuntime` makes a write take effect in the running process. It
calls `hive.Engine.Reload`, which rebuilds every config-derived service and
swaps the set in atomically; a failed reload keeps the old set. The database,
the event bus and the honeycomb store are opened once and keep their startup
settings (ADR the-hive-runtime-rebinds-on-a-config-write-instead-of-requiring-a-restart).
A caller fetches a service per call (`engine.Sessions().X`) and never holds
one, or it keeps serving the config the process started with. A new
config-derived dependency belongs in the engine's service set.

Two databases remain separate on purpose: `hive.db` is shared with the
external `hive` CLI, and `desktop-pipeline.db` isolates desktop write traffic
from it. Their locations resolve independently: `desktop-pipeline.db` follows
`DataDir`, while `hive.db` follows `HiveDataDir`: `HIVE_DESKTOP_HIVE_DATA_DIR`,
then the CLI's `HIVE_DATA_DIR`, then `DataDir`. Both variables are read from
the login shell, so a Dock launch sees what the user exported for the CLI.
A login shell that cannot be read hides `HIVE_DATA_DIR`: the app falls back to
`DataDir` for that run and logs a warning that names the directory.
Development sets `HIVE_DESKTOP_HIVE_DATA_DIR` to `.hive-desktop/hive`, an
empty hive data dir of the worktree's own, and `HIVE_DESKTOP_DAEMON_HIVE_PATH`
to a hive built from the worktree. A daemon is the one writer of its data
dir, so a branch build cannot serve the installed `hive.db` beside the
installed daemon. `devtools run` builds that hive before each dev session and
stops the instance's daemon at the start and the end of it, because the app
starts the daemon detached and it would otherwise serve the next session with
a stale build. ADR desktop-configuration records the
configuration decision, and ADR both-programs-run-on-one-layered-hive-engine
adds the `HIVE_DATA_DIR` fallback.

### Settings panes

Application settings are sectioned by **the surface a value changes**, not by
kind, and the nav groups are the app's own modes (ADR settings-sections-name-the-surface-they-change):

| Group | Sections |
| --- | --- |
| Preferences | General · Appearance · Notifications · Menu bar · Keyboard |
| Inbox | Integrations · Actions |
| Code | Terminal · Quick terminals · Hive CLI · Servers |
| Chats | Chats |
| Advanced | System · Observability · About |

A value one surface uses lives on that surface's pane; a value several use lives
in **General** (the editor command); **Observability** is runtime cost and the
install's telemetry exports; **System** is this install — storage, diagnostics,
the problem reporter; **About** is the running build. **Hive CLI**
is the compatibility boundary for the included Hive runtime, and the switch for
the `hive` command the app can install (`hivecli`: a symlink at
`~/.local/bin/hive` to the app executable, owned by the link's target name and
never overwriting another file). It shows the exact
external Hive config loaded at startup, reports one that would not parse, and
creates or opens that file without making it required. It does not edit it —
first run is the only writer, and a change made later is a hand edit plus a
restart
(ADR hive-desktop-writes-the-hive-config-during-first-run-instead-of-requiring-a-hand-written-one). There is no
leftover group — a section that fits nowhere means the grouping is wrong. A
ships-dark opt-in, if one is ever reintroduced, is a posture rather than a
category: it renders on the pane for the feature it gates
(ADR settings-sections-name-the-surface-they-change).

The section list is one list. `applicationSettingsSections` in `router.ts`
builds the route matcher and backs `isApplicationSettingsSection`, which
`App.vue` uses to resolve `:section`; adding or renaming a section is that list
plus `categoryMeta` and `navGroups` in `SettingsView.vue`, and a spec asserts
every section appears in exactly one nav group so a partial edit fails rather
than shipping a pane that is routable but unreachable. Error and empty-state
copy that names a pane is part of the section's contract — moving one means
updating the strings that point at it.

### Background lifecycle

Long-running subsystems — producer, output worker, retention, watchers, the
event bus, the webhook listener, the future HTTP and MCP servers — are meant
to register with a single `appkit/plugs` manager rather than each hand-rolling
`Start`/`Stop`, a `stopOnce`, and a teardown branch in `main`: uniform panic
capture, retry with backoff, and one graceful shutdown path.

**Adoption was attempted (2026-07-25) and declined.** `plugs.Manager.Start`
unconditionally installs `signal.NotifyContext`, which permanently adds Go's
process-wide `os/signal` watcher goroutine — `os/signal` offers no opt-out,
and `TestAppLifecycle`'s strict goroutine accounting rightly refuses the
leak. Plugs also guarantees no startup order, which the engine's
install-before-appenders constraint needs expressed, not worked around.
Until appkit offers signal opt-out and ordered start, the standing pattern
is **App-owned lifecycle**: every subsystem exposes an idempotent,
context-taking `Stop` behind a `stopOnce` (the webhook listener is the
template — ADR webhook-listener-placement), `App.Start` starts them in dependency order, and
`App.Close` unwinds them in reverse. `main` holds none of it. The pipeline's
part is `pipeline.Runner`: `App.Start` calls its `Start`, and `App.Close` calls
its `Stop` before the terminals stop and its `Close` after the webhook listener
stops, and releases the `pipeline.Ownership` after the database closes. The output worker's
stop is also a join: it stops admission, cancels its owned executions, persists
their terminal state, and returns before the desktop store closes (ADR
action-commands-use-durable-claims-and-bounded-dispatch-lanes).

`development.pprof` is typed and defaulted off. The endpoint has no lifecycle
of its own: when enabled, `httpapi.PprofHandler()` mounts on the shared
loopback HTTP server (ADR agent-http-api) beside the agent API, torn down with it, so
there is no second listener and no teardown branch in `main` (ADR pprof-debug-endpoint). The
config is `{ enabled }` only — the address is the shared server's, so pprof
requires `http.enabled`, and a disabled endpoint has no route at all. When
continuous profiling is active, the CPU route uses Pyroscope's compatible
handler so an on-demand profile can share the process-wide CPU profiler (ADR
continuous-profiles-are-pushed-directly-with-pyroscope).

Other `appkit` packages with a clear home here: `httpclient` (context-first
client with composable middleware, **adopted** — see below), `concurrency`
(bounded fan-out, **adopted** by the producer tick) and `mapx`.

### Telemetry

The app's own metrics, logs and traces go out over OTLP with **no collector**
(ADR telemetry-is-exported-over-otlp-with-no-collector-and-the-same-instruments-serve-a-local-scrape). Settings ▸ Observability reports whether each destination is enabled, configured, and active, links to its configuration guide, and owns the runtime dashboard (ADR runtime-observability-belongs-in-settings-and-samples-the-ui-while-open). Two independent gates sit over one MeterProvider:
`telemetry.enabled` pushes to a remote endpoint, `development.metrics.enabled`
mounts `/metrics` on the loopback API server exactly as pprof does.
`telemetry.profiles.enabled` is a third independent gate that pushes CPU and
standard heap profiles directly with Pyroscope (ADR
continuous-profiles-are-pushed-directly-with-pyroscope). Every gate off is the
no-op object, so no call site checks whether telemetry is configured.

**The boundary is the API/SDK split, not the package** (ADR a-package-declares-its-own-opentelemetry-instruments-against-the-global-provider). Any
package may import the OTel **API** — `go.opentelemetry.io/otel`, `/trace`,
`/metric` — and declare package-level instruments against the global provider,
which is the no-op provider until `telemetry.New` registers a real one. Only
`cmd/desktop/internal/app/telemetry` may import the **SDK** (`/sdk/...`) and the exporters,
because that is where the 4.52 MiB lives and what a second construction site
would let drift. `depguard`'s `otelsdk` rule enforces it; test files are exempt,
since asserting on telemetry is what `sdkmetric.NewManualReader` is for.

Do **not** declare an interface to emit through. A wrapper over the OTel API
fixes the attribute set at its own signature, forces allocations the API avoids,
and has to re-expose every capability the API grows
([Don't Wrap OpenTelemetry](https://opentelemetry.io/blog/2026/dont-wrap-opentelemetry/)). The pattern is a package-level
`var meter = observe.Meter("/internal/app/yours")` with its instruments beside
it — see `internal/platform/tmux/control/metrics.go`.

`internal/platform/observe` carries the scope-name convention and nothing else:
`Tracer` and `Meter` prepend the module path and return the real API types,
`Must` unwraps an instrument constructor, `RecordError` sets the error status,
and `StartConditionalSpan` opens a span only when the context already has one —
which is how low-level instrumentation (a SQL statement, an HTTP round trip)
avoids emitting a root span per background operation.

**A metric attribute must have a bounded domain.** Session slugs, window ids,
repository names and action targets are per-user and unbounded; as a metric
dimension each one is a series that is paid for on every export forever. They
belong on a span or in a log line. `tmux.stream.lifecycle` carries `state` and
nothing else for this reason.

**A span is a trigger or a wait, and nothing else gets one**
(ADR a-span-is-a-trigger-or-a-wait-and-its-count-per-trigger-is-bounded-by-configuration). A *trigger* span is a root: a distinct cause
entering the app — process start, a poll tick, a webhook, an agent tool call.
A *wait* span is a child: work handed to something outside this process — an
HTTP round trip, a subprocess, a batch database write — opened through
`observe.StartConditionalSpan`, so a wait with no trigger above it emits
nothing.

Three tests, all of which must pass:

1. Is it a trigger, or does it wait on something outside this process?
2. Does its duration vary for a reason the parent's own duration cannot show?
3. Is the number of them per trigger bounded by **configuration** rather than by
   **data size**?

Test 3 is the one that decides the hard cases. A span per item, per row, or per
statement inside a batch fails it: the count becomes an attribute on the
enclosing span instead. That is why `store` spans `CommitBatch` and not each
statement within it.

**A span name is a search key.** Name the operation and the layer, never the
target: `ingest.source github`, `http.github GET`. Unbounded identity — a source
id, a repository, a session slug — is an attribute, where it costs nothing.

**Work that is neither annotates the span it runs under.** A drive operation
is a few local file system calls, so it opens no span: it sets `drive.space`
and `drive.path` on whatever span the context carries (`mcp.tool <name>`,
`ui.drive <command>`) and records `drive.operation.duration`.

**Trace correlation in logs is a `zerolog.Hook`, not a writer arm** — the
mirror of the log bridge above, and for the same reason. A Hook cannot read an
event's fields but it is the only thing that can *add* them, so
`observe.TraceHook` writes `trace_id` and `span_id` from the context an event
carries. It fires only where a call site wrote `.Ctx(ctx)`. The bridge then
promotes both onto the OTLP record's own trace context and drops them from the
attributes, because that is the field a backend joins logs to traces on.

**Prefer a library's instrumentation to your own.** `sourcehttp` gets client
spans and semconv HTTP metrics from `otelhttp.NewTransport`; `store` gets a span
per statement from the sqlc `DBTX` decorator in `store/tracing.go`. Hand-written
equivalents produce the same numbers under names no dashboard knows.

Five resource attributes carry identity — `service.name`,
`service.instance.id`, `deployment.environment.name`, `service.version`, and
`host.id`. The first four identify the app and its running instance;
`service.instance.id` is a random UUID minted once per launch. The optional
`host.id` identifies the machine across those launches when the user configures
`telemetry.host_id` (ADR telemetry-carries-the-opentelemetry-host-identifier-configured-for-the-machine).
`service.version` is a Prometheus label but **not** a Loki one, which is why
the release channel separates builds. Resource attributes that a backend does
not promote remain available through `target_info` or structured metadata.

The log bridge is a **zerolog writer arm**, not a `zerolog.Hook`: a Hook cannot
read an event's fields. `settings.NewLogger` takes extra writers for this, and
an extra arm must never fail a write or block.

Profiles use their own endpoint, basic-auth user, and secret reference because
Grafana Cloud Profiles is not an OTLP signal. Profile export can run without
OTLP export. The profiler collects CPU plus allocation and in-use heap data;
it does not collect goroutine, mutex, or block profiles, and heap snapshots do
not force a garbage collection. `telemetry.Provider` owns its lifecycle beside
the OTel providers. Its HTTP client and context-selecting stop adapter keep
shutdown within the desktop's two-second telemetry budget. Static profile
labels project the same service version, deployment environment, service
instance identity, and optional host identity as the OTel resource and omit
empty values.

**Every signal has a panel in the reference dashboard.** `cmd/desktop/grafana/` holds it as
gcx resources, and its README maps each instrument to the series a backend
stores. A change that adds, renames, or removes an instrument, a trigger span,
or a profile type updates the panel that reads it.

### Diagnostics

`App.Diagnostics` combines bounded file tails with `Jobs` outcomes; it owns no
second log store (ADR [diagnostics-combines-bounded-evidence-independently-of-agent-execution](decisions/2026-10-06-diagnostics-combines-bounded-evidence-independently-of-agent-execution.md)).
Wails and the read-only `diagnostics_get` MCP tool use the same service.
Records retain source identity, evidence IDs, raw text, structured fields, and
truncation status. JSON fields are exact; fields parsed from legacy console text
are best effort. CLI and Desktop share hive.log, with service_name identifying
the program. The reader accepts console text and JSON lines. CLI paths resolve
from the launch environment and the instance's Hive data directory, never a
frontend constant. Core filtering runs before viewer row and byte limits. An
explicit time bound excludes records without a valid timestamp.

The Diagnostics window mounts independently of the main app's onboarding and
terminal surfaces. It owns panel layout, display order, live polling, and tail
pinning, but it does not interpret evidence or build prompts. Opening it never
starts an agent. Go-owned prompts package bounded incident snapshots; the
selected configured agent runs only after an explicit action, through the
existing authenticated ephemeral PTY transport and shared terminal renderer.
The evidence viewer remains usable if the transport or agent is unavailable.

### Source HTTP

**Every source client is built over `sources/sourcehttp`** (ADR source-http-toolkit), which
is itself built over `appkit/httpclient`. Nothing constructs a bespoke
`*http.Client` to reach a provider API.

`sourcehttp` owns four things:

- **The failure taxonomy** — `ErrUnauthorized`, `ErrRateLimited`,
  `ErrUnreachable`, and `RateLimitError` with the server's reset time. This is
  the app's vocabulary, not a provider's: the Integrations screen maps
  unauthorized onto re-auth, and a provider pauses fetching on rate limited. A
  connector that classifies into these three gets both behaviours without the
  app learning its name. It lives here rather than in `sources/connector`
  because `connector` reaches `pipeline/store` and would drag the SQLite driver
  into every client package.
- **Status and rate-limit mapping** — `Errors.Status` maps a response onto the
  taxonomy, with a provider-supplied hook for APIs that overload 403.
  Rate-limit hints read `Retry-After` first, then `X-RateLimit-Reset`.
- **Conditional requests** — `Validators` carries ETag and Last-Modified
  between a response and the next request. An authenticated 304 is free of
  rate-limit cost, so polling an unchanged resource costs nothing.
- **A logging transport** — request, status, elapsed, and
  `X-RateLimit-Remaining` at debug level, with secret-looking query parameters
  redacted. It is a `RoundTripper`, not middleware, so it observes the request
  that reaches the wire regardless of what a caller stacks in front; a
  cancelled request logs at debug so shutdown writes no failure lines.

What it deliberately does **not** own: response caching, poll cadence, and
rate-limit cooldowns (source semantics — they stay in the provider, e.g.
`github/feed`), credential resolution (already generic in `platform/credentials`),
and provider vocabulary such as GraphQL batching or an OAuth device flow.
Retry, backoff, and pagination are absent until a second connector shows what
they should look like — the package is an extraction from one implementation
and should grow by evidence, not by anticipation.

The app's other outbound HTTP — the updater and `cmd/tools/release` — is not a source
and has not adopted it.

### Subprocess environment

On macOS the signed app is the TCC responsible process for tmux, shells, agents,
and their descendants. Both Darwin bundle variants carry the child-process
privacy usage descriptions, and every signing path applies the Apple Events
entitlement; access is still granted by the user when macOS prompts, never by an
entitlement. Full Disk Access is optional for tools that routinely enter other
apps' protected containers (ADR
[hive-acts-as-the-macos-tcc-responsible-process-for-terminal-children](decisions/2026-08-07-hive-acts-as-the-macos-tcc-responsible-process-for-terminal-children.md)).

**A command the user wrote runs in the PATH the user has, not the one the app
inherited** (ADR subprocess-environment). A desktop launch's environment is the launcher's —
macOS gives an `.app` bundle `/usr/bin:/bin:/usr/sbin:/sbin` — and session hooks
and shell actions are an open set of user commands, so no list of prefixes
substitutes for asking. `internal/platform/execenv` asks the login shell once per run
(`$SHELL -ilc /usr/bin/env`, timed out, the answer kept whether or not it
worked) and layers this process's PATH and the ADR tmux-discovery prefixes behind it; a
probe that fails degrades to exactly what the app could reach before.

Three rules follow for anything new that spawns a process on the user's behalf:

- **Take the environment from `execenv`, and resolve the binary through it too.**
  `os/exec` searches the *calling* process's PATH and ignores `Cmd.Env`, so
  setting the environment alone still fails to start a command only the resolved
  PATH knows about. `app.envExecutor` is the worked example; it is also why
  the CLI's `executil.RealExecutor` is not used.
- **A login shell in front of the command is not a substitute for it** (ADR
  0068). `$SHELL -l -c <line>` — what both terminal backends run a command
  through — is a login shell but not an interactive one, so zsh reads
  `.zprofile` and never `.zshrc`, which is where a PATH is as often set. Both
  backends therefore take an `Environ` hook wired to the resolver
  (`tmuxcc.ManagerOptions.Environ`, `ptyterm.ManagerOptions.Environ`), and the
  hook is written twice rather than extracted: ADR ephemeral-popup-terminals keeps the two backends
  siblings with no shared interface. What the resolver supplies is the **floor**
  — the login startup files that do run may still override it. For tmux the hook
  reaches the client rather than the session, because a pane inherits the
  environment of the client that created it; setting `Cmd.Env` on the
  `new-session` command is what puts an agent binary on its PATH, and no
  `new-session -e` plumbing is involved.
- **A failed command's error carries its own output, streamed or captured.**
  Hive streams hook output to `io.Discard`, so a streamed failure repeats the
  head of its stderr in the error. A captured failure returns
  `executil.CommandError`, which is the port's own contract: hive's git
  executor re-wraps only an error that is not already one, so returning it
  avoids a double wrap and gives the caller the child's output through
  `errors.As` rather than a string
  (ADR [a-failed-session-creation-is-a-retryable-draft](decisions/2026-09-16-a-failed-session-creation-is-a-retryable-draft.md)).
- **A command on a timer takes the resolver's answer, never its own probe**
  (ADR a-command-is-a-source). `sources.exec` runs on every poll tick, so `$SHELL -ilc` per run
  would charge each one the user's version-manager initialization and make a
  slow rc file a randomly-blown timeout. The resolver probes once per run and
  remembers; that is the whole point of it. On Unix the interactive probe runs
  in its own session, so its job control cannot claim the app's controlling
  terminal and leave Ctrl+C aimed at a dead process group when the probe exits.
  Aliases are the deliberate cost —
  they are interactive-shell sugar, and a config file that depends on one is not
  reproducible on another machine.

The probe answers more than PATH, and all of it is used.

**A child gets the shell's variables too, with this process winning every name
it defines** (ADR a-subprocess-inherits-the-whole-shell-environment-not-just-its-path). `EDITOR` in a `.zshrc` is the case: the probe
had it and `Environ` discarded it, so an agent CLI's "open in editor" resolved
against PATH instead (hay-kot/hive-desktop#279). What is *not* adopted is a closed list —
`SHLVL`, `_`, `PWD`, `OLDPWD`, `TERM`, `TMUX`, `TMUX_PANE`, `SHELL` — describing
the probe shell's own process rather than the child's. Two rules follow:

- **Adopt by denylist, never by allowlist.** The set of variables a tool reads
  is as open as the set of hook commands, and that is why no list of PATH
  prefixes was enough either. Only "wrong by construction" is a closed set.
- **Defined means present, not non-empty.** `overrides.env` opts out of a
  default by setting it to nothing, and a startup file must not refill it.
  `Getenv` differs on purpose — it answers what a terminal would show, where
  empty and unset are one answer.

**A hive config override the CLI takes from the environment is read through
`execenv.Getenv`, never `os.Getenv`** (ADR hive-env-overrides-resolve-through-the-login-shell): the launch that has no PATH
has no `HIVE_DEFAULT_AGENT` either, and hive folds that variable into
`agents.default` once, at config load. This process's value wins when it has one
and the login shell's answers otherwise, so the New Session form preselects the
agent hive would run rather than the one a launcher environment resolved
(`SessionsService.SessionLaunchOptions`).

### Applets

An applet is a web page in `<ConfigDir>/applets/<id>/`, usually written by an agent, and
opened in `AppletFrame`
([ADR applets-are-web-pages-with-full-access-to-the-machine](decisions/2026-10-31-applets-are-web-pages-with-full-access-to-the-machine.md)).

- **The file is the registration.** `applets.Store` hot-reloads per directory. A
  broken file keeps its last good version and reports the error on its entry.
- **A page is deliberately unrestricted.** `window.hive` (`applets/bridge.js`) reaches
  `AppletsService` through `useAppletBridge`, and runs what it is asked.
  The opaque-origin frame protects the app from a page's mistakes. Do not add
  permission checks here without revisiting the ADR.
- **The bridge answers only the applet's own pages.** A page hands `useAppletBridge` a
  `MessagePort` with a token only pages served by `Asset` hold, and everything after that
  crosses the port, because a navigated frame keeps its window. The page sends the token
  only when its parent is the top window, and `guardWailsRuntime` refuses a bound-method
  call that is not the app's own.
- **A page's files are served by `appletAssets` on the Wails asset handler**, so in the
  native build nothing outside the webview can reach them. The server build's asset
  handler is a TCP listener, so it refuses applets outside the e2e harness
  (`buildServesAppletPages`).
- **A spawned process belongs to the frame that started it.** Closing that frame, editing
  the applet, or closing the app ends the process. Settings › Applets lists what is running.
- **A page can appear on more than one surface, and its file says which.** `AppletFrame` with
  `useAppletBridge` is the whole of a surface: a session tab (`AppletTabsLayer`), the pop-up
  (`AppletHost`), the title bar slot (`AppletTitlebarSlot`), and the dropdown under it
  (`AppletDropdown`). What differs between them is one row of `SURFACES`
  (`stores/appletSurfaces.ts`). `surfaces:` in `applet.yaml` is the only registration, with a
  map per surface so a later release can add a setting without moving a key. A new extension
  point is that row, a key under `surfaces:`, and a host, not another bridge. A file that names
  no surface is a pop-up. A title bar page runs as soon as its file is valid. The switches in
  Settings write `enabled:` back to the file (`applets.SetSurface`), so there is no second list.
  A built-in has no file, so its surfaces are fixed.
- **A session tab is a layout tab, and its frame floats.** `lib/appletTabs` names it
  `applet:<id>`, one per session, and the layout places it like any view. Its iframe sits in
  the panel host's floating layer in an order no drag changes, because moving an iframe in
  the DOM reloads the page. `contentKey` re-keys the layer, so an area runs the tabs of its
  selected session only, and they keep running through a trip to another area, as its
  terminals do. A command goes to a frame on screen (`AppletFrameHandle.onScreen`), never to a
  tab the user cannot see, and a palette row shows only while its frame is. An applet that lists
  `surfaces.tab` is in a session's + menu. The menu has no row for a pop-up, which
  opens from the palette or a chord. A tab host registers with
  `setTabHost`, so the palette and a chord open an applet as a tab where one can show.
  Delete and import close saved tabs for the id, and import does it before `ConfirmImport`,
  because its catalog reload would mount the imported page in a leftover tab.
  Agents use every layout verb on `applet:<id>`, including `tab_open` and `tab_close`.
  `LayoutsService` asks `AppletsService.CheckTab` whether the file lists a tab first. This is
  the one verb on that server that runs a page, and the ADR says why that is acceptable.
- **`applet.yaml` reads forward.** A key or icon this Hive does not know is a warning on the
  entry (`applets/compat.go`). A wrong shape under a known key is an error, and a later
  `version` or an unmet `hive:` refuses with "update Hive".
- **A user can turn an applet off** (`applets.disabled`). `AppletsService.page` refuses it, so
  it serves nothing, `SetEnabled` stops what it has running, and the store closes its frames and
  drops its palette rows.
- **A data file crosses to a frame only for its own applet.** `appletAssets` reads `Referer`,
  because a foreign page in the frame has the same `null` origin as the applet's page.
- **Sharing goes through `applets/archive.go`.** `Unpack` treats a `.hiveapplet` as hostile
  and writes nothing. `AppletsService` holds the checked file in memory under a token until
  the user confirms in `AppletImportDialog`, and `Install` renames a finished directory into
  place. It never replaces an applet. `ConfirmImport` clears what `settings.yaml` holds for the
  id just before that rename, and a failed clear imports nothing. A title bar page starts when the catalog reloads after that. An export is read whole by `ExportPreview` and held under a token, so what
  `Export` writes is what the user reviewed.
- **A built-in lives in the binary** (`applets/builtin/`). The Applet Builder is one. Its
  page sends answers, and the prompt's words stay in `prompts/templates/applets.tmpl`.
- **Applets are a palette scope.** They have their own tab, and while filtering All, one
  whose title has the query comes first under its own header, because their names
  collide with documents, which outnumber them.
- **An applet adds to the palette as a command or as data.** `commands:` in `applet.yaml`
  becomes a catalog entry through `setAppletCommands`, bindable as
  `applet.<id>.<command>` with no default chord. `hive.setCommands` adds rows through
  `useApplets.pageRows`, which last as long as the frame. Both reach the page as
  `hive.on('command')`. `appletID` reads both id forms, so a keymap rule about an applet
  covers its commands too.
- **A frame hands chords to the keymap.** `bridge.js` forwards what a page did not
  `preventDefault` as a synthetic keydown on `window`, so the keymap has one path. It does
  not special-case frames: the overlay gate in `useGlobalKeymap` is what keeps a pop-up modal.

### App modes

The desktop shell has a fixed set of top-level modes — Hub, Terminal and
Agents, labelled Inbox, Code and Chats in the title bar, plus one per page —
held as a closed type (`AppMode` in `lib/appTabs.ts`) rather than a boolean
per mode. `useAppMode` derives the mode from the route's tab, so the tab and
the mode cannot disagree. The labels are UI copy and move on their own; the union, the routes
and the component names do not follow them. Each mode's `*Active` computed is a
sibling of the others (`mode.value === '<name>' && shellLoaded.value &&
!onboardingActive.value`), never an `else` branch of a two-way toggle — a
third mode written as `!terminalActive` would render underneath whichever
mode it collided with. `TitleBar` takes the same type for its `mode`, and
`router.ts`'s routes each render a null `ShellPage` component
because `App.vue`, not the router, owns what is on screen. A mode remembers
the last route it was on (`lastTerminalPath`, `lastAgentsPath`) so returning
to it resumes rather than resetting. Every tab renders once a profile
exists; an unavailable mode explains itself inside the mode rather than
disabling its tab (ADR terminal-agents-grafana-and-commands-graduate-out-of-experimental).

The title bar shows the modes as a tab strip (`TitleBarTabs`). Inbox, Code
and Chats are pinned tabs. Drive, Tasks, Action runs, Settings and applets are global tabs
the user adds, reorders and closes; `stores/useAppTabs` holds their order in
local storage and the order of visits. Every tab is a route, and
`lib/appTabs.ts` maps a route to its tab, so the route is still the one source
of what is on screen: navigating to a global tab's route adds it to the
strip, and closing the tab in front returns to the last tab visited. An
applet tab mounts its frame on first view and is then only hidden, for the
same reason Code and Chats are.

The routes are internal. Anything outside the app addresses a place with a
`hive://` URL from `internal/domain/deeplink`, and `useReveal` is the one
place that turns a `Location` into a route or an overlay. A new area adds an
`Area` value and a case there, and a link only ever navigates
([ADR hive-desktop-is-addressed-by-hive-urls-not-by-its-internal-routes](decisions/2026-10-10-hive-desktop-is-addressed-by-hive-urls-not-by-its-internal-routes.md)).

### Terminal sessions

**Changes is read-only and reads through `sessionapi`.** The Changes view is a
session's Diff tab in Code, not a route or a side pane: it needs more width than
the right slot has.
Its reads (`SessionChanges`, `SessionFileDiffs`, `SessionBranches`) go through
`sessionapi` to `gitstatus`, so they read the checkout on the machine that holds
it. A `gitstatus.DiffTarget` says what the first two compare: the working tree
against a merge base or `HEAD`, the index, or one commit. Every `git
diff` runs on a scratch copy of the index (`internal/platform/git/changes.go`),
because it otherwise rewrites the index and holds `index.lock` when it meets a
touched file, even under `--no-optional-locks`, and that lock can fail an agent's
own git command. `DiffStats` follows the same rule. A new read in that file must
too. The frontend reads diffs one batch at a time, outward from the file on screen,
and stops at the 200 open files nearest it. `@pierre/diffs` renders them: only the lines near the
viewport exist in the DOM, and highlighting runs in a worker pool (ADR
the-changes-view-renders-through-pierre-diffs).

**Image input is local file references.** Wails routes native drops to a specific
terminal host; that host captures clipboard images from webview paste events. `TerminalImagesService`
validates original paths or saves clipboard bytes through `terminalimg` under
StateDir. Images are pasted one path at a time, with no submission, into a target
captured before asynchronous preparation. The authenticated HTTP control plane
acknowledges tmux pastes; popup terminals use xterm's paste mode over their PTY.
Completed clipboard files survive detach, restart and session deletion, with a
quota that refuses new files instead of evicting existing references.
ADR terminal-image-input-is-delivered-as-local-file-references.

Terminal mode attaches one tmux control-mode client per Hive session, keyed by
the session **slug** (the tmux session name). Four pieces, and the split between
them is the constraint (ADR terminal-transport):

- **`internal/platform/tmux/control`** — the protocol: line framer, `%begin`/`%end`/`%error`
  command FIFO, notification dispatch, `%output` octal decode, one client per
  slug over `tmux -C attach`, and a per-session fan-out broker. **No transport
  and no UI** — it is driven over injectable process pipes, so it is testable
  without tmux, HTTP or Wails. It holds no environment *policy* either, but it
  does take an environment: `ManagerOptions.Environ` is wired to `execenv` at
  the composition root and is what every tmux it execs runs with (ADR tmux-runs-in-the-resolved-environment) —
  see [Subprocess environment](#subprocess-environment).
  `Manager` owns an app-lifetime context and joins
  the App-owned lifecycle behind a `stopOnce` (PR rule 8), and also runs the
  one-shot commands that keep a slug and its tmux session in step
  (`RenameSession`) — through the same `$TMUX` socket resolution an attach uses,
  or they would address a different server; tmux is spawned
  outside any request context, so an `Attach`'s context bounds only its
  handshake, and processes are killed explicitly on teardown.
- **`app.TerminalsService`** — the slug-keyed driving service both adapters
  call. It pre-validates (unknown slug, window id not in the client's window
  set, size and name bounds) so a `Kind` is chosen without matching error text,
  and it holds **no** token, base URL or stream path: the core stays
  transport-neutral. **Attach never spawns; `Start` and `Kill` are the terminal's
  lifecycle** (ADR terminal-start-is-an-offered-action) — spawning runs the session's agent command, and the
  view attaches without a click. A slug tmux is not running is a `KindNotFound`
  decided by a `has-session` probe, never by reading a dead control stream's
  message, and the frontend turns it into a panel offering to start. What a
  started session *contains* is hive's spawn configuration, reached through the
  engine (`SessionsService.StartTmuxSession` → `hive.Engine.Sessions().OpenTmuxSession`,
  detached); a kill is tmux's alone and touches no
  hive record, which is what separates it from delete and recycle. Anything that
  builds a session's windows here instead has to revisit that ADR.
- **`cmd/desktop/internal/adapter/httpapi`** — the control plane as errchain operations
  (`POST /api/terminal/…`) in the operations table, and the data plane as a raw
  WebSocket handler at its own prefix. See
  [Data-plane mount](#named-patterns).
- **`adapter/wailsui.TerminalService`** — `Available` and `Endpoint`, the
  frontend's only gate and bootstrap. `Available` must answer while the loopback
  server is down, so it composes tmux/build/platform availability with loopback
  reachability; `Endpoint` builds `{httpBaseURL, wsURL}` from the live bind plus
  the token it was handed.

A session on a server is addressed as `<server>:<slug>`. `TerminalsService`
routes it to a `tmuxcc.Manager` for that server whose `SSHRunner` runs every
tmux command over ssh (ADR a-server-s-terminal-runs-tmux-control-mode-over-ssh-and-is-addressed-as-server-slug).
The Code view lists a server's sessions with their id and slug in the same
`<server>:` form, from `SessionsService.ListServerSessions`, a call of its own
so the local list never waits on ssh. Status follows the same rule:
`ServerSessionStatuses` is a call and a poll loop apart from `SessionStatuses`.
`SessionsService` routes an id of that form to the server's session API from
the server fleet. Data that lives in the checkout, such as git status, is read
on the server through that API (`sessionapi.API.GitStatuses`), never through a
local path. The daemon shares one git read between the clients that ask within
a few seconds. The Changes view reads its diffs the same way
(`SessionChanges`, `SessionFileDiffs` and the rest). A review sent from it goes
to an agent pane that the server's daemon names (`sessionapi.API.AgentPanes`),
and the server's `tmuxcc.Manager` types it in, so a pane id is never read
against the wrong tmux. Agent diff reviews of a server session stay in the
server's hive.db, where its agents write them; `DiffReviewsService` reads and
dismisses them through the server's session API (`sessionapi.API.DiffReviews`),
and the frontend polls them because no event crosses from the server. Start asks the server to open the session's tmux session by its
own rules (`sessionapi.API.StartTmuxSession`); the terminal then attaches over
ssh. A failed list marks a server's rows offline, which is not the
same as gone: an attached terminal stays until the server answers without the
session.

The Chats view uses the same address. A server's chat id, slug and terminal
id, and its workspace dir, are `<server>:<...>`; a bare one is this machine's.
`AgentWorkspacesService` and `SchedulesService` resolve each one to the
`chats.Backend` of its host (`chatHosts`): `LocalBackend` here, or the
server's `daemonclient.Client.Chats` over `ChatCall`. They qualify every
answer and set `server` on it. A call about one host as a whole (presets, the
MCP catalogue, skill packages) takes a server name instead, because an MCP id
has no host in it. Attach, resize, activity and the review's running chats use
the server's `tmuxcc.Manager`, as Code's server sessions do.
`AgentWorkspacesService.ServerChats` reads every server at once, apart from
the local list. An open-in-editor on a server opens the path the server
resolves with `EditPaths` in the editor over SSH. A server has no file manager
that this machine can open.

**Launches are bounded adapter transactions** (ADR tmux-launches-use-owned-resource-transactions).
`internal/platform/tmux/exec` shares ownership-based allocation, observation,
option restoration, and rollback between session creation and window addition.
A process-shared lock guards launch and existence checks; pending markers support
interrupted-launch recovery. Cleanup does not inherit request cancellation.
A successful finite launch returns `multiplexer.LaunchResult.Completed`; it does
not turn a successful setup pane into a failure or remove healthy siblings.

**Terminal reports outlive their connections.** Desktop retains session-scoped
launch and runtime notices outside pooled terminal instances. Confirmed absence
shows termination and Restart; unconfirmed connection loss offers Reconnect.
A control-client reason is not an agent exit status. The CLI's status service
uses `terminal.SessionPresenceReader` to distinguish session existence from
agent detection before it announces termination.

**A first paint is a pane's scrollback, its screen at exactly the pane's
height, its mouse mode, and its cursor** (ADR terminal-first-paint-carries-scrollback) — three tmux commands per pane, replayed
as one byte stream into a fresh emulator. Mouse mode is reconstructed from
`mouse_*_flag` format variables because captured cells cannot carry the DEC
private mode that makes xterm route wheel input to the pane. **An attach paints the active
window's panes and answers; the rest are painted straight after on the
client's own lifetime** (ADR attach-paints-the-active-window-first). `capture-pane -e` is what a first paint costs — 7.5x the same
capture without escape reconstruction, linear in scrollback depth — so painting
every window before answering made attach latency scale with a session's window
count for panes the renderer could not show. A deferred pane is held from
before the synchronous paint begins, `openAll` leaves a held pane's buffer
alone, and a repaint waits for an in-flight deferred pass rather than
interleaving with it. Two invariants hold it together and
both are easy to break by accident. The screen must be written at the pane's
full height — the window's for a zoomed pane — because an emulator pins its
viewport to the last rows it was written and a short screen seats the pane's
row 0 partway down it — every cursor-addressed redraw an alternate-screen
program makes then lands that many rows off. And the cursor must be read *after* the paint gate's mark, because
output produced between the read and the captures is corrected by the replay
that follows, while output produced before the mark is discarded and never is.
History is bounded at tmux's own default `history-limit` so an unconfigured
tmux replays all of it and a configured one cannot make attach cost unbounded.
`-J` joins wrapped rows in the history only: a joined screen row re-wraps into
more rows than it was captured from and breaks the height.

**Every attach leaves a first paint on the stream, including one onto a client
that is already live.** A transport-only drop — a stalled write, a reloaded
webview — takes the emulator and leaves the control client attached, and what
that stream already delivered is not in the broker's backlog to replay, so an
attach that answered from memory would hand a fresh emulator a session it can
only render the future of. The repaint resets the broker first: the snapshot
supersedes every undelivered byte, and a subscriber still draining the dropped
stream would otherwise consume the snapshot meant for its replacement. The size
vote is a fresh attach's alone — a live client keeps the one it already cast.

**What a subscriber is owed is a byte stream, not the frames it was published
in.** tmux caps a `%output` at 2KB, so a busy pane produces ~14.5k events a
second and every fixed per-frame cost downstream is multiplied by that. The
broker folds an incoming output into the last queued event for the same pane
(ADR queued-terminal-output-coalesces). Inside a burst the pump waits up to 3 ms
for the backlog to fill a frame, because a consumer keeping up would otherwise
never let one form (ADR
a-terminal-output-burst-waits-briefly-for-a-frame-instead-of-crossing-the-webview-per-notification).
A key's echo in a quiet pane and a lifecycle event end that wait, and a merge
never goes into a head `pump` has taken. Byte accounting is unchanged, so the
overflow bound trips at the same volume, and a merged frame's capacity stays
within twice its bytes so that bound also holds for memory.

The frontend holds a small LRU pool of live attaches rather than one:
switching sessions hides the outgoing panes instead of detaching, and a cold
attach keeps the outgoing screen until the incoming one has painted, so a
switch never blanks the pane (ADR terminal-attach-pool). Detach fires on eviction, explicit
close, the session leaving the listing, and view unmount — not on switch.

**Terminal mode is mounted once and hidden, never unmounted, on the way back to
the hub** (ADR terminal-mode-is-hidden-not-unmounted) — the same rule the pop-up panel follows, and
for the same reason: an unmount is what makes the pool pay for itself again.
The mode takes an `active` prop, and that, not mount, is what attaches and restores
a session. Background revalidation (the status poll, the window-listing sweep, the
session tree) follows `usePaintedActive`, which turns true once the reveal has
painted (ADR revalidation-on-entering-a-mode-waits-until-the-mode-has-painted).
Anything the mode must not do off-screen belongs on one of those two; anything it
must keep across a trip to the hub can now simply live in the component. The preload
mounts it hidden shortly after startup, and the tree alone reads statuses and
windows once, so a first entry is a reveal too (ADR
code-and-chats-preload-after-the-hub-is-up). The attach still waits for `active`.

**Terminal style is a setting, not pane chrome.** Family, weights, line height
and tracking are `appearance.terminal_*` settings written from Settings ▸
Terminal, and the pane carries no duplicate control for any of them (ADR
the-sidebar-tree-is-the-only-window-list). A new style option takes the same
route. Text size is one of four per-surface percent scales, on Settings ▸
Appearance and repeated on the surface's own pane, with the keyboard chords writing the same settings (ADR
text-sizes-are-per-surface-percentages). A new surface with its own text marks
its root with `data-scale-surface`. The chrome's own
faces are a separate pair of settings on a separate pane — `appearance.
font_family` and `mono_font_family`, written from Settings ▸ Appearance — and a
terminal takes nothing from them (ADR the-app-s-faces-are-picked-from-installed-fonts-not-from-a-bundled-set).

**A session is a panel layout, and the tree mirrors it.** What a session shows
in Code is a tree of splits with tabbed panels at the leaves, kept in
`lib/panelLayout` and persisted per session id; the sidebar tree lists the same
tabs in the same order, so a select, close or drag on either surface is one
layout rule drawn twice (ADR a-code-session-is-a-panel-layout-that-the-tree-mirrors-and-tmux-follows,
which supersedes the one-list rule of ADR the-sidebar-tree-is-the-only-window-list).
A window's controls — close, rename, and the add on its session's row — still
live on the rows themselves. The layers are in [Session panels](#session-panels).

The Hive session row's add menu offers a terminal or a configured agent
profile. A peer agent window shares the session's checkout and record;
`SessionsService.NewAgentWindow` resolves its directory and the current
profile command, and `tmuxcc.Manager.NewCommandWindow` launches it through
the same environment and login-shell contract as `NewSession`. This does not
replay session setup or the initial window layout. The token-guarded terminal
HTTP surface owns the launch; the tmux session must already be running
(ADR peer-agent-windows-run-configured-profiles-in-the-existing-checkout).

**One tmux session in the tree belongs to no hive session: the scratch
terminal** (ADR the-scratch-terminal-is-a-tmux-session-the-desktop-owns). It is an ordinary tmux session under a reserved slug —
`Scratch`, which hive's `Slugify` cannot mint because it lowercases before it
replaces — so attach, the sweep, tabs, reorder, kill and the pool serve it
unchanged, and the desktop owns only what creating it means: one session whose
*working directory* is the user's home, which is therefore every tab's.
`TerminalsService.Start` is where that branch lives, and `Scratch()` is the
declaration the tree pins its section from. In the tree it is a group of one
that draws its heading — Terminals — and its tabs where a repository draws its
own heading and its sessions: the session row itself is not rendered, because a
group that holds one session forever buys a level of nesting and names the same
thing twice, so `Scratch` is a tmux name rather than anything on screen. Four
rules follow from it having no hive record: it is created with `tmuxcc`'s own
empty-command create, so its shell is an interactive login shell and the user's
startup files are what put their tools on its PATH — over the resolved
environment underneath, which an interactive shell has no need of (ADR subprocess-environment,
ADR tmux-runs-in-the-resolved-environment); its liveness comes from the window sweep
rather than from `SessionStatuses`, which is keyed by session id, and its tabs
are listed whatever `terminal_show_windows` says because they *are* the section;
`+` on its heading creates the session when tmux is holding none, which is
scratch-only because starting a hive session runs its agent; and rename,
recycle, delete, session details and configured actions are not offered, because
each addresses a record that does not exist. Prune is untouched — it acts on hive's listing, which the
scratch terminal is not in.

**The other tmux sessions in the tree belong to no hive session either: pinned
agent chats** (ADR a-pinned-agent-chat-is-attached-by-the-code-view-as-an-ordinary-tmux-slug). A chat is already a tmux session on this same control
plane (ADR agent-workspace-sessions-are-tmux-sessions), so pinning one adds a `Chats` section above the scratch
terminal's and its rows attach through the same pool — `useTerminalPinnedChats`
turns the pin set into `TerminalSessionRow`s keyed on `SessionView.Slug`, which
the core declares whether or not the chat is running so a stopped row still has a
pool and route key. It borrows the scratch terminal's two exemptions — liveness
off the window sweep, swept whatever `terminal_show_windows` says — and differs
in three ways: the row is a **leaf** (a chat is one conversation, so its tmux
window is not something to navigate between), starting it is
`AgentWorkspacesService.ResumeSession` rather than `TerminalsService.Start`
(there is no hive spawn configuration behind an `agentws-*` slug), and its row
menu offers only the pin's own two entries, because the Agents area owns a
chat's rename, stop and delete. The pin set is `localStorage` — an arrangement of
this sidebar, not a fact about the chat — which is also why
`TerminalSessionGroup` now carries a closed `kind` union (`chats` | `scratch` |
`repo`) instead of a `pinned` flag that had been standing for two different
things.

**A new window opens where the session's active pane is**, not where the session
was started — `#{pane_current_path}`, which is what a `cd` moves and a tab in
any terminal emulator follows (ADR a-new-tab-and-a-launcher-open-where-the-terminal-s-active-pane-is). It is spelled out on both paths because
adding a window does not require an attach: a slug with no control client gets
one from a one-shot, and tmux resolves an unset start-directory against the
client running the command — a one-shot command client is this process, so the
window would otherwise open in the app's working directory.

`TerminalsService.WorkingDirectory` is the same answer for a caller that has a
slug and needs a path, and it is read from tmux rather than from hive's session
record on purpose: the scratch terminal and a pinned chat have no record, and a
pane that has been `cd`'d somewhere is where its user is whichever kind of slug
it is. Its one caller today is a launcher with no `cwd` — see [Pop-up
terminals](#pop-up-terminals).

**The sidebar filter narrows what the tree draws and nothing else.** The
attachable set still carries every session, because the watcher that follows a
rename or a deletion reads it and a session filtered off the screen must not
read as one that went away; the attached session is not exempt from the filter
either, and stays on screen while its row is hidden. The tree's keyboard walk
reads the filtered groups, so an arrow only ever lands on a row that is drawn.
`view.focus-search` (`/`) is an ordinary global catalog command — one combo,
so the feed's search box and this filter share it, and its `run()` dispatches
on whichever is on screen — but a focused pane still keeps the key: a bare `/`
is a character, and the tree is where a search for a session starts.

**`terminal.select-window-1` … `-9` name a position in that list, not a tmux
index.** The list is what is on screen and tmux's indices have gaps as soon as a
window is closed, so `⌘3` is the third row rather than window 3. A session with
fewer windows ignores the chord instead of clamping to the last: the chord means
one window, not whichever is nearest.

**The window lifecycle is four bindable commands, not handlers on the mode.**
`terminal.new-window`, `terminal.close-window`, `terminal.next-window` and
`terminal.prev-window` act on the attached session and its active window,
dispatched from App.vue through `lib/terminalTree`'s handles like every other
`terminal.*` command — so they answer from the session tree and from a focused
pane alike, and rebinding them is an ordinary settings change. Two things they
do not share with the numbered jumps: they **escape** a pane rather than pierce
it, like every ⌘ binding (see Pop-up terminals), and next/prev **wrap**, where the tree's own walk
clamps — a session's windows are a ring in every terminal emulator, and there is
nowhere else for "next" to go from the last one. A window this view created
takes focus when tmux announces it; one another client opened does not, because
it must not pull the keyboard out of the pane in front of the user.

**A window is its panes, laid out by tmux, one emulator each** (ADR pane-splits-render-one-emulator-per-tmux-pane-over-the-window-s-layout).
`tmuxcc` parses the layout string tmux sends on every `%layout-change` and
lists on every `list-windows` row into a `Layout` tree, keeps it on `Window`
beside `Zoomed`, and forwards output from every pane a tracked window owns; the
window event carries `activePane`, `zoomed` and `layout`, and `layout-changed`
is the kind a resize, a split, a closed pane and a zoom all arrive as, since
the window's size is its layout's root box. Every window event is a consistent
snapshot: tmux announces a split and a kill in two notifications, and between
them the active pane is not one of the layout's leaves, so `tmuxcc` withholds
the window until the next notification completes it and publishes one
`layout-changed`; a consumer reads name, size, layout and active pane off every
kind. The frontend measures one cell off
the first pane it opens and places each pane's host in the window's box at the
layout's cells; the size vote is the window box's, computed with the fit
addon's arithmetic rather than the addon, which can only measure its own
terminal's host. Five rules are load-bearing:

- **Client frames name a pane, never a window — wire v2.** The keystrokes
  that follow a click into a pane go out while the `select-pane` the click
  caused is still in flight, so resolving them to the window's active pane on
  the server would land them in the pane the user just left.
- **The keyboard is tmux's active pane.** A click moves the tab's active pane
  at once and tells tmux; tmux's announcement — from that click, another
  client, a split or a kill — moves DOM focus onto the new active pane when
  the keyboard was already in that window, and leaves it alone otherwise.
- **A divider drag is `resize-pane -x/-y` on the cell before it.** tmux moves
  the divider on the far side of the cell it resizes, so the frontend names a
  pane inside the cell ahead of the border and the absolute size it should
  end up at, clamped so the cell after it keeps a column; tmux's answer is
  what redraws the panes, and nothing moves a pane locally. Requests coalesce
  to one in flight with the latest waiting.
- **A zoomed pane draws over the whole window and its siblings keep their
  emulators** at their layout size, current and hidden, so unzooming is a
  reposition rather than a repaint.
- **The pane verbs are `POST /api/terminal/panes/{split,select,close,foreground,resize,zoom}`
  and six bindable commands**: `terminal.split-right`, `-split-down`,
  `-close-pane` and `-zoom-pane` escape a focused pane like the window
  lifecycle; `terminal.focus-pane-{left,right,up,down}` pierce, because the
  escape form cannot carry their alt chord. `select` takes tmux's own
  `-L/-R/-U/-D` as a direction. Closing a pane is gated by the same
  process-state check as closing a tab, asked of the one pane
  (`requestClosePane` beside `requestCloseWindow`).

**A close asks what the tab is running, and asks the processes rather than the
screen** (ADR closing-a-terminal-tab-is-guarded-by-process-state-not-by-pane-output). `TerminalsService.WindowForeground` answers `running` false only
when every live pane of a window is a shell waiting at its prompt, and
`POST /api/terminal/windows/foreground` is what both close paths — the row's
button and `terminal.close-window` — ask before they kill anything;
`requestCloseWindow` in the mode is where they converge, so a third path is one
line away from the same guard. Two pane facts decide it and neither is enough
alone: `#{pane_current_command}` names the foreground process, which tells an
agent from a shell but reads a running `#!/bin/bash` script as a prompt; and
whether `#{pane_pid}` holds its tty's foreground process group, which catches
that script but reads an agent as a prompt, since tmux execs a window's command
in place of the pane's own process. Anything unreadable answers `running`, and
the question is asked at the moment of the close rather than swept with the
window listing — what a pane runs changes with nothing announced.

**Window order on screen is the layout's, tmux follows it, and a reorder is a
move rather than a swap.** The tabs and the tree draw the layout's order, and a
window tab that moves moves its window in tmux to the matching position so the
numbered chords agree (ADR a-code-session-is-a-panel-layout-that-the-tree-mirrors-and-tmux-follows).
`POST /api/terminal/windows/move` takes a window id and the index it ends up at,
because a reorder means a destination and not a neighbour; the core reads the
current order and picks the tmux insertion that expresses it, anchored on a
window id since the move renumbers the very indices an anchor would be read
from. Three rules hold it together and each answers something tmux does:

- **The answer is a window set, not an acknowledgement.** The order is session
  state every attached client shares, so the move replies with what tmux settled
  on. A merge of two panels can leave tmux's order different from the tabs',
  and one move cannot always repair it, so the view reads windows in tab order
  (`inTabOrder`) rather than repairing tmux.
- **A move is an unlink and a relink**, so tmux announces the window it moved as
  closed. `tmuxcc` suppresses that close for the window in flight — acting on it
  tears the tab and its terminal down, and the reconcile behind it can only
  rebuild them blank.
- **`-d` follows the moved window.** tmux selects whatever it moves, and `-d` on
  the window that is already selected deselects it, so the flag is passed exactly
  when the moved window is not the active one. Either flag fixed loses the
  selection in one of the two cases, and a reorder is not a selection.

Indices are renumbered after the insert (`move-window -r`), because an insert
leaves a hole where the window came from and an index is what tmux's own key
bindings and every other attached client address a window by. The controller's
window order comes from `list-windows` and nothing else: a reorder changes no
window, so a set that keeps discovery order would never notice one.

Live terminal status is a separate pull projection from session lifecycle
state: `SessionSummary.State` remains active/recycled/corrupted, while
`SessionsService.SessionStatuses` reports whether each tmux session is running
and active/approval/ready/missing agent activity keyed by stable tmux window id.
The session row renders liveness; activity belongs to the window row. Terminal
mode polls that projection only while mounted, at Hive's configured tmux
interval. `SessionsService.SessionStatuses` projects hive's status onto window
ids and drops captured pane content and provider errors before the Wails
boundary. Status detection and Hive session
lifecycle share `internal/platform/tmux/exec`; Desktop's composition
root configures its runner so both use the same resolved binary, environment,
and tmux server socket as control-mode attaches.

The slug is load-bearing in both products, so **`session.Slug` must equal the
live tmux session name**. Hive's `RenameSession` now updates the multiplexer
through its injected lifecycle adapter and persists the actual target. Desktop
still preflights the rename so a tmux collision aborts before the record moves,
and rolls the live name back if Hive's update fails. The Desktop composition
wrapper routes Hive's follow-up through `tmuxcc.Manager`, which treats the
already-renamed source as a successful no-op and keeps control-mode client state
in step. Desktop also rejects a slug collision up front because the table has no
uniqueness constraint. ADR session-rename-keeps-slug-and-tmux-in-step. A change
that gives the slug a second identity, or that makes something else the attach
target, has to revisit that ADR rather than work around it.

Session lifecycle (read, rename, delete, recycle, prune, and spawning the tmux
session a slug names) reaches hive through `SessionsService`, which calls the
engine's session service. Launching is separate: it is a dispatch action an
output command holds (`dispatch.RepositoryLauncher`), and it has no business
holding a delete. Delete, recycle and prune run through
`jobs.Track` like `CreateSession` does — they do git and worktree work — so
`jobs:updated` is what refreshes the list after the app's own work. The CLI
writes the same `hive.db` from another process and has no way to signal this
one, so the sessions probe on `hivewatch.Watcher` re-reads the session set
every two seconds and publishes `SessionsUpdated` (degraded to
`sessions:updated`) when it differs; that is what lands a `hive batch` session
in the sidebar. hc tasks follow the same path through a tasks probe and
`tasks:updated` (ADR hive-desktop-observes-shared-hive-db-state-through-one-core-poller-with-registered-probes). The frontend follows a session by **id** across
either reload so a rename is told apart from a deletion. Anything
destructive is gated on `SessionRisk`, whose payload names the uncommitted or
unpushed work at stake and whether recycling this session is really a delete (it
is, for a worktree session).

**A session this app created for inbox items stays findable from every one of
them** ([ADR a-session-can-link-to-many-inbox-items](decisions/2026-09-17-a-session-can-link-to-many-inbox-items.md)). The association is the
many-to-many `item_session` table in `desktop-pipeline.db`, keyed by hive's
session id plus the item's coordinates. It is never written into hive's own
record, whose model must not learn what an inbox item is. Five rules are
load-bearing:

- **The item is named by its coordinates** (`profile_id`, `source_kind`,
  `source_scope`, `external_id`), not by `inbox_item.id`, and the table has no
  foreign key. A replay deletes and rebuilds every row a profile owns, so a row
  id would drop the associations on an ordinary flow edit. Anything that
  rewrites those columns has to move the links with them —
  `resolveInboxItemScoped`'s scope heal does, and `PurgeProfile` drops them.
- **Nothing about the session is mirrored.** `SessionsService.ItemSessions`
  reads name, slug, repo, state and liveness from hive on every call, so a
  session renamed outside the app cannot be shown under its old name.
- **The read is what reconciles.** A link hive cannot account for is dropped —
  but only behind a *successful* listing, because a failed one is not evidence a
  session is gone.
- **One session may link to many items.** A multi-item draft and its prompt are
  built in Go from the ordered inbox ids. The create path launches exactly one
  hive session, then records it against every unique resolved origin. A shared
  repository is preselected only when every item resolves to the same one.
- **The item an action ran against travels on the `output_command` row.** Its
  dedup key is the occurrence key, which names no item, so `actionSinks` carries
  the source identity the way `notifySinks` already does and the enqueue records
  it. `OutputData.Origin` is how it reaches an executor; a launcher records the
  link and never fails the launch over it.

**Item action dispatch uses claims, not an execution mutex** (ADR
action-commands-use-durable-claims-and-bounded-dispatch-lanes). The store
atomically changes one eligible row to `running`, increments its attempt count,
and assigns a claim token. Every terminal or retry transition must match that
token. Manual and automatic actions have separate bounded execution lanes, so
an interactive shell action can remain truthfully running until exit without
starving flow outputs. Manual invocation returns the accepted run immediately;
`jobs:updated` makes the detail card re-read its durable outcome. Actual app
quit cancels and joins active commands before SQLite closes. Window hiding does
not stop them. Recovery fails residual running commands because their external
side effects may already have happened.

**A `launch-session` action targets either a repository or an agent workspace**
([ADR a-launch-session-action-targets-either-a-repository-or-an-agent-workspace](decisions/2026-09-18-a-launch-session-action-targets-either-a-repository-or-an-agent-workspace.md)).
`repo_template` and `workspace` are mutually exclusive fixed targets; either is
headless, while neither opens the interactive target picker. Dispatch selects
between the Hive session launcher and `AgentWorkspacesService` through
consumer-defined ports. A workspace launch resolves the current workspace,
regenerates its files, requires a command that carries `.Prompt` through
`shq`, and starts a detached `agentws-*` chat. It has no Hive session record;
its item link is a row in `item_chat`, which cascades with the chat
([ADR a-flow-launch-node-is-a-launch-session-action-declared-inline](decisions/2026-10-02-a-flow-launch-node-is-a-launch-session-action-declared-inline.md)).

**A flow `launch-session` or `launch-chat` node is that action declared inline**
([ADR a-flow-launch-node-is-a-launch-session-action-declared-inline](decisions/2026-10-02-a-flow-launch-node-is-a-launch-session-action-declared-inline.md)).
It commits a `launch` output under the synthetic id `launch:<flow>/<node>`,
which `dispatch.FlowActions` resolves from the live flow set the way it resolves
a notify node, and the launch-session executor runs it. The output dedups on
the item key rather than the occurrence key, so one item launches once per
node however often it changes. That command row is the only guard, so
retention keeps a terminal `launch:` row while its item exists.

**A flow `publish-message` or `create-task` node is an inline action the same
way** ([ADR flow-publish-message-and-create-task-nodes-are-inline-actions](decisions/2026-11-23-flow-publish-message-and-create-task-nodes-are-inline-actions.md)).
A `publish-message` node commits a `publish` output under `publish:<flow>/<node>`
that `FlowActions` projects onto the catalog's publish-message executor; it
dedups on the occurrence key, because a message reports an event. A
`create-task` node commits a `task` output under `task:<flow>/<node>` that runs
the create-task executor, which has no `actions.yml` type; it dedups on the item
key like a launch, and retention keeps its row while the item exists.

**A repository `launch-session` action's `post_hook` runs after the session
exists, and its failure is not the action's.** The hook is a shell command rendered over the
same data as the action's other templates with `.Session` bound to the session
just created, run in that checkout through the shared `runShell` helper.
Everything after `LaunchSession` returns follows the same rule as the item link
above: report the failure in `ExecutionResult.Log`, never as the executor's
error, because a failed command is retried and a retry here creates a second
session.

**The user's own operations on a session are `actions.yml` entries, not a second
config** (ADR actions-target-terminal-sessions-and-windows). An action declares its surfaces in `targets:` — `item`
(the default, and what every pre-terminal action means), `session`, `window` —
and `SessionsService` owns the three methods behind them: `TerminalActionViews`,
`InvokeTerminalAction`, `RenderTerminalClipboardAction`. Three rules are
load-bearing:

- **The caller sends identity, the core resolves the rest.**
  `dispatch.TerminalTarget` is a slug and an optional tmux window id;
  `.Session.Path`, `.Session.Repo` and the rest come from the session record at
  invocation time, so nothing lets a client choose the path a command runs in.
  `OutputData.Session`/`.Window` are nil on the item path, which is what makes a
  template reading the wrong surface fail rather than render blank.
- **A terminal action enqueues no `output_command`.** The durable command's
  `UNIQUE (action_id, key)` exists to stop an already-run action from re-firing,
  and a manual operation against live local state must stay repeatable and must
  not replay after a restart. It runs through the same `Dispatcher` — now built
  by `App` and shared with the output worker — inside `jobs.Track`, and the tail
  of stderr goes into the job's failure reason because there is no durable row
  holding its streams.
- **`launch-session` is refused on a terminal target**, in `validateActions` via
  `TerminalCapable`, so the refusal lands when the catalog is authored.

**Which tmux runs is `internal/platform/tmux/bin`'s answer, not `$PATH`'s** (ADR
0039). A desktop launch inherits no shell `$PATH`, so the resolver checks
`paths.tmux`, then `$PATH`, then the prefixes package managers install
into, and remembers only success — installing tmux does not need a relaunch.
`tmuxcc` holds none of that policy: it takes a `func() (string, error)` and the
resolved path travels on `Options.Binary`. Hive session lifecycle and status
use the shared tmux adapter. The composition root configures its executable
runner with the same binary resolver, subprocess environment, and inherited
tmux socket as the control-mode client.

The bearer token is minted per run in `cmd/desktop/main.go` and
passed to the two
adapters that need it, so no core type carries a transport credential. Terminal
availability is gated on `http.enabled` — no loopback server, no terminal — and
that, a missing tmux, tmux `< 3.2`, and the `-tags server` build all surface
through the same unavailable-with-a-reason state.

The reader goroutine always drains tmux's stdout, because command replies share
that pipe with notifications; notification dispatch and broker publish are
therefore non-blocking. The broker's per-session buffer is bounded **by bytes
and by event count** — only output is worth bytes, so the count is what bounds a
backlog of window events. There is no drop-oldest (it corrupts emulator state)
and no tmux `pause-after`. Both bounds admit **only droppable events**, and only
a droppable event may trip one: a lifecycle event that tripped the bound would
be discarded by the same branch that drops for overflow, leaving the stream with
nothing saying what happened to it.

**Crossing the bound degrades the stream rather than ending it** (ADR terminal-overflow-resyncs-the-view-instead-of-ending-the-stream).
The broker's `resync` drops the backlog and lifts the overflow state *keeping
the subscriber* — the difference from `reset`, which exists to hand the snapshot
to a replacement — a `degraded` lifecycle frame says output was lost, and the
same `paintEveryWindow` an attach and a repaint run puts every window back on
screen. Reusing that path is what makes the recovery non-lossy: the snapshot
carries the pane's scrollback, so the flood the user wants to read survives the
bytes that carried it. The frontend resets each emulator on the frame — the
snapshot's own scrollback would otherwise replay lines the pane is already
showing — and raises a dismissible notice, because a recovery that hides the gap
is worse than the teardown it replaced. **The fatal path is still there** for a
resync already in flight, a resync inside its cooldown, or a repaint that
errors: those end the stream with `EXITED(overflow)` and the frontend
re-attaches, exactly as before.

**Size is a negotiation this app is only one voice in.** Every client attached
to a session renders the same grid per window, and tmux's `window-size` option
decides whose size that is — by default the most recently used client's — so a
resize is a vote and the window event is the answer. Two rules follow, and both
are load-bearing because a vote reaches every other client attached to that
session:

- **Never vote a size nothing measured.** Attach carries the last size this app
  window measured, or `0x0`, which sets no client size at all — tmux ignores a
  control client until it sets one, so the session keeps the size its other
  clients gave it. A placeholder would resize the session, and the agent
  redrawing inside it, before anything had been measured. The one deliberate
  exception is the image redraw: after a paint pass the client narrows each
  window marked `@hive-kitty-images` by a column with `resize-window` and puts
  its `window-size` back 150 ms later, so Pi draws its images again
  (ADR kitty-graphics-render-from-the-pane-stream-through-a-private-osc).
- **A vote tmux does not grant is reported, not retried.** The frontend
  compares its vote against the granted size and names the constraint; nothing
  re-votes to win the size back from the other client.

On the frontend, a pane on screen **renders through the WebGL atlas renderer**
when it can — xterm 6 has no canvas renderer, so the DOM renderer is the only
fallback — because only an atlas renderer strokes box
drawing and underlines to the cell's device-pixel bounds; xterm's DOM renderer
cannot join either across cells at any size or device pixel ratio. Four rules
follow and are the ones to keep (ADRs terminal-atlas-renderer, terminal-renderer-claimed-on-activation,
xterm-6-drops-the-canvas-renderer-so-the-dom-renderer-is-the-only-fallback): the renderer is claimed after
`term.open()` and never before, and **when the window is first shown rather than
when a pane mounts** — the pool mounts a host per pane of every window of every
attached session, and claiming at mount spends a GL context per background pane
and walks the page past WebKit's per-page limit, where the context it costs is
another session's pane; a pane that ends up on the DOM renderer is a logged
degradation path, not a supported one, and a failed WebGL claim or a lost
context is recorded so the next activation retries rather than stranding the
pane there; **do not set
`lineHeight` or `letterSpacing`** — every renderer quantises both to whole
device pixels, so neither can tune a cell onto a cleaner boundary and a
`lineHeight` above 1 pads the glyph off the edge box drawing has to reach; and
the addon majors are pinned to the xterm core major, since they reach into
`Terminal._core` for private services.

Kitty graphics bypass the cells. A stream filter in front of `term.write`
rewrites each Kitty APC into a private OSC carrying a per-terminal nonce, and
`lib/kitty` draws its placements on a canvas layer over the screen, anchored to
xterm markers (ADR kitty-graphics-render-from-the-pane-stream-through-a-private-osc).

#### Session panels

A Code session is a **panel layout**: a tree of splits with tabbed panels at the
leaves, as in tmux, with a tmux window or a view (Drive, Diff, Tasks) behind
each tab (ADR a-code-session-is-a-panel-layout-that-the-tree-mirrors-and-tmux-follows).
"Pane" is tmux's word and stays with tmux's panes inside a window; the app's
tiling leaf is a panel. The layers, and what each is allowed to know:

- **`lib/panelLayout`** is the tiling and knows nothing about its tabs. A tab
  is `{ id, kind, params? }`; the layout places, splits, merges, resizes and
  syncs tabs, and reads neither `kind` nor `params`. Every rule returns the
  same object when nothing changed, which is what lets `usePanelLayouts` skip
  a storage write on a poll.
- **`lib/windowTabs`** binds tmux's window as one tab kind: a window has
  exactly one tab, `windowIdOf(tab)` is the only reader of how its id is
  spelled, and `reconcileWindows` makes the window tabs mirror the session's
  windows. Which windows exist is tmux's to say; their order on screen is the
  layout's, and a moved tab moves its window in tmux to match.
- **`components/terminal/panelViews.ts`** declares each view once: kind,
  label, icon, and which sessions offer it. The picker, the add menus, the tab
  row and the tree read it. A view is open once per session, so its tab id is
  its kind, and a view's own state (the Drive scope) rides on its tab's
  `params` and goes with the tab. A new view is one entry here and one branch
  in the Code host's content slot.
- **`useSessionPanels(source)`** keeps a layout and a `PanelWindowSource` in
  step: window ids, the active window, closed and pending flags, and select,
  move, render and focus. It imports neither the pool, the tree nor the
  session ops. `useCodePanels` builds the source from the attach pool and adds
  what only Code has: new windows and agents, and the sweep that drops the
  layout of a session that is gone.
- **`components/panels/PanelLayoutHost`** draws a layout: panel boxes, tab
  rows, dividers, tab drag and split resize, with the layout rules applied
  through the `apply` it is handed. It takes content through slots and emits
  `close-tab` alone, because closing a window tab asks tmux first. The Code
  host, `TerminalPaneColumn`, fills the slots: the view components, the picker,
  the session's actions, and the floating layer.
- **Terminals render in a floating layer the host positions, not inside a
  panel.** An xterm element is bound for its lifetime and the pool keeps every
  session's terminals mounted, so panel content cannot own them. The host
  computes one geometry and exposes it to the floating slot; nothing else may
  compute where a panel's content box is.

Two rules for a view: it owns no close (the host draws the control and handles
Escape), and one mounted behind another tab takes no keys (`keysActive`).
Neither Code nor Chats has a right Drive pane: Drive is a tab in both, and the
title bar's right toggle names the Inbox preview and the Drive page's comments
alone.

**Chats is the second host.** `components/agents/useChatPanels.ts` builds a
`PanelWindowSource` from the open chat's pane state: one window, the chat's
terminal, so select, move and render are no-ops and `pending` covers a resume
whose window is not known yet. `AgentsMode.vue` hosts `PanelLayoutHost`, places
the chat's xterm element in the floating layer, offers one view (Drive) from
`ChatTabAdd` and the picker, and closes the window tab the way the sidebar's
Stop does. Layouts live in their own store, `useChatPanelLayouts`
(`hive.chats.panel-layouts`), keyed by chat id: a chat pinned to Code shares
its id, and Code's sweep drops keys it does not know. Closing or deleting a
chat forgets its layout; an agent that exits keeps it. The Agents sidebar does
not mirror a chat's tabs. `components/panels/useSessionLayout.ts` is the one
way into a session's layout from outside it, for both hosts: `?doc` on the
host's route opens the Drive tab and is consumed, and an agent's
`session:layout` is dispatched by verb to the host's handlers, honored only
for the session on screen and only for a view the host offers. The wire's tab
reference (`view` plus `window`, and the anchor's) becomes a tab id in
`components/panels/sessionTabRefs.ts`, the one place that maps `drive` to the
frontend's `docs` kind and a chat's `terminal` to its pane's window; the same
file holds the rule each verb applies (`openViewRule`, `moveRule`,
`focusRule`, `closePanelRule`, `resizeRule`, `turnRule`) so the two hosts
share them. `lib/panelLayout` grew the rules the verbs need: `addTabBeside`
and `placeTabBeside` take an axis and an anchor panel, `moveTabBehind`,
`moveTabToSplit`, `focusTab`, `parentSplitOf` with `resizeSplitFor` and
`turnSplitFor`. A `terminal` ask names a tmux window the backend created
detached or found; the tab itself still arrives through the reconcile, and
`useSessionPanels.placeArrivingWindow` only decides where it lands: nowhere
special for `behind`, a new split on the anchor for `beside` or `below`,
whether the tab is already there or the event beat the listing. Each layout
store reports its map and the key on screen to Go (`lib/layoutReport.ts`,
`LayoutService.Report`), which is how `layout_get` answers.

#### Pop-up terminals

`cmd/desktop/internal/app/ptyterm` is the *other* terminal backend, and the rule for which
one serves a request is the session: **a terminal that belongs to a hive
session, or to an agent workspace's own durable session record, is tmux's; a
terminal that belongs to a moment is this one's** (ADR ephemeral-popup-terminals; ADR agent-workspace-sessions-are-tmux-sessions moved
agent workspace sessions onto tmux, so the pop-up is `ptyterm`'s only caller
now). It owns a PTY and the process on the far end directly — no multiplexer,
no discovered binary, no negotiation — and every terminal it opens dies with
the app.

Three rules govern it, and each is a consequence of that:

- **A terminal is addressed by an id, and minting one is the default rather
  than the rule.** `Open` mints an id (never a slug) when the caller supplies
  none — the pop-up always takes this path, since nothing about it wants to be
  addressable. A caller that already knows the id it wants to reattach to may
  supply its own instead (`Spec.ID`); a caller-supplied id collides with
  `ErrIDInUse`, not a second terminal (ADR ptyterm-terminals-are-caller-addressed) — no caller currently
  exercises this since the pop-up is the one caller left and always mints.
- **The manager caps concurrent terminals at `maxConcurrentSessions` (8).**
  The terminal past the cap returns `ErrTooManyTerminals` and spawns no
  process, and closing one makes room for the next (ADR ptyterm-terminals-are-caller-addressed). Agent workspace
  sessions have their own, separate cap now — a count of live `agentws-*` tmux
  sessions (ADR agent-workspace-sessions-are-tmux-sessions) — since they are no longer this manager's terminals.
- **A launch is a directory and a shell command line.** The directory resolves
  launcher cwd → the slug's terminal → explicit path → home; the command runs
  through a login shell so the user's own aliases resolve it, over `execenv`'s
  resolved environment as the floor rather than instead of it (ADR subprocess-environment, ADR
  0068), and empty means an interactive shell. A named launcher is that spec
  with config in front of it — add the config, not another launch path.
  **The home fallback is the bare shell's alone.** A launcher with no configured
  `cwd` is session-scoped: the core refuses it without a slug (`KindInvalid`),
  drops any `Dir` sent beside one, and answers a slug that names neither a live
  terminal nor a session with `KindNotFound` rather than opening somewhere else
  (ADR quick-terminal-launchers-are-session-scoped). That is in
  `PopupTerminalsService`, so an HTTP API caller is bound by it too.

  **A slug resolves to its terminal's active pane, and to the session's checkout
  only when tmux is not running it** (ADR a-new-tab-and-a-launcher-open-where-the-terminal-s-active-pane-is). `TerminalsService.WorkingDirectory` is the
  first question and `SessionsService.SessionDirectory` the fallback, which is
  what puts every row in the Code view's tree in reach: the scratch terminal and
  a pinned chat have no hive record to ask about, and a pane that has been
  `cd`'d somewhere is where its user is on any of them. The fallback lives here
  rather than in the terminal domain because it is this service that needs
  somewhere to open.
- **A launcher is an entry in actions.yml's `launchers:` list, opened by id**
  (ADR launchers-are-their-own-list-in-actions-yml). It is deliberately *not* an action: every surface in the `targets`
  vocabulary dispatches and a pop-up does not, so it shares the file — one
  loader, one watcher, one last-good reload — and none of the action envelope.
  Its `command` and `cwd` are used as written rather than rendered, because a
  login shell in the working directory is the only context a launcher needs.
  Each one is a bindable command, `launcher.<id>`, unbound by default; a launch
  that differs from the live one replaces it, since one pop-up is open at a
  time. `PopupLauncher.requiresSession` — a launcher with no `cwd` — is the
  core's answer to where it may run, and the frontend takes the command's
  context from it (`terminal-session`) rather than re-deriving one, so the
  keymap and the palette gate on what the core enforces (ADR quick-terminal-launchers-are-session-scoped).
- **The PTY is spawned at the grid the pane measured.** The panel is built and
  measured first, and the launch carries its cols/rows; the server applies them,
  because one client renders this PTY and a measurement here is the size rather
  than a vote. Sizing it afterwards is what a TUI sees as a full screen at the
  fallback grid followed by a SIGWINCH reflow — the pop-up appearing small and
  snapping wider. A pane with no box to measure sends nothing and takes the
  server's default; it must never send a placeholder.
- **`/api/terminal/popup/…` is its own path space under the terminal prefix**,
  covered by that prefix's bearer token and CORS policy for the same reason
  (ADR terminal-transport): a pop-up spawns a shell, which is arbitrary command execution.
  Its data plane is `/api/terminal/pty/stream`, carrying one terminal per
  socket, so its frames carry no window or pane ids and are not the tmux
  stream's. `/api/terminal/agents/…` sits under the same prefix for the same
  reason but is control-plane only since ADR agent-workspace-sessions-are-tmux-sessions: an agent workspace
  session's data plane is the tmux stream (`/api/terminal/stream`), the same
  one a hive session's terminal rides, addressed by the tmux session name
  `AgentWorkspacesService` gives it rather than a hive slug.
- **Hiding the panel keeps the shell; exiting the shell takes the panel.** The
  toggle opens a terminal outright, returns to a running one, and hands focus
  back where it came from on the way out. Anything that adds a step between the
  shortcut and a prompt is working against what this is for.
- **A focused pane keeps every key it can use, and a short list gets one back**
  — in two ways, which is the distinction to get right before adding to it.

  A command **pierces** when the catalog marks it `piercesPane`: it is claimed
  on the binding alone, whatever modifiers it carries. The pop-up toggle
  and `tasks.toggle`, because the combo that opens an overlay
  has to close it, and
  `drive.toggle`, because the chat that wrote a document is a focused pane and
  the chord that opens the page from there has to work from inside it;
  `terminal.focus-sidebar` and `agents.focus-sidebar`, because reaching the list
  is the way back out — only that half of the focus pair, since the chord moving
  focus *into* a pane is unreachable from inside one; and
  `terminal.select-window-1` … `-9`, because a jump between windows is only
  ever wanted from inside the one being left. A launcher chord pierces for the
  pop-up's reason without being in the static catalog, and only where its own
  context is active, so a session-scoped one leaves the key to the pane outside
  a session (ADR quick-terminal-launchers-are-session-scoped). Where `mod` is
  Ctrl these take a readline chord away from the pane, which is the price of a
  chord that has to work from inside one.

  Every other command **escapes**: any binding whose first step uses `mod` is
  claimed through `terminalEscapeCombo`, which takes Command chords and
  Ctrl+Shift where there is no Command, dropping that Shift so one configured
  combo matches on both (ADR a-binding-that-starts-with-the-primary-modifier-works-from-a-terminal-pane).
  There is no per-command opt-in: a user who binds ⌘I to Go to Inbox gets it
  from a pane without anything in the catalog changing. That is what leaves a
  bare Ctrl+K as readline's kill-to-end-of-line and Ctrl+T as its
  transpose-chars while ⌘K and ⌘T are the app's. A shifted binding cannot
  escape where `mod` is Ctrl, so a terminal command whose macOS chord is shifted
  carries `ctrlDefaultCombos`, an unshifted default for that platform
  (`terminal.split-down`: ⌘⇧D, Ctrl+Shift+O). Prefer escaping: piercing is for
  a chord the escape form cannot carry. `piercesPane: 'non-mac'` covers a
  Linux default that must use bare Ctrl while macOS keeps Ctrl for the
  pane. An alt chord never escapes — `terminalEscapeCombo` qualifies only
  Command and Ctrl+Shift. Widening it to accept alt was rejected: it would hand
  every alt binding to the app and take readline's meta chords and tmux's alt
  bindings away from the shell for anyone who has one. Anything that pierces
  has to answer why a pane may not have the key.

  A `terminal-pane` command claims its chord only while one of the Code view's
  panes has focus, and resolves ahead of every other command there:
  `terminal.find` takes ⌘F over a pane, and `view.focus-search` keeps it
  everywhere else.

  Both are two-sided: the dispatcher must act on the chord *and* xterm's
  `attachCustomKeyEventHandler` must decline it, or the pane writes it to tmux
  as well. Every emulator declines through the same check,
  `appClaimsPaneKey` in `lib/terminalKeys.ts`. Both sides resolve through the live keymap, so a rebind moves them
  together.
- **A sequence start answers to the same rule as a bare chord.** It never
  fires into an editable target or under an overlay, and over a focused pane
  it starts only on the escape chord: ⌘G I works from a pane, `g i` does not.
  While a sequence the pane started is pending, xterm declines every key, and
  a key that does not continue it is dropped, as it is anywhere else. A
  pending sequence that began outside the pane is cleared by the first key the
  pane sees (ADR keybindings-are-chord-sequences-not-a-leader-key, ADR a-binding-that-starts-with-the-primary-modifier-works-from-a-terminal-pane).
- **A pane takes focus for the mouse, not for the arrows.** `paneMayAutoFocus`
  gates the automatic `term.focus()` calls — the ones on attach, on reveal, and
  on a window switch — because walking the session tree past a session is not an
  intent to type in it, and a pane that grabbed focus mid-walk would send the
  next arrow to tmux. Explicit requests (Enter, the focus chord, the scroll
  pill) call `focusActive()` directly and do not consult it. The latch records
  the last input to move the selection rather than bracketing one activation:
  the calls it gates are spread across an attach that may not paint for a
  second.
- **Widget-local keys are not catalog commands.** A combo resolves to exactly
  one command — the first in the catalog claiming it — so `context` narrows when
  a command fires but does not let two commands share a chord. The session
  tree's `↑`/`↓`/`j`/`k` would have had to fight the feed's `j`/`k` for the same
  combo, so they are handlers on the widget that owns focus, as the command
  palette's own arrows already were.
- **The panel's box is derived from the window, never stored.** Centred, a fixed
  fraction of it, following a resize; not draggable and not resizable for now.
  Restoring either means answering how a remembered box stays honest against a
  window that changed since — a stored one that does not is a bug that presents
  as the pop-up ignoring its own setting.

Do not build a shared interface across the two backends, and do not extend one
because the other has something: they answer different questions, and the
overlap in vocabulary is a coincidence of both being terminals.

**The command palette's rules sit beside the keymap doctrine above.**
`palette/scopes.ts` is the one place a scope's sigil, label and placeholder are declared (ADR palette-scopes-are-filters-over-one-list) —
adding a scope is an entry there, not a change scattered across
`useCommands`/`CommandPalette.vue`. A sigil (`@`, `>`, `#`, `!`) is grammar, not a
separate command: `useCommandPalette.setQuery` absorbs it only as the first
character of an empty query, so mid-edit it is a literal character rather than
a scope switch. A row that cannot run where you stand is hidden, never shown
disabled, matching the launcher palette row's own choice (ADR quick-terminal-launchers-are-session-scoped).
And Go to is global: a row meant to be reachable from anywhere registers at
the App level (`useAppPaletteRows`) off a module-scoped source
(`useTerminalSessions`, `useAttachedTerminalWindows`, `useAgentSessionsAll`),
never inside a lazily-mounted mode component, so it exists before that mode
has ever mounted. Drive documents register the same way off `useDrive` but show
only in the Drive scope, so they never crowd out a command. A row's title and group follow one more rule: a command row
keeps its catalog verb title unchanged, since Settings › Keyboard reads the
same string, while a dynamic object row (a feed, a chat, a document, a session,
a window, a settings section) is titled with the object's own name and grouped under
its real container — rendering draws the nesting (the group header, or a
`Container ›` prefix once a query narrows past it) rather than the title
encoding a path or a verb (ADR palette-rows-name-objects-and-rendering-draws-the-path).
Applets are the exception to the prefix: see "Applets".

### Agent workspaces

`internal/hive/chats/agentws` owns the on-disk agent-workspace root
(`settings.Paths.AgentWorkspacesDir`, default `<ConfigDir>/workspaces`):
`mcps.yaml`, `skills.yml`, the shared skills directory `.shared/skills/`, and
one directory per
workspace. Every
directory splits **authored** files a user (or an agent, via the
`hive-agent-workspaces` skill) writes — `agent-workspace.yaml`, `AGENTS.md`,
`docs/` — from **generated** ones `agentws.Generate` produces on every open —
`CLAUDE.md`, `.mcp.json`, `.codex/config.toml`, `.claude/skills/`,
`.agents/skills/`, an empty `docs/` seed. Agent-produced documents are not in the folder: they
live in the workspace's drive space under the context root, described later in
this section. ADR workspace-directories-are-generated-and-disposable is the contract behind that
split: generated output is disposable, never drift-tracked, and a hand edit to
it is silently replaced on the next open, because Hive owns this whole
subtree. The two skills trees are the exception: Hive owns only the skill
directories it installed, recorded in each tree's `.hive-installed`, and an
agent may write skills of its own beside them
(ADR agents-write-their-own-skills-into-a-workspace). This is the only installer: nothing writes a skill into an agent's
home directory (ADR skills-are-declared-by-a-workspace). `Generate` **reconciles** each of its owned trees to exactly what it
computes rather than clearing and rewriting: a file no longer in the target
set is removed, an emptied directory is pruned, and a file already present is
written only when its bytes differ — the write-only-if-different rule is what
makes byte-determinism observable (nothing to re-sync when nothing changed)
and what makes concurrent generation from two machines safe (ADR workspace-directories-are-generated-and-disposable).

A workspace created through the app also starts with an `AGENTS.md`
scaffold — authored at birth, written exactly once, never regenerated
(ADR a-created-workspace-starts-with-an-agents-md-scaffold): overriding the default framing is editing the file, and deleting
it deletes it. Hand-authored workspaces get no scaffold.

Deleting a workspace deletes that directory
(ADR deleting-a-workspace-deletes-its-directory): the live terminals its
sessions hold are killed, the directory and everything under it goes, and the
session records follow. The list is a scan of the root, so a delete that left
the manifest behind would list the workspace again on the next refresh.
`agentws.RemoveWorkspace` re-checks its own target — a single directory name
local to the root, holding a manifest — and the service refuses a directory
the root does not list as a workspace, the same guard open-in-editor and
reveal use.

The app writes authored YAML only through the node-tree editors in `write.go`
and `librarywrite.go` — parse, edit in place, re-encode — so comments, key
order, and keys the writer does not own survive; `yaml.Marshal` is never the
writer. The workspace editor owns `name`, `command`, `mcps:`, `skills:`, and
`schedules:` in the manifest (an empty list removes the key); comments and
everything else stay the user's. It refuses to write at all over a manifest
that does not currently parse: the form is loaded from the workspace view, and
on the first load of a run there is no last-good snapshot behind a broken
file, so the form opens empty and a save would reconcile every list in it to
nothing. A broken manifest is fixed in the file.
`mcps.yaml` gains entries through the same pattern —
`ParseMCPImport` accepts pasted MCP JSON (claude's `mcpServers` wrapper or a
bare id-to-server map), an id already declared is a conflict rather than an
overwrite, and only user entries can be removed. The merged catalogue
(shipped + user, stability, the resolved command line, a LookPath problem) is
served on the agents API — the surface ADR a-workspace-declares-its-own-authority §5's read-the-command-first
mitigation runs through.

Skills follow the same shape one level up: the unit a workspace enables is a
**package**, not a skill (ADR skill-packages-are-the-unit-a-workspace-enables).
`skills.yml` defines each package as glob patterns — `include` admits,
`exclude` carves out, a pattern with no wildcard is an exact name — over a
name-space with two sources: the skills this build ships (rendered per install,
handed to `agentws` as data because `prompts` imports it) and the
`SKILL.md` files under `.shared/skills/`. A shared file of the same name as a
shipped skill wins. A workspace's `skills:` list names packages; generation
installs the union of what they select, so two packages selecting one skill
need no collision rule and a newly authored skill reaches every workspace whose
package pattern already matches it, with no manifest edited. Resolution happens
before `Generate`, which expands no pattern and reads no directory of its own.
An enabled package `skills.yml` does not define is reported in
`MissingPackages` rather than failing the open; a package that matches nothing
lists with no members, because an empty package is a pattern to fix. That
report is classified rather than a bare list of names: a name that is really a
skill — what a manifest written before packages carries — is reported as one,
with the packages that already select it, because that toggle is the fix and a
name matching nothing at all is a different problem with a different one.

Two directory actions ride the same token-guarded agents prefix, because
launching a program is command execution (ADR terminal-transport): open-in-editor runs the
settings-configured editor (`editor.command`, a single word — the agent-command
rule from ADR a-workspace-declares-its-own-authority — resolved and launched through `execenv`, ADR subprocess-environment) on a
recognized workspace's directory, and reveal opens it in the OS file manager.
Both refuse a path that is not a known workspace, the same posture as
`SystemService.checkAllowed`.

A workspace declares `command:` — the whole invocation, as a Go
`text/template` rendered at spawn (ADR the-workspace-command-is-a-template).
Its data is `LaunchData` in `launch.go`: `.Dir`, `.MCPConfig`, `.SessionID`,
`.Resume` and `.Prompt`, plus `shq` for quoting an interpolated value. It replaced the
`autonomy: ask | auto | full` posture enum, whose per-agent flag table could
only express the two CLIs it had entries for. The template is the only source
of the launch line; `Resolve` renders it and wraps it in
`cd <dir> && <rendered>`, splicing the rendered words in unquoted because the
line already runs under `$SHELL -l -c`. Template source is folded onto one
line before parsing, never after rendering, so a newline inside an
interpolated value stays part of the quoted word `shq` produced.

A prompt over 32 KiB never reaches that line as one process argument.
`internal/platform/promptfile` writes the full text to a private OS temporary
file and replaces `.Prompt` with a bounded instruction to read and delete that
file. Repository sessions and workspace chats prepare the prompt at their two
launch boundaries, so interactive forms, actions, flow launches, and schedules
share the same limit. A failed launch removes the file; a successful launch
leaves cleanup to the instruction because the agent can read it after the
launch call has returned.

A chat record has three separate identities. Its UUIDv7 row id addresses the
HTTP API. Its agent session id addresses the CLI's conversation and
can rotate on a fresh relaunch. Its immutable eight-character `terminal_id`
addresses tmux as `agentws-<terminal_id>` and is random because isolated app
databases share the machine-wide tmux namespace
(ADR agent-workspace-tmux-sessions-use-persisted-random-ids). Migrated records
keep their numeric row id as a legacy alias, so an agent that stayed running
across the app restart can keep using the old `HIVE_AGENT_SESSION` in its
environment. Session listings expose the alias only to migrate saved routes and
pins. Every operation response and new event carries the canonical UUIDv7.

There is no `agent:` field. The label the activity classifier, the resume
probe and the bounded-MCP notice key on is `AgentFor(command)` — the first
word, less any directory, lowercased — so a CLI this build has never heard of
is a normal workspace and the label cannot drift from the command it describes
(manifest version 5 deletes the key). `Validate` parses **and renders** the
template against a probe, so a broken command lists as a workspace problem
rather than failing when someone presses the button. `SupportsResume` renders
both ways and compares — a template that does not actually change is not a
resume.

Hive's own `agents:` profiles reach the editor as **presets** (`Presets`), and
nothing else: a preset is copied into the manifest once, where the user
reviews it, and no launch reads hive's config at all. The editor picks a
command and only a command — a searchable list of the shipped presets, the
hive-seeded ones, and **Custom**, which is the only row that reveals the
template box and its field reference. `CommandIsDangerous` derives the warning
the `full` posture used to declare, matching the command against the bypass
flags this build knows by name.

MCP wiring (`MCPWiring` in `wiring.go`) is data, not a branch: a `File` the
generator writes, a `Render` encoding the resolved servers into that file's
format, and a `Bounded` flag reporting whether a CLI reading it is confined to
exactly the workspace's declared set. The generator writes **every** wiring
into every workspace whatever the command names, so a template can point an
unknown CLI at whichever format it reads. Claude's `.mcp.json` is bounded when
the command passes `--strict-mcp-config`; codex's is not — it has no CLI-level
MCP flag, so its generated `.codex/config.toml` is loaded alongside whatever
the user's own global codex config already has, and the UI states that rather
than leaving an unbounded tool set looking identical to a bounded one.

**Hive Drive** is one document tree under the context root, shown in a Drive
tab beside a chat or a Code session and in a full-page overlay
([ADR hive-drive-is-one-document-tree-under-the-context-root-and-a-canvas-is-one-document-kind-in-it](decisions/2026-10-11-hive-drive-is-one-document-tree-under-the-context-root-and-a-canvas-is-one-document-kind-in-it.md)).
It has no canvas kind
([ADR hive-drive-has-no-canvas-document-kind](decisions/2026-11-06-hive-drive-has-no-canvas-document-kind.md)).

**The tree is an engine service.** `internal/domain/drive` holds the model:
a `Space` (`repository`, `workspace`, `shared`) whose key is its path under
the root (`owner/repo`, `workspaces/<name>`, `shared`), and an `Entry` whose
`Kind` comes from the extension (`dir`, `markdown`, `html`, `file`); a
`.canvas.json` left from an older release is a `file`. `workspaces` and `shared` are reserved owner names.
`internal/hive/drive.Service` lives on `hive.Engine`, outside the reloaded
service set, and `Reload` calls its `Reconfigure`. It keeps an in-memory
snapshot per space, scanned lazily on the first `Tree` or `Search` of that
space, with front matter read from the head of each markdown file. No index
sits in `hive.db`. A `Reconfigure` with a new context root publishes one
`drive.changed` per previously scanned space, with empty paths, so Drive
tabs refresh. Documents are `.md` and `.html`, and `Write` accepts only those.
A document is identified by `(space, path)`, so a move is a rename.

**A watcher keeps the snapshot current.** `internal/platform/fswatch` adds one
fsnotify watch per directory, adds one when a directory appears, skips dot
directories, and debounces at 100 ms. `Service.Watch` re-reads each changed
directory and diffs it into the snapshot, then publishes `drive.changed` with
the space and the changed paths, once per change and only when something
differed. The CLI starts the same watcher for the `hive` TUI and for `hive
review`. `hive review -f` on a file outside every space starts none; it
watches that file's directory alone, because the directory may be as large
as a home directory.

**The desktop adds the UI surface and the agent surface.**
`app.DriveService` serves the agent tools, which resolve a `caller` argument
to a space, and the UI methods: `Spaces`, `Tree`, `Search`, `Document`,
`Markdown`, `Export`, `CreateFolder`, `Rename`, `Move` and `Delete`. The Wails
`DriveService` in `adapter/wailsui` binds the UI methods with camelCase wire
types; the frontend does not use the HTTP agents client for the drive.
`drive.changed` carries the space, the changed paths and the author (chat
session or hive session) of a write. The desktop forwarder passes it through
and publishes nothing of its own: one change, one event. `wailsui.drive`
subscribes with `events.Buffer(64)`, not `Coalesce()`, because the payload is a
per-space delta with an author and must not be dropped. It reaches the
frontend as `drive:updated`, and a layout request as `session:layout` (a
`verb`: open, close, move, focus, close_panel, resize or turn, with the tab,
an optional anchor, path, placement and share). Whether a tab is open is UI
intent, not stored state, so `session:layout` carries the whole message,
buffered rather than coalesced because two asks in a row are both intents, and
the frontend honors it only for the chat or session in view. The agent learns
its own session id from
`HIVE_AGENT_SESSION`, injected at launch via `tmux new-session -e`.

**Agents write through `mcpsrv`.** One app-hosted server, `hive-drive`, mounts
at `/mcp/drive`. It has sixteen tools: the three `diff_review_*` tools
(below), five document tools: `document_list`, `document_get`, `document_put`, `document_move`
and `document_delete`, which are engine operations that `hive drive` also runs
with the app closed (a chat caller needs the app, whose store holds chats),
and eight layout tools: `tab_open` (`view` is `drive`,
`diff`, `tasks` or `terminal`; `path`, for `drive`, is a document path; `window`, `name` and `command`, for `terminal`, pick an existing
window or start a new detached one in the checkout, a shell with no command;
`placement` is `behind`, `beside` or `below`, relative to an optional
`anchor`), `tab_close` (a terminal needs `window` and is killed through
`tmuxcc.Manager.KillWindow`, with no event), `tab_move`, `tab_focus`,
`panel_close`, `split_resize`, `split_turn` and `layout_get`. The verbs are
`app.LayoutsService` (`layouts_tabs.go`), which asks `app.DriveService` only
who a `caller` argument is and what document a Drive tab opens on. A tab is
addressed by one string: a view name, `terminal` for a chat's one window, or a
Code window by tmux id or exact name, which `parseTabRef` and `FindWindow`
resolve before anything is published. `layout_get` answers from the same
service's in-memory mirror, which the frontend fills through the Wails
`LayoutService.Report` whenever a layout store changes (debounced, with the
key on screen), joined with tmux window names; the layout itself still lives
only in the browser, and `known: false` says the frontend has not reported
yet. The hive CLI reaches the same tools as an MCP client: `hive dt` has a
`<resource> <verb>` command for every desktop op (`hive dt layout get`,
`hive dt tab open|close|move|focus`, `hive dt split resize|turn`, and so on),
with `--caller` defaulting to `HIVE_AGENT_SESSION` or the working directory
and `--desktop-url` to the endpoint file the desktop writes at
`<hive data dir>/desktop/endpoint.json` after `core.Start`
(`internal/platform/desktopendpoint`; removed on shutdown only when its PID is
this process, because a dev build beside the installed app shares the
directory). `document_get` reads markdown, html
and any other UTF-8 text file, and answers `not_found` for hive state files
(`kv.json`, `kv.json.lock`). An app-hosted catalogue entry declares
its mount as `Descriptor.RuntimePath`, joined with the live loopback base when
the catalogue is rendered; a pinning test in `mcpsrv` keeps those paths
agreeing with the adapter's constants. `hive mcp serve` is the stdio form of the
same servers: it lists the catalog ops of the `--toolset`s it is given, drops
`caller` from their schemas, fills it from `--caller`, `HIVE_AGENT_SESSION` or
the working directory. It runs engine ops in-process on a `hive.db` it opens on
the first engine call (`cmd/hive/internal/commands/mcp_engine.go`), and
forwards `session-control`, a chat's Drive calls, and desktop ops to the
toolset's `MCPPath` through
the endpoint file, answering `unavailable` while the desktop is down.
The catalogue renders the four hive entries in that form when
`hiveCLIResolver` finds a `hive` (`daemon.hive_path`, else the login-shell
PATH) whose `--version` equals the app's, and as the HTTP address otherwise,
because a CLI of another version compiles a different catalog. The app wires a
Code session's agent only when the user presses Add in Settings ▸ MCP servers,
which writes the same form (ADR agents-reach-hive-desktop-through-hive-mcp-serve-when-the-cli-matches-the-app).

**Chat control has its own guarded server.** `hive-chats` mounts at
`/mcp/chats` with the `chats` toolset: `chat_list`, `chat_create`,
`chat_update` (rename), `chat_pin_put` and `chat_pin_delete`. `chat_create` runs a workspace's
command, so the server requires a bearer token that `main.go` mints per run,
apart from the terminal token. The desktop writes it into the endpoint file,
and `hive mcp serve` and `hive dt` send it on every call. Its catalogue entry
is `StdioOnly`: with no matching hive CLI it reports a problem instead of an
address. `AgentWorkspacesService.CreateChat` starts the chat detached, with
the prompt unframed. A pin is the chat record's `pinned_at`; pin order is that
column's order, and `AgentChatsUpdated` (`chats:updated`) tells the sidebar to
reread the listing. Applets reach the same service through
`hive.startChat`, `hive.pinChat` and `hive.unpinChat`, after the check
`hive.exec` passes (ADR chat-control-is-served-on-a-token-guarded-mcp-server-whose-token-the-endpoint-file-carries).

**Session control is a second guarded server.** `hive-sessions` mounts at
`/mcp/sessions` with the `session-control` engine toolset: `session_create`,
`session_start`, `session_recycle` and `session_delete`. It checks the chats token with the same `guard`, so
`hive mcp serve` needs nothing new, and its `StdioOnly` catalogue entry is a
grant apart from `hive-chats`. The tools that read and edit a session record are on `/mcp`.
Both reach the fleet: `mountEngine` passes `engineops.WithFleet(App.HiveServers)`,
so a session id is `<server>:<id>` and `session_list` reads every configured
server (ADR session-operations-route-through-the-server-fleet-and-a-generated-command-keeps-the-spellings-of-the-command-it-replaces).

**A caller resolves to a space.** The `caller` argument is `global`, a chat's
record id, or the caller's working directory. `global` is the `shared` space,
which sits beside no session and so has no tabs: `tab_open` and `tab_close`
refuse it, and they refuse `diff` and `tasks` for a chat, which has only Drive.
A chat's record names its workspace space. A directory maps to the active hive
session whose checkout holds it (`Sessions().SessionAtPath`) and from there to
the repository space. A directory inside no session is the repository space
of its git remote for the `document_*` tools and `not_found` for the tab and
diff review tools, which act on a session
(ADR a-drive-document-call-from-a-directory-inside-no-hive-session-files-under-the-repository-of-its-git-remote). A
Code session's checkout links its space as `.hive`. `drive:updated` carries
the author of a write; the frontend uses it for the unseen dot. A chat's space outlives the
chat, and deleting a workspace leaves its space behind
(ADR deleting-a-workspace-deletes-its-directory).

**The frontend** reads the drive through `stores/useDrive.ts` (spaces, trees by
space key, search; it reloads a space on `drive:updated` and every loaded space
when the window regains focus). `components/drive/*` holds the tree, the
browser, the reader and the page; `DrivePage` is both the full page and, as
`embedded`, the Drive tab in Chats and in Code. `lib/drive.ts` holds the scope,
the space-group rule and `linkTarget`, which resolves a link in a document:
`http`, `https` and `mailto` open outside the app, a relative or `.hive/`
reference that names a document in the space opens it in place, and anything
else leads nowhere. The full page is the `drive` route, an area of its own
like Settings, rendered in the main frame; its scope is the route's query
(`space`, `doc`, `session`), so a document is a link and history restores it.
`useAppMode` owns the navigation: `drive.toggle`, the views menu, a palette
row and a `hive://drive` link open it, and closing returns to the page it was
opened from. The reader is one renderer for both surfaces, so a document does
not read differently in the tab and on the page.
An image file is still `kind: file` in the tree; `Document` adds it as a data
URL up to a size cap, and the reader draws that in place of the plain file note.
Fenced code is highlighted by shiki on the oniguruma WASM engine, never
inside a render: `stores/useCodeHighlight.ts` answers a fence from its cache
or queues it, drains the queue in slices between frames, and bumps a reactive
version that re-runs the computed that asked; the renderers in
`lib/githubMarkdown.ts` take that highlighter per call and stay pure. The JavaScript regex engine was
dropped because it backtracked for seconds on some Go input, and a render
that highlights inline froze the window for as long as its fences took. Reorganization (new
folder, rename, move, delete of a document or an empty folder) is the user's
only write; the app never edits document content.

**Review comments live in `hive.db`, not in the document.** A comment on a
Markdown document is a `review_comments` row in a review session keyed
`drive://<space>/<path>` with the sha256 of the raw file, so the rule above
holds. `app.ReviewService` owns them over `Engine.Reviews()`. The key is apart
from the TUI's absolute-path key on purpose: the TUI anchors a comment to a
rendered line and Desktop to a source line, which the reader learns from the
`data-source-start`/`data-source-end` attributes the markdown renderer in
`lib/githubMarkdown.ts` adds when it is passed `sourceLines`. A review is never finalized and never cleaned
up as stale: Send and Clear delete it, and a rewritten document keeps its
comments, shown as on an earlier version. Send resolves its target in Go every
time, to an agent pane that `status.Service.AgentPanes` classifies or the first
pane of a running chat, and delivers through `tmuxcc.Manager.SendText`: a
bracketed paste from a named buffer, then Enter. A pane with no detected agent
is never a target, because a shell would run the feedback, and an agent on a
prompt is refused, because the Enter would answer it.

**Comments on a session's diffs stay in the frontend until they are sent**
(ADR comments-on-a-session-s-diffs-stay-in-browser-storage-until-they-are-sent).
`stores/useChangesReview` holds them per session in browser storage, and the
review travels whole to `ReviewService.SendChanges`, which formats it with
`review.DiffFeedback` and delivers it the way a document's Send does, to an agent
pane of that one session.

**Agents' reviews of a session's diff live in `hive.db`**
(ADR agent-reviews-of-a-session-s-diff-live-in-hive-db-and-are-sent-with-the-user-s-comments).
`diffreview.Service` (`Engine.DiffReviews()`) owns them: one review per session and
author in `diff_reviews`, its comments in `diff_review_comments`, anchored to the
branch comparison against the default base and quoted with `review.ParseDiffRows`,
which matches `diffRows` in `lib/diffReview.ts`. Agents write them through the
`diff_review_*` tools on the drive MCP server (`internal/ops/reviews`, served by
`app.DiffReviewsService`) or `hive review diff`, which needs no desktop. The
desktop hears of every write, its own and the CLI's, through the `diff-reviews`
hivewatch probe, which publishes `events.DiffReviewsUpdated`. `stores/useAgentReviews` holds what the Diff
view shows. The user only dismisses or replies: Send passes the agent comments still
waiting to `useChangesReview.send` beside the user's own, each with its thread from
`useChangesReview.threads` after its text, and deletes their rows and the responses
it delivered once the paste succeeds. A thread is an ordered list of responses, each
with an author, kept in browser storage as the user's own comments are. Only the user
writes one today; an agent that adds to a thread needs it in `hive.db`.

**An `.html` document is the one place agent-authored markup renders.**
`renderGithubMarkdown` escapes raw HTML, because it is shared with untrusted
GitHub bodies, so markdown documents carry no markup of their own.

An `.html` document is a whole page. `htmldoc.WrapDocument` injects a CSP
`<meta>` first in `<head>` (`DocumentCSP`: scripts, styles and fetches over
`https:` only, `data:` only for images, fonts and media, no frames, no form
submission), and the frontend renders it in
`<iframe sandbox="allow-scripts" srcdoc>` with no `allow-same-origin`. The page
runs in an opaque origin and cannot call Hive's bindings or send requests to
localhost. `WrapDocument` also puts `<base href="about:srcdoc">` ahead of the
policy: a `srcdoc` frame otherwise resolves links against the app's own URL,
so a `#fragment` link loaded Hive inside the frame. Against that base a
fragment scrolls the page and a relative link does nothing. Isolation is the boundary for a document; Hive parses nothing out of it.

A top-level **`mermaid` fence in a markdown document** renders as a diagram.
The Drive reader splits these fences from the markdown it sends through the
shared GitHub renderer, so other uses of that renderer still show Mermaid as
code. The frontend loads Mermaid only when a document contains a diagram, serializes renders
because Mermaid's configuration is process-global, and redraws when the app
theme changes. Each SVG uses its `viewBox` as an unbounded pan-and-zoom plane;
the viewport fits the diagram on load and caps tall diagrams instead of making
the document absorb their full height. Rendering uses `securityLevel: strict`,
disables HTML labels and interactive links, and limits source size and edge
count. A parse failure stays local to that fence, and Markdown export preserves
the original source.

A markdown document's front matter is read-only to the app. One
localStorage-backed disclosure state expands or collapses the properties
across every document.

The agent-workspace watcher is the same `dirwatch.Watcher` that actions and
flows use, with `WithSubdirectories`: fsnotify is not recursive and the tree
is nested, so it watches at two levels — the root itself (which sees
`mcps.yaml` and workspace directories appearing or disappearing) and each
workspace directory (which sees its `agent-workspace.yaml`). Nothing watches
deeper: an agent writing into `docs/`, or the generator rewriting its own
output on open, is invisible to it by design, not omission.

**The Agents sidebar is one tree, and position is what states a chat's
workspace.** Workspaces are the parent rows and their chats nest beneath, in a
single scroll region: no divider splits two lists competing for height, and no
chat row repeats its workspace's name. Chats keep `AllSessions`' order
(`id DESC`, stable under a resume) inside their workspace, so grouping costs no
ordering. A chat whose directory has left the root keeps a row under that
directory rather than disappearing from a tree whose whole claim is that every
chat is on it.

**Folding scopes the tree; focusing a workspace does not.** Fold state is
`localStorage` (`hive.agents.sidebar.workspaces`) per workspace, defaulting open
only where a chat is live or the pane's chat sits, and an explicit fold outranks
both — the same rule the hub sidebar's folder collapse (`hive.sidebar.collapsed`)
and the Code view's group collapse (`hive.terminal.sidebar.groups`) already
make. Focus is a separate axis carried by the route's `:workspace` param: it
regenerates that workspace's files and fills the missing-capability strips above
the pane, and the sidebar only ever *moves* it, never clears it, because
clearing it no longer changes what is on screen.

**The panel itself collapses on its own key.**
`hive.panel.agents.sidebar.collapsed` sits beside the feed's and the Code
view's, because each mode remembers its own left panel and the title-bar toggle
drives whichever one is on screen. `agents.focus-sidebar` clears it before
focusing, the rule `terminal.focus-sidebar` already follows: the chord asks to
work in the list, and a hidden panel is not an answer to it.

**Its rows are the hub sidebar's, not the Code view's.** `SideBar.vue`'s
`.folder-header` and `SidebarFeedRow.vue`'s `.sidebar-entry` are what a
chat row wears: one line, a leading glyph in a fixed 16px cell, and every
trailing control revealed by opacity in a column the row already reserves, so
hovering never reflows a name. The glyph is **bare**, not framed in that
component's bordered tile — two levels puts twice as many tiles down the column
as a flat feed list has, and they read as a stack of boxes before they read as a
list.

**One workspace is one block, banded the way the Code view bands a
repository.** The header keeps the sidebar's own surface, its chats sit in a
recessed `--color-app` well beneath it, and a rule closes each block off from
the next — `TerminalMode.vue`'s tree, for its reason: a long run of chats must
not bleed into the next workspace's. That banding is the *only* thing separating
the two levels, so the chats are deliberately **not** indented under their
header. The well already says what they belong to; an indent would be the same
statement made twice at the cost of a name's width in a sidebar this narrow.
There is no drawn connector. Selection is the Code view's attached-row mark
outright: accent text, medium weight, **no fill**, and its traveling rail —
which is what finds the row, and what leaving the surface alone lets a selected
row keep its hover feedback for. **The open chat is the only thing the sidebar
marks.** A focused workspace deliberately draws nothing, even though focus is
real and does work: focus is *sticky* — it lives on the route's `:workspace`
param and the sidebar only ever moves it, never clears it — so a header drawing
it reads as a row stuck lit from some earlier visit rather than as anything the
user just did. What focus changes is above the pane, not in the list. One place
this sidebar and the Code view deliberately part is the keyboard
focus ring: the Code view sets `outline: none` because its walk activates the
row it lands on, and nothing walks this tree — Tab moves through rows without
selecting them, so the ring stays. The fold chevron trails the header where the
Code view's does, but is the fold *control* rather than an indicator of one,
because clicking the header focuses the workspace instead of folding it.
Secondary text a row used to stack under its name — the launch command, a
problem, a notice — is the row's tooltip, with the chevron going amber or red so
a warning stays a glance rather than a hover. Its trailing edge is three
controls on one 18px pitch: `+`, edit, fold chevron, with the
first two revealed on hover, so at rest a header states its name and
whether it is open and nothing else. The `+` starts a chat in that workspace under the default name
with **no dialog**, because naming the workspace is the only thing
`NewChatDialog` asks that has no sensible default and the header has already
answered it. A header carries **no rollup**: no chat count, and no live-or-
waiting dot. The activity marks live on the chat rows, which is the only place
they identify which chat they are about; a header repeating them summarised
something the row beneath already said and cost the trailing edge its rhythm.
Every cell in both row kinds is that same 18px, which is what lines the columns
up between a header and the chats under it. A brand mark stood in for the
agent on the header for a while and earned nothing: the workspaces under one
root normally run the same agent, so the column was one glyph repeated. What the Code view still lends is the activity vocabulary
alone: the spinner, the approval alert and the liveness dot mean here exactly
what they mean there.

### Scheduled chats

`schedules:` in `agent-workspace.yaml` is a list of `{id, name, cron, prompt,
disabled, on_missed}` entries, and a manifest key like `mcps:` and `skills:`:
the same `write.go` node-tree call owns it, `WriteManifest` reconciles the
sequence to exactly the list it is handed (matched by id, an entry the list no
longer names is deleted, an empty list removes the key), and the editor saves
it with the rest of the manifest. The MCP tools' per-entry write is
`agentws.WriteSchedules` through `AgentWorkspacesService.PutSchedule` and
`RemoveSchedule`; a `SchedulePatch` field the call omits keeps its stored
value. Both writers refuse a manifest that does not parse, and both refuse a
schedule on a workspace whose `command:` does not pass `.Prompt` through
`shq` (`agentws.SupportsPrompt` renders a shell-sensitive probe and requires
its quoted value in the result): a scheduled chat whose prompt the template
drops would sit idle in a detached session with nobody watching, while an
unquoted value would become shell syntax. The shipped presets end in
`agentws.PromptTail`, and a hand-edited manifest that breaks the rule lists
as a workspace problem. Run state is app-local data in `desktop-pipeline.db`
behind one store, `stores.ScheduleStore`: a schedule's cursor (how far it has
been evaluated, with the `cron` it was evaluated against) and its runs
(history, pruned per schedule inside the insert's own transaction) are one
aggregate keyed by `(workspace, schedule_id)`, so deleting a workspace's
schedule state is one store call and the session and schedule deletes join
one `Stores.WithinTx`
(ADR scheduled-chats-are-declared-in-the-workspace-manifest-and-their-run-state-lives-in-sqlite).

`internal/hive/chats/schedule` is a leaf: cron parsing, the `text/template` prompt
renderer, and `Evaluate`, the pure catch-up decision. It declares the
consumer-defined ports `Source`, `Store` and `Launcher`; `chats.Service`
satisfies them in `internal/hive/chats/scheduler.go` over `agentws` and
`stores.ScheduleStore`, and the package imports neither. The adapter is the only place `time.Time` meets the
store's unix milliseconds. The rules the planner keeps: a schedule with no cursor, or whose
`cron` differs from the cursor's, starts from now with no run; every
occurrence since the cursor folds into one run tagged `catch_up`, or one
`skipped` record under `on_missed: skip`; a run is skipped while the previous
run's chat is live; a failed launch is recorded and never retried.

`App.scheduler` is one `*schedule.Scheduler` on the App-owned lifecycle,
started after the agent-workspace watcher and stopped before
`terminals.Stop`. It reloads on `chats.Service.OnSchedulesChanged`
and on the watcher's reload. `chats.Service` publishes
`events.SchedulesUpdated{Workspace}` after a manifest write and after a
scheduled chat ends itself, and the scheduler's `OnRun` publishes it after a
run; the Wails boundary degrades it to the coalesced `schedules:updated`
wake-up. Both services list schedules through one `scheduleHistory`, so the
workspace view and the MCP tools cannot disagree about a row's last run.
`chats.Schedules`, behind `app.SchedulesService`, fronts the scheduler with
`RunNow`, `Runs` and `Preview`, on the token-guarded
`/api/terminal/agents/schedules/...` prefix because "run now" spawns a
process. The MCP server carries `workspace_list`, `schedule_list`,
`schedule_put`, `schedule_delete`, `schedule_preview` and `schedule_run_list`, and
no run-now: that surface never spawns a process.

Schedules are a section of the workspace editor, not a surface of their own:
a calendar-style form that compiles to cron on the way out.
`WorkspaceView.schedules` carries each entry with its `nextRunAt` and
`lastRun`. `name` is the manifest's own, empty when there is none, and the
client falls back to the id so the editor never writes the id back as a name.
`SessionView.scheduleId` is a column the launch writes, not a derivation from
`schedule_run`, because run history is pruned independently of the chat.

A scheduled chat ends itself: every launch mints a token, stores it on the
session row, and hands the process `HIVE_AGENT_SESSION_TOKEN`. `hive chat end`
runs the `chat.end` operation with that token, which deletes that chat and no
other after the `agent_workspaces.session_end_delay` grace and answers with
when. It needs no MCP server in the workspace, and the launch puts the
directory of the host's hive first in the chat's `PATH`, inside the command
line so that the login shell's profile cannot reorder it (POSIX login shells
only), and sets `HIVE_DATA_DIR` to the host's data dir. `prompts.ScheduledRun`
frames the prompt with what started it and tells the agent to run
`hive chat end` when done; a host with no usable hive leaves that out
(ADR a-scheduled-chat-ends-itself-through-a-capability-token-its-launch-handed-it,
ADR a-scheduled-chat-ends-itself-with-hive-chat-end).

### Shared frontend package

The repo root is an npm workspace (`package.json`, `package-lock.json`, and
`.npmrc` at the root). Its members are `web/packages/*` and
`cmd/desktop/frontend`. There is one lockfile and one `node_modules`, so
`npm ci` runs once at the root.

`@hive/ui` (`web/packages/ui`) holds what more than one web surface renders
alike: the theme tokens and palettes (`styles/theme.css`), the markdown
styles, the `components/ui` primitives and `AppIcon`, and the
composables and helpers they use (focus, popovers, keyboard navigation,
clipboard, `seedRef`, `errorText`). It also holds the document renderer: the
markdown and mermaid renderers with the syntax highlighter, and a props-only
`DocumentReader` that renders a `ReaderDocument` (`lib/document.ts`). It ships
source, with no build step. The desktop imports it by `@hive/ui/<path>`.

The package never reaches the host directly. Anything that differs by host
goes through `HiveUiPlatform` (`platform.ts`): the clipboard, a logger, the
live theme, and optional perf spans and toasts. The host calls `installHiveUi(app, platform)`, which
`app.provide`s the platform, and the package reads it with
`useHiveUiPlatform()`, which throws when the app never installed it. The
desktop's implementation is `cmd/desktop/frontend/src/lib/hiveUiPlatform.ts`
and is where the Wails calls live.

The boundary is a lint rule. `web/packages/ui/eslint.config.js` forbids
`@wailsio/*`, any `bindings/` path, and any import of an app
(`**/cmd/**`, `**/frontend/**`). The package's specs run against a fake
platform (`src/test-setup.ts`), never the Wails runtime.

The package holds no shared state, and a lint rule rejects module-level
reactive state, with one exception: the markdown fence registry
(`components/fences/registry.ts`). `CanvasMarkdown` splits a document on
every fence the registry knows, so a host that registers or unregisters a
fence at runtime (an applet fence on the desktop) re-splits every open
document. Built-in fences register in `components/fences/builtins.ts`; a host
calls `registerFence` for its own (ADR
drive-markdown-fences-render-through-one-registry-in-hive-ui-and-take-yaml-bodies).

The desktop keeps what is specific to it: the `--hv-term-*` ANSI palettes
(`src/styles/terminal-theme.css`, one block per theme), the terminal fonts,
and its own `main.css`. `themeCss.spec.ts` stays in the desktop and asserts
that every registered theme has a block in both the package theme and
`terminal-theme.css`.

Tailwind v4 does not scan a package it reaches through the workspace symlink,
so the classes in `@hive/ui` produce no CSS unless the app's stylesheet names
it. The desktop's `main.css` carries
`@source "../../../../../web/packages/ui/src"`. Any app that renders `@hive/ui`
needs the same line, relative to its own stylesheet.

## Execution model

The flow engine runs **in Go**, in-process. Source polling, graph routing,
script evaluation, and action execution all happen in the core; the frontend
owns the editor, not the runtime.

This replaces a split model in which Go ingested and executed while the
browser routed. That split made the desktop window a hard dependency of flow
execution and put the correctness-critical parts — topological order,
fan-out, offset advancement, commit atomicity — out of reach of any headless
surface. Consolidating in Go is what made the dry-run surface possible: one
execution path an editor preview and the `flow_preview` MCP tool each drive
identically, rather than a second implementation of routing semantics.

`Runner.Run` returns the `CommitBatch` a batch of messages is worth and
**does not commit it**. Reading the log and applying the batch belong to the
caller, which is what makes a dry run and a live tick one code path.

`Runner.DryRun` is the second entry into that path: it delivers messages to a
node the caller names — any node, not only an entry — and returns a per-node
trace instead of a `CommitBatch`, so nothing it produces can be applied. What
each node received, what it emitted per output port, its drops, timing,
console output and structured script errors come back; the outputs and KV
mutations a live run would have committed come back beside them. `FlowsService`
builds a throwaway `Runner` over a `MemoryKV` for each call, because a `Runner`
carries function-node `state` between messages and the engine's installed one
must not be mutated by a debugging call. ADR flows-are-dry-run-against-supplied-input.

The engine never *writes* the database. Its one read path is the `KVReader`
driven port behind a function node's `kv` object — durable per-node key-value
state (the `node_kv` table), read live during a tick and written back as
`CommitBatch.KVMutations` so a script's writes are durable iff its tick
commits, with per-message staging discarding the writes of a message that
threw. `kv` is `state`'s durable sibling: `state` is in-memory scratch per
deploy, `kv` is the dedup/change-detection memory that survives restarts,
reconciled against the flow's KV-capable node ids inside `ActivateReplay`'s
transaction and read as absent during replay so membership recompute stays a
pure function of snapshots and graph. Entries are size-capped but not
count-capped — growth is bounded by TTL and teardown, never by pruning live
keys, because a pruned seen-set re-notifies. Only notify nodes notify — feeds are
pure membership surfaces — and dedup for the notify branch belongs in a
function node backed by `kv`, not in the delivery path (whose only noise
control is a per-node, per-item delivery cooldown).

Two registries describe a node type between them: `flow`'s says how it is
configured, `runtime`'s says what it does when a message arrives. Neither the
router nor the executor branches on a type string.

`runtime.Engine` — a field on `pipeline.Runner`, not a type in package `app` — is what
drives it. It is level-triggered: `Wake` and `Reload` set a latch rather than
queueing, so a signal arriving mid-pass is serviced by the next pass instead
of being dropped or piling up. Installation is synchronous in `Start`, before
anything that can append to the log is running, so no append can arrive with
no runner to route it.

A flow that cannot be built keeps its predecessor in service and reports the
failure to the activity log — taking a working flow offline for an authoring
mistake would lose messages the last-known-good version handles.

`internal/hive/pipeline/runtime/testdata/parity/*.json` are the engine's fixtures: a
flow, a batch, and the exact commit it is worth. They began as the proof the
port off the browser engine was faithful, and a change to routing, sink tagging
or accounting still belongs in one. ADR flow-engine-in-go.

### Script nodes

`function` nodes execute user-authored JavaScript through **goja** (pure Go;
a cgo engine would break the CGO-free server build). The runtime sits behind
the `ScriptRuntime` port so a second language can be added without touching
the engine.

Contract:

- **`on_message` only.** No lifecycle hooks — the function node has no I/O, so
  `on_stop` could only mutate state that is about to be discarded, and
  `on_start` is better expressed as lazy init (`state.counts ??= {}`). This
  also removes the pretence that `msg` may be undefined.
- **Port-indexed outputs.** The port's canonical return is `[][]Msg`, indexed
  by output port. Each language adapter resolves its own ambiguity (JS's
  overloaded array shapes, for instance) internally; the engine never sees an
  ambiguous value.
- **Normalized errors.** Compile, runtime, and timeout failures map to one
  `ScriptError` type with line/column, so the editor renders any language's
  diagnostics identically. Syntax checking is a core concern, exposed to the
  editor.
- **`console` writes to a sink, not a log.** It is bound in every VM so a
  script that logs is never a script that fails, and each call goes to the
  invocation's `ConsoleSink`. A live run supplies none, so the calls go
  nowhere; a dry run collects them per node.
- **Cooperative timeouts.** `context.AfterFunc` plus `vm.Interrupt` replaces
  the browser's `worker.terminate()`. Evaluation runs on a goroutine the
  runtime is willing to abandon, so a script that outlives its interrupt does
  not stop its flow; the abandoned goroutine holds a slot in a process-wide
  `ScriptPool` until it returns, so the damage is a fixed budget rather than a
  hang. A node that times out is respawned with fresh state. This is a known,
  accepted limitation.

JSON fidelity is the reason for JS over Lua, and it is why values cross the
boundary through the VM's own `JSON.parse`/`JSON.stringify` rather than
`vm.ToValue`: a Go slice handed to goja answers `false` to `Array.isArray`,
whereas parsed JSON is a real JavaScript value and round-trips `null`, empty
arrays, empty objects, and key order without bridge helpers or sentinels.

The message envelope is a fixed set of fields. A property attached to `msg`
itself is not carried downstream — that envelope is also what an HTTP or MCP
surface serialises — so per-message data belongs in the opaque `msg.Payload`.
ADR goja-script-runtime.

## Rules for every PR

1. **No logic in `cmd/desktop/*.go` or `adapter/wailsui/`.** A bound method builds a
   request and calls a service. More than ~5 lines means it belongs in `app/`.
2. **No `application.Get()` outside `adapter/wailsui/`.**
3. **`context.Context` first, always.** No `context.Background()` in a service
   method.
4. **Typed errors.** Return an `app` error with a `Kind`; never let callers
   match on message text.
5. **Events carry payloads in the core.** Degrade to wake-up signals in the
   Wails adapter, never earlier. No new package-level `emit*` functions.
6. **No transport encoding in core signatures.** Precision workarounds like
   int64-as-string are adapter concerns.
7. **New extension types register in the registry** and declare a config
   schema. No per-type branching in shared code.
8. **New background work joins the App-owned lifecycle**: an idempotent,
   context-taking `Stop` behind a `stopOnce`, started in `App.Start`, unwound
   in `App.Close`. No teardown branches in `main`. Plugs remains the target
   once appkit unblocks it — see [Background lifecycle](#background-lifecycle).
9. **A shared `internal/` package serves both programs.** Change it with the
   CLI in mind, keep it free of Wails and charm, and put it in the layer its
   path names (see [Layers and the dependency rule](#layers-and-the-dependency-rule)).

## Migration path

The target is reached in this order; each step is independently shippable.

1. **Boundary rename** — `internal/desktop/*` → `cmd/desktop/internal/app/*`; mechanical,
   no behaviour change, cheapest now and more expensive with every PR.
   **Done.**
2. **Core skeleton** — `App` facade, typed errors, event bus. Move the
   orchestration currently stranded in `package main` (`InvokeAction`, the
   action usage checker's raw SQL, poll-interval validation). **Done.**
3. **Go flow engine + goja**, with parity tests against the TypeScript engine
   before cutover. The largest step. **Done.** ADRs goja-script-runtime and flow-engine-in-go. The shared
   fixtures both engines had to satisfy live on in
   `internal/hive/pipeline/runtime/testdata/parity/` as the engine's own regression
   suite.
4. **Delete the frontend engine** — `engine/`, `driver.ts`, the runtime
   pump — and collapse the six frontend-only RPCs into internal calls.
   **Done.** `runtime.Engine`, driven by `App`, drives the runners and owns
   the replay protocol; `PipelineService` no longer carries `ReadFrom`,
   `Commit`, `EventLogTailOffset`, `ActivateReplay`, `ListReplaySourceSnapshots`
   or `ListUnarchivedInboxItems`. `CommitBatch.UpToOffset` went with them: it
   is a plain `int64` now, not the decimal-string encoding those RPCs needed to
   survive Wails' JSON bridge. `Msg.ID` stays a string, but for an unrelated
   reason that outlived the RPCs — the goja script boundary, where a JS number
   would truncate an offset past 2^53 (see [Script nodes](#script-nodes)).
5. **Source registry** — **Done.** ADR source-connector-registry. `connector.Descriptor` declares a
   connector and `connector.Factory` constructs it; capabilities are read off
   the instance rather than type-asserted; `flow`'s and `runtime`'s registries
   derive their source entries. Node types are namespaced (`sources.github`,
   `sources.webhook`), which breaks the `type:` discriminator in any existing
   `flows/*.yaml`.
6. **Credentials** — **Done.** ADR credential-store. `Ref{Provider, Account}`, the
   keychain-backed store and its ref index, one fetcher per account, and
   GitHub demoted from a login to a connector. A source node's `credential:`
   is required, which breaks any existing `flows/*.yaml` a second time.
   The default profile exists before first run offers to connect anything,
   and `flow` no longer names a connector: `FlowStore.Create` takes its
   starter graph from its caller.
7. **Adapters** — HTTP and MCP mounted in-process; plugs for lifecycle
   (the lifecycle half is blocked on appkit — see
   [Background lifecycle](#background-lifecycle)). **Done** for the agent
   surface: `mcpsrv` serves tools over `App` at `/mcp` on the shared loopback
   server (ADR mcp-replaces-the-agent-facing-http-api), and the REST control surface it replaced is deleted.
   `httpapi` remains for the frontend's terminal transport and the liveness
   probe. The full REST + SSE *product* surface is still to come, as is the
   plugs lifecycle.

### Data that must survive

Breaking changes to DB schema are acceptable and carried forward by the
table-tracked SQLite migration runner. Breaking changes to config **format**
(`settings.yaml`, `flows/*.yaml`, `actions.yml`) are carried forward the same
way, but by the separate per-file migration runner (ADR yaml-config-migration) rather than by
breaking. Three things are not rebuildable and must be carried across any
migration:

- `inbox_item.unread` / `archived_at` / `archived_actor` / `archived_reason` —
  triage decisions, not derivable from any source.
- `output_command`'s unique `(action_id, key)` index — the only thing
  preventing an already-run action from re-firing.
- `node_kv` — a function node's dedup/change-detection memory. Replay is
  deliberately KV-inert, so a lost seen-set cannot be recomputed; dropping
  it re-fires every notify-once branch.
- `item_session` — which hive sessions an item started. The session survives
  independently and carries no back-reference this app reads, so a dropped link
  cannot be rebuilt from either side.
- `item_chat` — which agent workspace chats an item opened. The chat row
  carries no item reference either.

Everything else (`event_log`, `feed_membership_claim`, `node_run`,
`source_head`, `consumer_offset`, `activity_event`, `job`) is derived or
replayable. Migrations are not squashed, because a squashed `0001` would not
match existing `schema_migrations` rows. Once a migration appears in a
release, its filename and contents are immutable; later migrations append
contiguous versions above it. `scripts/check-migration-order.sh` compares
the tree with the latest reachable `v*` release tag, and both the normal
quality gate and the release CLI run it. A migration directory can move: the
caller then passes the released directory as the second argument, and the
script compares against it until a release tags the new path.

## Open questions

These are deliberately unresolved; revisit when the relevant work starts.

- **`adapter/` as a grouping directory** versus flat `internal/wailsui`,
  `internal/httpapi`, `internal/mcpsrv`.
- **Schema-driven editor forms** — a connector's config schema is reflected
  and available, but `nodes/<type>/editor.vue` is still hand-written per type,
  as is its duplicated UX-only `validate()`. Rendering the form from the
  schema is what would make "one declaration in Go" true across the language
  boundary; the forms are hand-tuned (conditional fields, glob lists, a code
  editor), so a generic renderer has to earn its place.
- **A `runtime:` field on function nodes** — deferred until a second script
  language exists. The port and registry are in place; the config field is
  not.
