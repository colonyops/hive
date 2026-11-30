# Distribution Reference

Concrete infrastructure and runbook for shipping the desktop app, and the one release run that ships it with the hive CLI. Decisions behind this: [r2-manifest-distribution](decisions/2026-07-23-r2-manifest-distribution.md) (GitHub release assets + R2 manifests), [release-channels](decisions/2026-07-23-release-channels.md) (the manifest layout), [every-program-ships-under-one-shared-version](decisions/2026-10-01-every-program-ships-under-one-shared-version.md) (one version, one release run), [problem-reports-are-github-issues](decisions/2026-09-14-problem-reports-are-github-issues.md) (problem reporting).

## Infrastructure

| Thing | Value |
| ----- | ----- |
| Cloudflare account | `bce6b95e4e84d92b1972d3b55b6cfaf6` |
| Zone | `hivedesktop.com` (`654b5078db773efcbf7c73b7c67eae89`) |
| Landing page | GitHub Pages → https://hivedesktop.com (source: `docs/`, deployed by `.github/workflows/deploy-site.yml`) |
| Artifacts | Assets of the GitHub release `v<version>` on `colonyops/hive` |
| Manifest bucket | R2 `hive-desktop-releases` (ENAM, Standard) |
| Manifest domain | https://dl.hivedesktop.com (bucket custom domain, public, TLS ≥ 1.2) |
| Liveness probe | https://dl.hivedesktop.com/healthcheck.txt |

## Release layout

```
GitHub release v<full-semver>                # immutable desktop assets, beside the CLI's
├── Hive-<ver>-darwin-universal.dmg
├── Hive-<ver>-darwin-universal.zip
├── Hive-<ver>-linux-amd64.tar.gz
├── Hive-<ver>-linux-arm64.tar.gz
├── SHA256SUMS                               # the desktop artifacts
└── checksums.txt, hive_*.tar.gz             # the CLI, attached by GoReleaser

R2 hive-desktop-releases
└── desktop/channels/{stable,beta,dev}/latest.json   # mutable pointers; every release writes all three
```

R2 holds only the three manifests, so the bucket stays a few kilobytes no matter how many releases ship. Releases up to 0.74.0 left their artifacts under `desktop/releases/<ver>/` in the bucket; a rollback to one of them needs those objects, so delete them only when no rollback should reach that far.

One `SHA256SUMS` lists every desktop artifact in the release. A logical publish uploads each asset once. Recovery may fill assets a failed attempt did not reach, but reuses an existing asset only when GitHub's sha256 digest for it matches the local file, so nothing a manifest may name is rewritten.

GitHub serves an asset URL as a `302` to its asset host. The updater, the install script (`curl -L`), and browsers all follow it. Immutable releases must stay off for the repository, because the publish workflow attaches the CLI archives after the desktop publish has published the release.

## Artifact formats

| Platform | Artifact | Notes |
| -------- | -------- | ----- |
| `darwin-universal` | `.dmg` holding `Hive.app` + an `/Applications` symlink | **The human download.** Universal binary, Developer ID signed, notarized + stapled — the image itself, not just the app inside (decision [macos-dmg-installer](decisions/2026-08-03-macos-dmg-installer.md)) |
| `darwin-universal` | `.zip` of `Hive.app` | **The update artifact.** Same signed, notarized, stapled app; the updater cannot consume a disk image |
| `linux-amd64` | `.tar.gz` of a single `hive-desktop` binary | Unsigned; integrity comes from the manifest sha256 |
| `linux-arm64` | `.tar.gz` of a single `hive-desktop` binary | Same, built for aarch64 |

macOS is the one platform that publishes two artifacts, because the two jobs conflict: the Wails updater declares its artifact filetype as `zip` and unpacks it in place, while a first-time user needs an install affordance a bare `.app` in `~/Downloads` does not give them. Both are cut from the same signed, stapled app in the same publish, so they cannot drift.

The Linux tarballs contain **exactly one entry, and that entry is the binary**. This is a hard requirement of the updater, not a style choice: it rejects archives with more than one top-level entry, and its helper renames whatever it extracts directly over the running executable — so a wrapper directory would replace the binary with a directory. `cmd/tools/release` builds the archive itself and re-reads it to assert entry count, name, type, and the executable bit before uploading.

## Manifest schema (`latest.json`)

