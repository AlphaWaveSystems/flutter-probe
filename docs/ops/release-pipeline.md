# Release pipeline: canary → dogfood → stable

Every release passes through a canary channel and a dogfood gate before it
becomes the stable version that `brew install AlphaWaveSystems/tap/probe` and pub.dev serve. No
step in this pipeline depends on a human; the gates are checks, labels and
timers.

## Channels

| Channel | Tag | Workflow | Installs as |
| --- | --- | --- | --- |
| Canary | `vX.Y.Z-next.N` | `release-canary.yml` | `brew install AlphaWaveSystems/tap/probe@next`; agent from the tagged source (git dependency, `path: probe_agent`); a pub.dev pre-release is published only when the pubspec version carries `-next.N`. User guide: website `getting-started/installation` |
| Stable | `vX.Y.Z` | `release.yml` + `publish-pub-dev.yml` | `brew install AlphaWaveSystems/tap/probe`; pub.dev stable |

`scripts/release.sh X.Y.Z` (or `X.Y.Z-next.N`) bumps three of the version files and prints the remaining steps. It does not commit or tag.
The release PR is merged first, and the tag goes on its merge commit (`git tag vX.Y.Z <merge-commit-sha>`, then
`git push origin vX.Y.Z`). A canary is tagged the same way; the stable tag waits for the gate or a waiver.

## Stages

1. **Merge.** A PR merges only after CI and the `review-agent.yml` check pass.
   The review agent runs an automated review and submits an approving review
   on a clean verdict. Without a configured reviewer the `anthropic` and `local`
   providers fail closed and the PR waits for a human; the default `oauth`
   provider without its token skips the review with a notice and succeeds (no
   review is posted, so nothing approves). It only reviews same-repository branches from owners,
   members and collaborators, reviews the diff (never a checkout of the PR
   branch) as untrusted input. A branch behind `main` is reviewed as it is, so
   no update from `main` is needed before review: the merge queue tests the PR
   merged with `main` before anything lands.
   Only a pull request into `main` is approved, and the approval is bound to
   the reviewed head commit. A person then adds the pull request to the merge
   queue: GitHub does not let a workflow's `GITHUB_TOKEN` do that (it takes a
   personal access token or a GitHub App token). The required checks still gate
   the merge, and a later push dismisses the approval.
   Branch protection must keep "dismiss stale pull request approvals when new
   commits are pushed" on: it is what stops an approval from carrying over to
   a new commit.
2. **Canary.** Tagging `vX.Y.Z-next.N` publishes a GitHub pre-release, the
   `probe@next` Homebrew formula and pre-release Dart packages. The stable
   formula is untouched. The iOS system-dialog driver (`probe-ios-driver.zip`)
   is built by a separate, non-blocking `ios-driver` job and attached to the
   pre-release afterwards, so `probe ios-driver install` works against a
   canary; if that job fails the canary stays valid and the install reports a
   404. Canaries carry no Studio, `.mcpb` or Windows assets; those are stable only.
