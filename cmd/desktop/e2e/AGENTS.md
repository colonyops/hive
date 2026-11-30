# Hive Desktop E2E Tests

Playwright tests that drive the headless server build (`-tags server`) of Hive
Desktop in real browsers. Every server runs in mock mode inside one Docker
container. Spec files run in parallel, and a file's tests stay in order on one
worker. Each Playwright worker owns a `feed` server per browser (`serve.sh`,
`fixtures/servers.ts`), so a test sees only its own worker's state. Every other
server has one spec file. A second spec file on one of those servers must use
`feed`, or get a server of its own.

## Running Tests

```bash
mise run desktop:e2e    # Builds the image, starts the servers, runs every test
```

The suite is Docker-only. Never run Playwright or `scripts/serve.sh` on the
host: `run-docker.sh` mints a per-run harness marker that the image entrypoint
and `serve.sh` both require, so a host run cannot start the servers.

Filters go after `--` and pass through to `npx playwright test`:

```bash
mise run desktop:e2e -- --list
mise run desktop:e2e -- --grep @critical
mise run desktop:e2e -- --project features-chromium
mise run desktop:e2e -- --grep @palette --grep-invert @settings
mise run desktop:e2e -- --project=features-chromium tests/features/drive/drive.spec.ts
```

The first argument must be a flag. The image entrypoint runs a first argument
that is not a flag as a command, so put a file path after a flag. Join a file
path's `--project` with `=`: `--project` takes several values, so with a space
it reads the path as a project name.

`--list` skips the servers, so it answers "what runs where" in seconds after
the image builds. The image build also runs `tsc --noEmit` over this
directory, so a broken import fails there rather than mid-suite.

| Variable             | Effect                                                               |
| -------------------- | -------------------------------------------------------------------- |
| `PW_FAIL_ON_FLAKY`   | A test that passes only on retry fails the run. Use it to hunt flakes. |
| `HIVE_E2E_IMAGE_TAG` | Image tag, so two checkouts on one host do not overwrite each other's image. |
| `HIVE_E2E_WORKERS`   | Workers, and `feed` servers per browser. Defaults to one less than the container's CPUs, at most 6. Use it, not `--workers`: Playwright's flag does not start more servers. |

CI sets `CI=1` in the image, which gives every test one retry. Local runs use
the same image, so they retry too. An action times out after 10s, and a run
stops after 5 failed tests. On GitHub, a test that passed only on retry gets an
annotation on the run, even when the job is green: treat it as a bug. Traces of
failed tests land in
`test-results/` and screenshots in `screenshots/`; both are mounted out of the
container.

`mise run ci` ends with this suite, and GitHub CI runs it in the
`desktop-e2e` job.

### The remote lane

`mise run desktop:e2e:remote` runs `tests/workflows/remote/` against the ssh
fixture from `test/remote` as a real server. `scripts/run-remote.sh` starts a
fixture of its own (`.data/remote-e2e`, ports 19232 and 19233), so it can run
beside `mise run cli:remote:test`. The container then joins the fixture's
Docker network instead of `--network none`, and `serve.sh` starts the `remote`
server with `server-a` and an unreachable `gone` under `servers:`. Without the
lane, the `workflows-remote-chromium` project and the `remote` server do not
exist. `mise run ci` runs both lanes, and GitHub CI runs this one in the
`desktop-e2e-remote` job.

## Three Kinds of Test

Each kind is a directory, and each directory is one Playwright project per
browser.

| Kind      | Directory                   | Projects                                              | What goes there                                      |
| --------- | --------------------------- | ----------------------------------------------------- | ---------------------------------------------------- |
| smoke     | `tests/smoke/`              | `smoke-chromium`, `smoke-webkit`                      | The app boots and degrades cleanly: themes, diagnostics, unavailable areas |
| workflows | `tests/workflows/<server>/` | `workflows-chromium`, `workflows-onboarding-webkit`   | A long, ordered journey against a server of its own  |
| features  | `tests/features/<surface>/` | `features-chromium`, `features-webkit`                | One surface in depth against the shared feed server  |

Only the onboarding server has a webkit instance, so only
`workflows/onboarding/` runs on webkit. A new workflow runs on chromium alone
unless its server gets a webkit port too.

`features-webkit` runs only `terminal/`, `drive/`, `flows/` and `applets/`, where WebKit's
pointer, selection and rendering behavior differs. To add a surface, add it to
`testMatch` in `playwright.config.ts`. A test in those surfaces that does not
touch pointer, selection, or rendering differences takes `tag.chromiumOnly`, so
`features-webkit` skips it. If a WebKit bug slips past one, remove the tag.

Keep edge cases at the lowest level that can see them. Component and store
logic belongs in Vitest (`mise run desktop:test`), engine behaviour in Go tests
or a parity fixture. A browser test covers what needs the browser and the full
stack.

## Servers

`scripts/serve.sh` starts one server per row. Each has a private data and
config root, so editor writes and watcher reloads never touch the checked-in
files.