```json
{
  "channel": "stable",
  "version": "1.4.0",
  "pub_date": "2026-08-01T00:00:00Z",
  "summary": "Terminal paste fixes and installed-font support.",
  "notes": "## Added\n\n- ...",
  "platforms": {
    "darwin-universal": {
      "url": "https://github.com/colonyops/hive/releases/download/v1.4.0/Hive-1.4.0-darwin-universal.zip",
      "sha256": "<hex>",
      "size": 48123456,
      "installer_url": "https://github.com/colonyops/hive/releases/download/v1.4.0/Hive-1.4.0-darwin-universal.dmg",
      "installer_sha256": "<hex>",
      "installer_size": 47987654
    },
    "linux-amd64": {
      "url": "https://github.com/colonyops/hive/releases/download/v1.4.0/Hive-1.4.0-linux-amd64.tar.gz",
      "sha256": "<hex>",
      "size": 41234567
    },
    "linux-arm64": {
      "url": "https://github.com/colonyops/hive/releases/download/v1.4.0/Hive-1.4.0-linux-arm64.tar.gz",
      "sha256": "<hex>",
      "size": 40123456
    }
  }
}
```

Platform keys come from `platformKey` in `cmd/desktop/internal/adapter/wailsui/updater_provider.go`: macOS ships one universal build so both arches resolve to `darwin-universal`; everything else is `<os>-<arch>`.

`summary` and `notes` carry the version's desktop release notes: its changelog entry. They are the *only* place a pending release's notes exist, since the app's own copy is embedded in the build it describes and that build is not installed yet (ADR release-notes-ship-inside-the-binary). Both are optional — manifests published before the changelog existed still parse. The updater reads them into `UpdateInfo.Notes`, but **no surface renders that field yet**: an update-available prompt that wants to say what the update contains is still to be built, and should read `summary` and `notes` separately rather than the flattened `UpdateInfo.Notes`.

`url`/`sha256`/`size` are the artifact the **updater** downloads. The `installer_*` fields are the artifact a **human** downloads, and appear only where the two differ — today, macOS. They are optional and must be read as a set: a consumer either has all three or treats the platform as having no separate installer, because a URL without its checksum would mean installing unverified bytes. Consumers written against the pre-installer schema keep working; the updater ignores unknown fields.

## Landing page

The download buttons on hivedesktop.com resolve through a channel manifest at runtime, so shipping a release does not require redeploying the site. The page fetches `channels/<channel>/latest.json` from `dl.hivedesktop.com` directly. The bucket must allow cross-origin reads from `https://hivedesktop.com`; without that rule the fetch fails and the buttons keep their fallback links. The page links an artifact only when its URL is under `https://github.com/colonyops/hive/releases/download/` or, for a rollback to an older release, on `dl.hivedesktop.com`.

Two surfaces consume it (`docs/docs/javascripts/download.js`): the landing page's hero and CTA buttons, which offer the visitor's own platform, and the `## Install` section of Getting Started, which lists every platform in the manifest with its file size and SHA-256. Both read `installer_url`, `installer_sha256`, and `installer_size` as a set when present and fall back to `url` otherwise: on macOS the zip is the updater's artifact, and handing it to a first-time visitor is the problem the DMG exists to solve. The page reads the manifest's own `channel` field and labels anything but `stable`.

Both surfaces are an upgrade over markup that already works — the buttons start as links to the `## Install` section and the panel starts as a pointer at the install script — so a failed fetch or a platform with no build leaves a page that still tells a visitor how to install. `download.js` asks for `stable`. The site deploys from the publish workflow, after the release has written that manifest.

## Install script

The one-line installer ([ADR install-script](decisions/2026-07-27-install-script.md)) is a static file of the site, `docs/docs/install.sh`, and `deploy-site.yml` deploys it with the site:

```
curl -fsSL https://hivedesktop.com/install.sh | bash
```

It detects OS+arch, resolves the channel's latest build from the **same manifest the updater reads** (`channels/<channel>/latest.json`), and verifies the artifact's sha256 from the manifest before installing. On macOS it unzips `Hive.app` into `/Applications` (falling back to `~/Applications`). On Linux it installs under `~/.local/share/hive`, checks the binary's linked runtime libraries, and writes the icon and `.desktop` entry under `XDG_DATA_HOME` (defaulting to `~/.local/share`). The channel defaults to stable; pass another with `… | bash -s -- --channel dev` or the `HIVE_CHANNEL` env var. It always installs the channel's latest — no version pin — and re-running upgrades in place. It leaves `PATH` unchanged. The `hive` command is the app's own: first run offers to link `~/.local/bin/hive` to the installed executable, and Settings ▸ Hive CLI has the same switch. The link follows every app update because the updater replaces the executable at the path the link names.