3. **Dogfood gate** (`dogfood-gate.yml`, dispatched with the canary version):
   - the fixture twin-app suite runs on named iOS simulator and Android
     emulator devices with the pinned canary (`PROBE_AGENT_NO_UPGRADE=1`);
   - an internal dogfood app then runs its own full E2E suite against the same
     canary. The app registers itself on the runner as `~/dogfood/gate.sh`; the
     repository never names it.
   - Both must pass. **One green gate of about five minutes on the named
     devices** is required before a stable tag; there is no second-day gate.
     The 24-hour auto-rollback watch after the stable tag (stage 5) stays. The
     separate 14-day soak toward 1.0 (issue #325) is unrelated and unchanged.
   - Without a self-hosted runner (`vars.DOGFOOD_RUNNER_READY` unset) the
     workflow opens a `dogfood: gate request` issue instead; the gate is then
     run locally and reported with the `dogfood/passed` or `dogfood/failed`
     label and the failing test names.
4. **Promote.** Tag `vX.Y.Z`. `release.yml` builds, publishes the release, and
   updates the stable Homebrew formula; `publish-pub-dev.yml` publishes the
   stable Dart packages; CHANGELOG and docs are updated in the release PR.
   The GitHub release body is the version's CHANGELOG section, capped at 60 KB
   (`release.yml`): a longer section is cut at a line, with a link to the full
   text at the tag. The release action fails on a body over 128 KiB on Linux.
5. **Rollback** (`auto-rollback.yml`). An issue labelled `prod-incident` within
   24 hours of a stable release marks the previous stable release as `latest`
   again, restores its Homebrew formula and comments on the issue. Tags are
   never moved or deleted. pub.dev packages cannot be unpublished; pin the
   agent to the previous version until the hotfix ships.

## Review agent providers

When the Claude reviewer exits unsuccessfully, the workflow reports a fixed, broad diagnostic for a possible authentication failure, rate or usage limit, timeout, or other exit. It does not print the reviewer output, which can contain sensitive material. These categories are hints, not proof of the cause; check the provider account and configuration. A failed reviewer does not approve a PR.

The repository variable `REVIEW_PROVIDER` selects who reviews (default `oauth`).
A missing `anthropic` key or `local` URL fails the check. A missing `oauth` token
(`CLAUDE_CODE_OAUTH_TOKEN`) does not: the review job skips every review step,
writes a notice to the run and succeeds. No review is posted, so the check goes
green without an approval; a human review is still needed wherever branch
protection requires one. Set the secret to turn the automated review back on.

| `REVIEW_PROVIDER` | Credential | Runs on | Can approve |
| --- | --- | --- | --- |
| `oauth` (default) | secret `CLAUDE_CODE_OAUTH_TOKEN`, created with `claude setup-token` | hosted runner | yes |
| `anthropic` | secret `ANTHROPIC_API_KEY` | hosted runner | yes |
| `local` | variable `REVIEW_LOCAL_URL` (an OpenAI-compatible endpoint; optional `REVIEW_LOCAL_MODEL`) | self-hosted `dogfood-mac` runner | **no** |

`local` is an extra required pre-screen only (secrets, leaked internal names,
CHANGELOG and docs checks). It posts no review, so a human approval is still
required by branch protection; the check just goes red when the pre-screen
finds something. The runner needs `git`, `gh`, `jq`, `curl` and `openssl`.

How the agent stays safe, in every mode:

- It reviews only branches in this repository by owners, members and
  collaborators. Anything else fails the check (a skipped required check would
  count as passing, so it fails instead of skipping).
- The model has no tools. It receives one prompt: the repository conventions
  from the trusted base commit and the diff between random markers, declared
  untrusted. Nothing from the PR (diff, title, body, branch name) reaches a
  shell through `${{ }}`; values pass through `env:` and are validated.
- A credential-shaped string in the added lines fails the check before any model
  sees the diff. Diffs over 400 KB need a human.
- The verdict counts only as the exact first line of the reply
  (`VERDICT: APPROVE` or `VERDICT: REQUEST_CHANGES`); anything else rejects.
- An approval is bound to the reviewed commit, so a later push cannot inherit
  it. The branch must contain the current tip of its base at review time and
  again just before the review is submitted. Branch protection should also keep
  "require branches to be up to date" and the merge queue on, which re-check
  at merge time.
- The Claude Code CLI version is pinned (variable `CLAUDE_CODE_VERSION`
  overrides the default) and the actions are pinned by commit.
- Dependabot PRs are not reviewed by this agent (their author association is
  not trusted and Actions secrets are not exposed to them); they follow their
  own soak workflow.

## Before a release: the release PR checklist

Do this in the release PR (the version bump and the CHANGELOG section), before the canary tag. `scripts/release.sh` only bumps
three of these files and does not commit or tag, so the release PR does the rest by hand.

Version-bearing files (set all to the new `X.Y.Z`):

- `VERSION` (the landing page badge reads it at build time)
- `probe_agent/pubspec.yaml` and `probe_agent/lib/src/agent_version.dart`
- `vscode/package.json` and both `version` entries of `vscode/package-lock.json`
- `docs/wiki/Home.md` ("Current version")
- `ios-driver/UITests/Driver.swift` (the version the driver reports)
- `native-test-apps/flutter/pubspec.lock` (run `flutter pub get` there)
- `CHANGELOG.md` (move Unreleased into `[X.Y.Z] - date`, grouped Added / Changed / Security / Fixed / Docs) and `probe_agent/CHANGELOG.md`
- The stable Homebrew formula (in the tap repository, changed there) states macOS 13 (Ventura) or later from the next release on, because the macOS binaries are built with Go 1.27 and need it

Packages with their own version line (not the CLI version): `flutter_probe_annotation` (`probe_annotation/pubspec.yaml`) and
`flutter_probe_gen` (`probe_gen/pubspec.yaml`). `publish-pub-dev.yml` has a job for each of them (see **How the packages are published** below), but pub.dev refuses a version it already has and the workflow skips it, so a package whose contents changed since its version was last set stays at the old contents forever (both sat at 0.9.9
from 2026-05-13 until 0.35.0). Before the tag:

- Run `scripts/check-pub-version-bump.sh`. It fails for a package whose contents changed after the version was first set. The baseline is the
  oldest commit on the first-parent history of the pubspec whose version VALUE is the current one, so a change of spacing, a comment or the position
  of the line is not a bump, and a value that changed and changed back (0.35.0, 0.35.1, 0.35.0) is judged from its first appearance, because pub.dev
  may already hold that version with the contents of that time. More than `lib/` ships (`probe_gen/build.yaml` is the builder definition, and the
  pubspec's dependency ranges, environment and description are what a consumer resolves), so every file of the package directory counts, and the
  whole `pubspec.yaml` (a changed version line with the same value is a pubspec change), except `CHANGELOG.md`, `README.md` and `test/`. A new
  `example/` directory would count, since pub publishes it. The version line must be exactly `version: X.Y.Z` (a `-pre-release` and a `+build`
  suffix are allowed, one space, no comment), and the pubspec must have exactly one line that starts with `version:` in column 0; anything else is
  an error. The rule assumes the packages change by squash merge, one commit per pull request, and walks the first-parent history for that reason. A
  merge commit (`git merge --no-ff`) of a side branch that holds a bump and then a later edit is one commit on that walk: it is the baseline, the edit
  in it counts as part of the bump, and the check prints `ok`. That is right for a version that was never published (the bump and the edit ship
  together), but the check cannot see the bump commit inside the merge, so merge package changes by squash only. (A side branch that edits a package
  whose version was set earlier on main fails like any later edit.) The check judges the committed state of the commit HEAD points at and prints which
  one; `scripts/release.sh` runs it for a stable version on a clean tree, notes when HEAD does not contain `origin/main`, and stops on a failure. The
  workflow below, which judges the tagged commit, is the authority. A comparison with the archive pub.dev holds is a possible follow-up, not done.
  The fix is a bump in the release PR: set the new version in the pubspec, add a
  section to the package CHANGELOG, and set the `flutter_probe_annotation: ^X.Y.Z` / `flutter_probe_gen: ^X.Y.Z` install snippets
  (`scripts/docs_annotations_test.go` checks them against the pubspecs).
- `probe_gen` needs `flutter_probe_annotation` 0.35.x, never older than 0.35.0: its constraint is `">=X.Y.Z <X.(Y+1).0"` for the annotation version `X.Y.Z`
  (the same reach as `^X.Y.Z` on a 0.x package, written as a range so `dart pub publish --dry-run` has no warning about a single allowed version). The
  generator then never resolves an annotation package that lacks the classes it writes. `scripts/pub_gen_annotation_range_test.go` checks the range
  against `probe_annotation/pubspec.yaml`, so a bump of the annotation package fails it until the range is moved with it. The `dependency_overrides`
  path stays in the published pubspec; pub ignores the overrides of a package that is used as a dependency, so consumers resolve the range
  (<https://dart.dev/tools/pub/dependencies#dependency-overrides>).
- **A package change that lands after the bump commit but before the release tag needs a second bump.** The bump commit sets the version; any later change
  to the package contents (another `lib/` edit, `build.yaml`, a dependency range) is a change after it, and the check fails closed on the tagged commit,
  in `scripts/release.sh` and in the publish workflow. The remedy is one line: set the next version in the package's `pubspec.yaml` (for example
  `0.35.0` to `0.35.1`), add its CHANGELOG section, move the install snippets and the `probe_gen` range with it, and merge that before tagging.
- `publish-pub-dev.yml` runs the same check at the moment it would skip an already published version, and fails instead of skipping when the package contents changed.
- Publish order is annotation first (the gen job `needs` it). A `dart pub publish --dry-run` for `probe_gen` exits 0 before the new annotation version
  is on pub.dev, because the pubspec keeps the `dependency_overrides` path to `probe_annotation` (its one hint is about that override); the range is not
  loosened for it. Measured on the 0.10.0 contents (the version was then renumbered 0.35.0, see below): `probe_annotation` 0 warnings, `probe_gen` 0 warnings and 1 hint, both exit 0.
- **Users on `^0.9.9` must change the line.** `^0.9.9` allows 0.9.x only, so a project that has it does not get 0.35.0: both install lines in the
  pubspec of the project become `flutter_probe_annotation: ^0.35.0` and `flutter_probe_gen: ^0.35.0` (the package CHANGELOGs and READMEs say so).

### How the packages are published

**`flutter_probe_annotation` and `flutter_probe_gen` take the version of the CLI release in which they change, and the stable CLI tag publishes them.** The
owner decided this on 2026-12-08. A generator package has no number of its own: when a release changes one of them, its pubspec, its CHANGELOG section
and the `probe_gen` range on the annotation package carry the CLI version of that release (0.35.0 for the first one after 0.9.9; a 0.10.0 was prepared and
never published, and nothing refers to it as a release). The package that did not change in a release keeps its version, and the release guard
(`scripts/check-pub-version-bump.sh`) accepts that.

Why: `.github/workflows/publish-pub-dev.yml` runs on the CLI's tag (`v[0-9]+.[0-9]+.[0-9]+`) and has one job per package. What
[dart.dev/tools/pub/automated-publishing](https://dart.dev/tools/pub/automated-publishing) says (read on 2026-12-07): publishing from GitHub Actions is
accepted only for a workflow that a push of a git tag triggered, and the tag has to match the tag pattern configured for the package on its pub.dev Admin
tab, a string that contains `{{version}}` (the page's example is `v{{version}}` with the tag `v1.2.3` publishing 1.2.3); the page calls it important that
the `version` in `pubspec.yaml` is the number in the tag. A `v{{version}}` pattern therefore cannot publish 0.10.0 from the tag `v0.35.0`, while a package
whose version equals the CLI's can be published from that tag; 0.9.9 came out of the tag `v0.9.9` the same way. **What we did not read:** the pattern that
is set on the Admin tab of either package on pub.dev, so this page assumes `v{{version}}` and does not know it. It is to be confirmed there before the
first publish; until a publish has gone through on the tag, it is unproven.

Install snippets follow the split described under **Install snippets** below, for all three packages: the README of a package names the version it ships with,
and every other page names what pub.dev has until the new versions are published.

Greps that find what a bump misses (run them with the **previous** version `P`, and fix every hit that is not history or test data):

```bash
git grep -n "P" -- . ':!CHANGELOG.md' ':!probe_agent/CHANGELOG.md' ':!go.work.sum' ':!docs/research' ':!docs/prd' ':!docs/evidence'
git grep -n "flutter_probe_agent: *\^0" -- README.md website probe_agent/README.md docs/wiki
```

- **Install snippets.** The second grep lists every `flutter_probe_agent: ^0.x.y` snippet. For a 0.x package a caret constraint
  means "this minor only" (`^0.5.3` resolves to 0.5.x), so a stale snippet makes a new user fetch an agent far older than the CLI.
  Set them to the new minor only AFTER the agent is on pub.dev (check `https://pub.dev/api/packages/flutter_probe_agent`: its `latest.version`):
  a snippet ahead of pub.dev makes `flutter pub get` fail for every new user. That happened with 0.27.0: the release run failed, the agent was
  never published, and the pages said `^0.27.0` while pub.dev had 0.26.1. Until the publish succeeds the snippets keep the version that is on
  pub.dev. The install guide leads with `flutter pub add dev:flutter_probe_agent`, which always resolves to what pub.dev has. Historic blog
  posts are left alone.
  **The split:** the same rule holds for `flutter_probe_annotation` and `flutter_probe_gen` (the snippets name what pub.dev has, `^0.9.9` until their
  first publish after it), with one exception: **the README of a package names the version it ships with** (`probe_agent/README.md`,
  `probe_annotation/README.md`, `probe_gen/README.md`: `^X.Y.Z` of this release, for all three packages wherever they name them). pub.dev shows that file
  for that very version, and a developer who opens the 0.35.0 page must not read `^0.9.9` or `^0.34.0`. The cost is that the GitHub copy of those
  READMEs is ahead of pub.dev from the merge of the release PR until the publish of the tag, which is why the release PR merges only when the tag
  follows. Every other page (the root README, the wiki, the website) is served from the repository or the website and keeps what pub.dev has until the
  publish; each leads with the version-free command (`flutter pub add ...`), which is right before and after the publish. After pub.dev shows agent,
  annotation and gen at the new version, a follow-up PR moves those pages to `^X.Y.Z`. `scripts/docs_annotations_test.go` checks it: a package README
  must equal the pubspec version of the package it names (no allowance), and the other pages may also name the release before it in that package's
  CHANGELOG (for annotation and gen, 0.9.9).
- **CI recipe pins.** The GitHub Actions page, the Android tutorial, `actions/probe-test` (README, action input and examples) and `docs/ci-examples/*.yml` pin a CLI release (`releases/download/vX.Y.Z/`, `version: 'X.Y.Z'`, `probe_version`). `go test ./scripts/ -run TestCIRecipePins` fails when one is not the current minor of `VERSION` or is newer than it. Set them to the new release in the release PR; these are the recipes that are not yet verified on a hosted runner, so keep their "untested on a hosted runner" notice until a recorded run is linked.
- **Canary and tag examples** in `docs/ops/release-pipeline.md` and `.github/workflows/dogfood-gate.yml` use the current `X.Y.Z-next.N`; the
  install guide ("Try a canary build") uses the placeholder `vX.Y.Z-next.N`, so it needs no change.
- **Release assets.** After the release run, list the assets of the new release: the install guide promises a Studio archive per platform, the
  CLI and MCP binaries and the iOS driver. If one is missing, say so on the install guide ("Optional: Install Studio") until it is attached.
- **MCP tool count**: compare the count in the README, the MCP guide and `mcpb/template/manifest.json` with the server's `tools/list`
  (`printf` an initialize and a `tools/list` request into `probe-mcp`), and update the text when it changed.
- **Grammar**: if the parser changed, the EBNF page and `internal/parser/grammar_test.go` are updated in the same PR.
- **Surfaces**: README, `probe_agent/README.md`, the website pages the release touches, `llms.txt`, the MCP guide in `internal/mcp/server.go`, the VS Code
  README, snippets and completions, the wiki.
- **License verification key**: a client release that lets customers upload reports must embed the production public key. Add one
  `TrustedKey{KID: ..., PublicKey: ...}` line to `trustedKeys` in `internal/license/license.go`, then run `go test ./internal/license/`:
  `TestEmbeddedTrustedKeysAreWellFormed` checks its key id and key. The test passes on the empty list, so this rule is manual: do not
  cut the release for customer uploads while that list is empty, since a license key can then not be verified. Never embed a key from
  a test (`TestReleaseKeySetEmbedsNoTestKey`).

## After a stable tag: verify

- the release is "latest" and carries the CLI and MCP binaries for every platform, the Studio archives, the `.mcpb` extensions **and `probe-ios-driver.zip`** (`gh release view vX.Y.Z --json assets`);
- the stable Homebrew formula has the new version and its sha256 values equal the downloaded assets;
- pub.dev shows the new agent version;
- `probe version` prints the new version and `probe ios-driver install` downloads the driver.

## Rules

- A hotfix for a `prod-incident` may use a shorter dogfood run than the standard gate, never skip the fixture suite.
- A canary never moves a consuming app's version lockfile; only a green stable
  does.
- The length of the dogfood gate (about five minutes on the named devices, set by the owner on 2026-11-26) is a human decision: automation runs the gate but does not set or shorten it.

## Required repository settings

- Branch protection on `main`: required checks `CI`, `Review agent`; allow
  reviews from the `github-actions` app to satisfy the approval requirement;
  merge queue enabled.
- Secrets: `HOMEBREW_TAP_TOKEN` (exists) and the credential for the chosen
  review provider (below).
- Variable `DOGFOOD_RUNNER_READY=true` once a macOS self-hosted runner with the
  `dogfood-mac` label is registered.
- Labels: `dogfood/pending`, `dogfood/passed`, `dogfood/failed`,
  `prod-incident`.

## Disclosure guard

`.github/workflows/disclosure-guard.yml` checks every pull request, every merge-queue group and every push to `main`. For a pull request the scanner is the base branch's, over the range from the base tip to the pull request head. For a merge-queue group it is the queue base's, over the queued range; the queued commit is not checked out. For a push it is the pushed commit's, over the pushed range, and it runs after the change has landed, so it reports on what landed and cannot stop it. Each check reads the lines a change adds, text and binary files alike, the names of the files it adds or modifies (not deleted files), the commit messages, and the title and body of a pull request, against a maintainer-defined list of patterns kept in the repository secret `DISCLOSURE_DENYLIST`, one extended regex per line. The list is deliberately not in the repository. Where the scanner that runs supports `--tree`, the check also reads every file under `docs/evidence` at the range's last commit, so a matching file fails it even when the change does not touch that file. A match fails the check and is reported by rule number and position only: a changed file's number in the order of `git diff -z --name-only --diff-filter=d --no-renames`, a line number, or a tree file's number in byte order (the names of `git ls-tree -r -z --name-only`, sorted with `LC_ALL=C sort -u`). The matched text, the file path and the pattern are never printed. The scanner is `scripts/disclosure-scan.sh <repo> <git-range> <patterns-file> [--extra FILE]... [--tree PATH]...`; maintainers can run it locally with the same patterns file before opening a pull request. Pull requests from forks cannot see the secret and fail with instructions: a maintainer re-opens them from a branch in this repository. Add the check `Disclosure guard` to the required checks of the default branch once the secret is set.