| `server`       | Mock mode      | Browsers         | For                                                                |
| -------------- | -------------- | ---------------- | ------------------------------------------------------------------ |
| `feed`         | `feed`         | chromium, webkit | The default. Six seeded feed items, the fixture flow, a Drive space, the applets in `testdata/applets`. |
| `onboarding`   | `onboarding`   | chromium, webkit | First run: nothing connected, a fake device flow that grants once. |
| `pipeline`     | `pipeline`     | chromium         | The source-to-commit flow and its `/_e2e/source-to-commit` probe.  |
| `action-smoke` | `action-smoke` | chromium         | The actions journey, with a local bare Git remote.                 |
| `action-seed`  | `action-smoke` | chromium         | Starts with no `actions.yml`, to observe first-run seeding.        |
| `remote`       | `feed`         | chromium         | The remote lane only: `server-a` from `test/remote` over ssh, and an offline server. |
| `daemon`       | `feed`         | chromium         | `experimental.daemon` on: the app spawns a hive daemon, which owns the pipeline, and runs as its client. |

A spec picks its server with `test.use`; `baseURL` follows from it:

```typescript
import { expect, tag, test } from '../../../fixtures/test.js'

test.describe('source to commit', { tag: [tag.flows, tag.critical] }, () => {
  test.use({ server: 'pipeline' })

  test('commits Go-appended source messages through the flow engine', async ({ page }) => {
    await page.goto('/')
  })
})
```

To reach a second server from the same test, use `serverURL(server,
browserName)` from `fixtures/servers.ts`. To add a server, add it to
`serve.sh` and `fixtures/servers.ts` together; the port lives in those two
places only.

### Resetting server state

Servers live for the whole run, so a retry would otherwise meet the rows its
failed attempt wrote. Every mock server mounts `POST /_e2e/reset`, which
restores its post-startup baseline. The `serverStateReset` option decides when
the fixture calls it:

| Mode       | When                                                                                  |
| ---------- | ------------------------------------------------------------------------------------- |
| `per-test` | The default. Reset before every test, ahead of `beforeEach` and `page.goto`.          |
| `per-file` | A serial journey whose later tests read what earlier ones wrote. Call `resetServerState()` from `beforeAll`. |
| `off`      | Onboarding. Its device-flow grant is in-memory and one-way; no reset can undo it.     |

A journey on `off` also sets `retries: 0`, because a retry would meet an
already-connected server.

## Test Data

`testdata/` holds what the servers load: flows, `actions.yml`,
`actions-smoke.yml`, the Drive files, and the terminal test image. `serve.sh`
copies it into each server's private root at startup, and fills the
`__RUN_ID__` and remote placeholders in the action-smoke copy. Edit the file
here, never a server's copy. `cmd/desktop/internal/adapter/wailsui/e2e` seeds
IDs that the fixture flow names, and a Go test there reads
`testdata/flows/frontend-triage.yaml` to keep them in step.

## Tags

Tags live in `fixtures/tags.ts`. Use `tag.*` from there, never string literals.

- Surface: `@feed`, `@palette`, `@drive`, `@flows`, `@actions`, `@terminal`,
  `@chats`, `@integrations`, `@notifications`, `@onboarding`, `@settings`,
  `@diagnostics`
- Priority: `@critical`
- Scope: `@chromium-only`, on a single test

Put the tags on the file's `test.describe`; add a surface tag to a single test
when that test covers a second surface (the palette tests in
`features/feed/feed.spec.ts`).

An auto fixture fails any test that breaks these rules:

- Every tag exists in `fixtures/tags.ts`.
- A test has at least one surface tag.
- `@critical` appears only in `smoke/` and `workflows/`.

Every smoke and workflow test is `@critical`, so `--grep @critical` runs those
and nothing else. To add a tag, add it to `tag` and, for a surface, to
`surfaceTags`.

## Helpers and Selectors

Import `test`, `expect` and `tag` from `fixtures/test.ts`. The other helpers:

| Module                | Gives you                                                                        |
| --------------------- | -------------------------------------------------------------------------------- |
| `fixtures/servers.ts` | `serverURL(server, browserName)`                                                 |
| `fixtures/paths.ts`   | `screenshotPath(name)` and `testdataPath(...parts)`, independent of spec depth   |
| `fixtures/wails.ts`   | `bindingID(service, method)`, the numeric ID a mocked binding call must answer   |
| `fixtures/terminal.ts` | `mockTerminalAPI(page, answers)` and `noAgents`, a mocked terminal HTTP API by path. `mockTerminal(page, options)` adds sessions, windows and bindings on top |

Name screenshots with `browserName`, not the project name.

Select on `data-testid`, not on DOM structure or CSS classes. The same ids are
the agent API for the native app (the `desktop-ui-audit` skill), so renaming
one breaks both; grep `tests/` first. If an element has no id, add one to the
component.

When a second spec needs a helper, move it into `fixtures/`. Selectors and
actions for one page that several specs share go in a page object under
`pages/`.