- The script and its page are public and crawlable: `docs/docs/install.sh` and the `## Install` section of `docs/docs/desktop/getting-started/index.md`, both in the generated sitemap. They sat behind a path token before the URL became public (ADR [install-script](decisions/2026-07-27-install-script.md)). The URL is published in the README and the docs, so treat it as stable.

## Problem reporting

"Report a problem" (System settings ▸ Diagnostics) opens `issues/new?template=bug-desktop.yml` on colonyops/hive with the build version and the OS/arch/commit line filled in, and attaches nothing. "Save a diagnostic bundle" is a separate command that writes `<DataDir>/reports/hive-report-<id>.json.gz` and opens no browser. Nothing is uploaded, and a bundle must never go on an issue: ask for one and give the reporter a private channel (ADR [problem-reports-are-github-issues](decisions/2026-09-14-problem-reports-are-github-issues.md)).

There is no infrastructure behind it — no bucket, no token, no worker route. **Teardown of the retired path is still owed.** Wrangler cannot list objects, so the inventory goes through the S3 API with the same credential pair `publish` uses (`R2_ACCESS_KEY_ID` / `R2_SECRET_ACCESS_KEY`, repo-root `.env`):

```bash
# 1. Inventory what is in the bucket, and keep anything worth keeping.
#    R2_ACCOUNT_ID is the account id in the table at the top of this page.
curl --aws-sigv4 aws:amz:auto:s3 --user "$R2_ACCESS_KEY_ID:$R2_SECRET_ACCESS_KEY" \
  "https://$R2_ACCOUNT_ID.r2.cloudflarestorage.com/hive-desktop-reports?list-type=2&prefix=reports/"

# 2. Then delete the bucket and the secret of the retired hive-desktop-web worker. Both are irreversible.
wrangler r2 bucket delete hive-desktop-reports
wrangler secret delete REPORT_TOKEN --name hive-desktop-web

# 3. Drop the WAF rate-limiting rule on hivedesktop.com + /api/report (dashboard).
```

## Cache-Control (set at upload)

- `desktop/channels/**/latest.json`: `no-cache`

## Publish flow

**One release run ships every program under one version** (ADR [every-program-ships-under-one-shared-version](decisions/2026-10-01-every-program-ships-under-one-shared-version.md)). The version is semver, bumped in lockstep for every program and tagged `v<version>`; the first shared release is `v0.60.0`, after the CLI's v0.59.0. The release notes name it: `mise run changelog:promote` bumps the newest published version (by minor, or `--bump patch|major`) and writes every program's entry for it, and the release publishes the newest version that every program has an entry for and no release has published.

The pipeline is the Go CLI in `cmd/tools/release`, run on the maintainer's machine because the signing keys live there. **The desktop publishes every platform at once, from that one machine** (decision [linux-tarball-distribution](decisions/2026-07-27-linux-tarball-distribution.md)). `publish`:

1. builds the universal .app, Developer ID signs it with an ephemeral keychain, notarizes + staples it, packages without macOS AppleDouble metadata, and verifies the extracted archive's signature and stapled ticket;
2. builds the installer `.dmg` from that stapled app, signs it, notarizes and staples **the image** (a second Apple round trip), then mounts it and asserts the layout the user will see;
3. builds `linux-amd64` and `linux-arm64` in a container, asserting each binary carries the version stamp and each tarball still satisfies the updater's single-entry rule;
4. writes one `SHA256SUMS` covering all four, pushes the lightweight `v<semver>` tag at the release commit, creates the version's one GitHub release from it with `release changelog notes <version>` as the body, and attaches the four artifacts and `SHA256SUMS` to it;
5. writes the stable, beta, and dev manifests to R2 naming those assets, and verifies every published artifact — installer included — against the manifests it just wrote;
6. dispatches `.github/workflows/publish.yml` for the tag, then waits for the run. The workflow builds the CLI with GoReleaser, which adds the CLI archives to the existing release and leaves its body and the desktop assets alone (`release.mode: keep-existing`), publishes the Homebrew cask, and deploys the site. The release takes GitHub's Latest flag when the desktop publish creates it, which the CLI's update check reads, so for the few minutes the workflow runs the CLI announces a version whose archives are not attached yet. `release github <version>` recovers a release whose CLI half failed: it reuses the tag, watches a run still in progress, reports one that succeeded, and dispatches a new run only when the release has no CLI archives yet (no `checksums.txt`). GoReleaser attaches them before the cask publish and the site deploy, so for a run that failed after that point it names the `gh run rerun <id> --failed` to run instead; a second run would collide with those assets.

Publishing every desktop platform in one process is what keeps the manifest-advancement rule (below) usable: a second publish topping up another platform would be rejected for not advancing the version the first just set. It also means a release needs macOS, a running Docker, **and** an authenticated `gh` on the same machine. `next`, `prepare`, and `verify` handle version selection, preflight validation, and standalone diagnostics without separate scripts.

### Building Linux from macOS

The Linux binary is built in a container so a Mac can produce it: `cmd/desktop/build/docker/Dockerfile.linux` mirrors ubuntu-24.04 (GTK 4.14, the repo's pinned Go, the pinned wails3, all base images digest-pinned) and runs the **same** `wails3 task linux:build` a native Linux host would, so a locally driven release cannot diverge from a native build. The image is tagged per architecture — it carries a native toolchain, so an arm64 image cannot serve `--platform linux/amd64` — plus a fingerprint of the Dockerfile and the wails3 pin, so a pin bump or Dockerfile edit rebuilds it instead of silently reusing a stale image.

```bash
ARCH=arm64 mise run desktop:build:linux:image   # optional pre-build, ~5 min per arch
mise run desktop:build:linux                    # binary only → cmd/desktop/bin/hive-desktop
```

Building the non-host architecture (amd64 on Apple Silicon) works but runs the image build *and* the compile under emulation — budget considerably more time. The Go module cache is mounted **read-only** from the host and `GOPROXY=off` is set, so the container resolves every module from that cache and never fetches one itself, and the third-party npm code it runs (with lifecycle scripts disabled) cannot poison the cache the host's own builds trust; `node_modules` lives in a per-arch named volume so the host's macOS-native copy is never mounted in.

**Local release** (the normal path; secrets from the gitignored repo-root `.env`, loaded by mise). Land the release notes first: run `/release-prep`, or `mise run changelog:promote` and `mise run changelog:pr`, and merge the pull request. Then:

```bash
mise run release              # publish the version the promoted notes name
mise run release -- --dry-run # exercise the prompts without publishing
```

The interactive command refreshes release tags, checks the source and GitHub authentication, takes the version from the promoted release notes, and validates it against every tag and live manifest. Publishing requires an explicit confirmation. It then runs `mi check` and `mi desktop:frontend:test`, verifies that the confirmed commit is still current and clean, and publishes.

`--dry-run` is a prompt preview that also works from a dirty feature worktree. It reads live manifests and tags and validates the version, but skips the clean-main and GitHub-authentication requirements and stops after confirmation without running gates, building artifacts, uploading, tagging, or dispatching the workflow.

`mise run release:publish -- <version>` is the low-level publisher used for local build diagnostics and recovery (`--skip-upload`, `--skip-notarize` with `--skip-upload`, `--force`, `--resume`); do not use it to bypass the interactive confirmation for a normal public release. `publish` pushes the `v<semver>` tag before it creates the release, verifies every live manifest and downloads the public artifact to verify its size and SHA-256, then dispatches the publish workflow — do not tag by hand. A local build (`--skip-upload`) records nothing on GitHub. `verify` remains available for later diagnostics without rebuilding, and `release github <version>` re-runs the GitHub side alone.

Rules enforced by the publisher:
1. Release preparation requires a clean, current `main`. Publishing requires the same state. Source state is checked again immediately before upload.
2. Every program must have an entry for the version, with a summary: `cmd/hive/releasenotes/changelog/<version>.md` and `cmd/desktop/releasenotes/changelog/<version>.md`. It is checked before anything is built, because the desktop embeds its notes and the publish workflow renders the CLI's from the tagged commit, so an entry written afterwards would describe a release that cannot display it (ADR release-notes-ship-inside-the-binary). Create them with two commands: `mise run changelog:promote` collapses every program's `changelog/unreleased/` into its entry for the next version and deletes the fragments, and `mise run changelog:pr` commits the entries on their own branch and opens the pull request. Edit the entries between the two: each is the sum of every PR since the last release, so consolidate near-duplicate bullets and write the `summary`, which `changelog:pr` and the release gate both refuse when empty (ADRs release-notes-accumulate-as-fragments, every-program-keeps-its-own-release-notes-and-promotes-them-under-one-version).
3. SQLite migrations must be contiguous, and every migration present in the latest reachable `v*` tag must keep its filename and contents. A migration directory can move only when the checker gets the released directory as its second argument, until the next release tags the new path. Both `prepare` and `publish` run `scripts/check-migration-order.sh` before release work begins.
4. A version is a bare `X.Y.Z` that advances every tag and every live manifest; a prerelease is rejected.
5. `latest.json` is written for **every channel** (stable, beta, and dev), so installs that follow any of them converge on the release.
6. A release's desktop assets are immutable. A normal re-publish rejects any asset already on the release. Resume reuses one only when GitHub's digest and size for it match the verified local artifact, and replaces an asset GitHub never finished receiving; `--force` remains a separate manual override and cannot be combined with `--resume`. A draft release is refused, because its assets need authentication to download.
7. The `v<semver>` tag is pushed before the release is created; an existing tag pointing at another commit is a conflict and a tag already at the release commit is reused. After the artifacts are live and verified, the publish workflow is dispatched; a run already in progress or finished for the tag is watched or reported rather than dispatched again. The workflow queues a second dispatch for one tag behind the first.

### Recovering an interrupted publish

Manifest PUTs to R2 retry bounded transient curl failures. A failed `gh release upload` does not retry. If either fails after the build finished, keep `cmd/desktop/bin` intact and resume the same version:

```bash
mise run release:publish -- <version> --resume
```

Resume does not rebuild, sign, or submit anything to Apple. It loads the four versioned artifacts already in `cmd/desktop/bin`, verifies both macOS signatures and stapled tickets, checks both Linux archive shapes, confirms every binary carries the current release commit, and reconstructs `SHA256SUMS`. It reuses the tag and the GitHub release, reuses every asset whose GitHub digest matches the local artifact, uploads missing ones, and completes any channel manifests not already written. A manifest already on the version must have identical notes and artifact metadata; a conflicting or newer manifest stops recovery.

Do not cut a replacement version for a partial upload, and do not use `--force`: both discard the verified build that resume exists to preserve. If `cmd/desktop/bin` was deleted or any local artifact differs from an already-uploaded asset, the interrupted version cannot be resumed safely. If the desktop assets and the manifests are already live and only the CLI workflow failed, use `go run ./cmd/tools/release github <version>` instead.

## Installing on macOS

Open `Hive-<ver>-darwin-universal.dmg` and drag Hive onto the `/Applications` shortcut in the window. Gatekeeper is satisfied without a right-click-to-open dance: the image carries its own notarization ticket, and so does the app inside it, so the copy in `/Applications` validates even offline.

Installing into `/Applications` is what the in-app updater expects — an app left in `~/Downloads` is subject to translocation, where the running bundle is a read-only mount the updater cannot replace. The [install script](#install-script) puts the app in the same place without the DMG, and is the path invites point at.

## Installing on Linux

Linux ships a plain tarball, deliberately — no `.deb`, `.rpm`, AppImage, or repository (decision [linux-tarball-distribution](decisions/2026-07-27-linux-tarball-distribution.md)). Download it, verify it, and put the binary somewhere on `PATH` **that your user owns**, which is what makes in-app updates work:

```bash
VER=1.4.0
BASE=https://github.com/colonyops/hive/releases/download/v$VER
ARCH=amd64                                  # or arm64
curl -fLO "$BASE/Hive-$VER-linux-$ARCH.tar.gz"
curl -fL "$BASE/SHA256SUMS" | grep "linux-$ARCH" | sha256sum -c -

mkdir -p ~/.local/bin
tar -xzf "Hive-$VER-linux-$ARCH.tar.gz" -C ~/.local/bin
~/.local/bin/hive-desktop
```

Runtime dependencies are GTK 4 and WebKitGTK 6.0 — `libgtk-4-1` + `libwebkitgtk-6.0-4` on Debian/Ubuntu, `gtk4` + `webkitgtk6.0` on Fedora, and `gtk4` + `webkitgtk-6.0` on Arch. Ubuntu 24.04 / Debian 13 / Fedora 40 or newer satisfy these from the base repos. This follows the [default Wails Linux stack](https://v3.wails.io/guides/build/linux/).

**System tray.** Hive normally hides to the tray when you close its window, and the tray menu is where profiles and Quit live. That needs a StatusNotifier host: Ubuntu, KDE, XFCE, and Cinnamon have one; **vanilla GNOME (Fedora Workstation, Debian GNOME) does not** unless you install the [AppIndicator extension](https://extensions.gnome.org/extension/615/appindicator-support/). Hive checks the session bus at startup, and when no host owns `org.kde.StatusNotifierWatcher` it makes closing the window quit the app instead of hiding it — otherwise closing would leave it running with no window and no tray to restore it from.

The terminal installer creates `hive-desktop.desktop` and installs the app icon in the user's XDG data directory, then refreshes the desktop database when `update-desktop-database` is available. A manually extracted tarball does not create that integration.

## Auto-update

The in-app updater (`cmd/desktop/internal/adapter/wailsui/updater_provider.go`) polls `https://dl.hivedesktop.com/desktop/channels/<channel>/latest.json`, compares semver against the running version, and downloads the manifest's artifact URL (a GitHub release asset; the HTTP client follows GitHub's redirect) with the manifest's sha256 verified by the Wails updater. A published build follows the stable manifest (a build from before the single version follows the channel its prerelease identifier named), and `updates.channel: stable|beta|dev` in the desktop `settings.yaml` overrides that. Every release writes all three manifests, so each of them leads to the same release. Source builds (version `dev`) never self-update.

On both platforms the update is an in-place swap: the framework downloads and verifies the artifact, unpacks it, and a detached helper waits for the app to exit before renaming the new payload over the old one and relaunching.

**Linux specifics** (`cmd/desktop/internal/adapter/wailsui/updater_staging.go`) — two properties of that helper need handling, and neither shows up on macOS:

- **The swap is a bare rename with no cross-device fallback**, while the framework stages downloads under `$TMPDIR`. On every distro that mounts `/tmp` as tmpfs — Fedora, Arch, openSUSE, RHEL 9+, Debian 13+ — that rename fails with `EXDEV`, and the user watches the app relaunch on the old version. Hive works around it by pointing `$TMPDIR` at the running binary's own directory for the duration of the download, so staging lands on the filesystem the rename has to reach. The override is scoped to the download rather than set at startup, because `$TMPDIR` is inherited by the terminal and shell commands the output worker spawns.
- **An install the user cannot write can never self-update.** A tarball unpacked into a root-owned prefix like `/usr/local/bin` fails when the helper tries to write its backup. Hive probes for this *before* downloading and reports that the install must be updated the same way it was installed. Installing under `~/.local/bin` avoids it entirely.

## Rollback

Rewrite every channel's `latest.json` (stable, beta, and dev) to point at a prior release's artifacts: the GitHub release assets for a release after 0.74.0, or `desktop/releases/<semver>/` in R2 for an older one; every release writes all three, so a rollback of one leaves the installs that follow the others on the bad release. Never modify or delete release artifacts as part of a rollback.

## Retention

New releases add nothing to R2 except the three manifest rewrites. The artifacts earlier releases left under `desktop/releases/` can be deleted, oldest first, once no rollback should reach them; the `-dev.` prereleases among them can go first.

## Credentials

- `R2_ACCESS_KEY_ID` / `R2_SECRET_ACCESS_KEY` (local `.env`) — S3 credentials for `hive-desktop-releases`, used only to write the manifests.
- Signing/notary set (local `.env`): `MACOS_CERTIFICATE`, `MACOS_CERTIFICATE_PWD`, `MACOS_SIGN_IDENTITY`, `AC_API_KEY`, `AC_API_KEY_ID`, `AC_API_ISSUER_ID`. macOS only — Linux publishing needs nothing beyond the R2 pair.
- `gh` authentication (`gh auth status`) — the maintainer's own GitHub login, used to create the GitHub Release and upload the desktop assets; the tag push uses `git`'s configured push credentials. Not a repo secret. `publish` checks it in preflight so a missing login aborts before the build.
