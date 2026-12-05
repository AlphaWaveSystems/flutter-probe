---
title: Contract testing in CI (Pact Broker, verifier, PactFlow)
description: How to take the Pact v3 files written by probe test --contracts-out through pact-broker publish, can-i-deploy, the provider verifier and the PactFlow bi-directional flow, with example workflows and the OpenAPI checks FlutterProbe runs itself.
---

`probe test --contracts-out pacts/` writes a [Pact](https://docs.pact.io/) v3 consumer contract from what the app really sent and received (see [Writing a Pact contract from a run](/tools/cli-reference/#writing-a-pact-contract-from-a-run)). The file is plain JSON, so everything after it is done by the Pact tools, not by FlutterProbe. This page shows the workflow around the file: publish it, let the backend team verify it, and ask the broker whether a version may be deployed.

**Status: NOT run end to end.** No Pact Broker, no PactFlow account and no provider verifier were available when this page was written, so none of the workflows below has been run. The commands and options were checked against the Pact documentation (docs.pact.io and the PactFlow guides) on 2026-12-04, and a test checks that the example files parse, use only options that exist in the FlutterProbe CLI and in the Pact documentation, write no secret and cannot push or merge. Run each one once on a throwaway pull request before you rely on it, and check the options against `--help` of the tool version you pin: the Pact tools change.

**What was checked with the official verifier (FP-243).** The Pact files that `--contracts-out` writes are verified in FlutterProbe's own CI with the official `pact_verifier_cli` (Pact Foundation, `pact-reference`, v1.5.1, downloaded as a pinned and checksummed release): a test builds a pact from a set of exchanges (objects, arrays, scalars, null, decimals, encoded paths and queries, JSON and form bodies, a 204, a 404, a second provider), starts a small local provider that answers with the real responses, and the verifier reads every file, replays every request and passes. The same test fails when the provider changes a type, drops a field, changes the status, an asserted value or the content type. That proves the files load and verify in the official tool against a stand-in provider. It does **not** prove the broker, `can-i-deploy` or PactFlow steps, or a verification against your own backend.

## Two ways to check an API, and which to use

| | Consumer-driven (Pact Broker) | Bi-directional (PactFlow) |
|---|---|---|
| Consumer side | the pact from `--contracts-out` | the same pact |
| Provider side | the official verifier replays each request against a running backend (staging) | the backend's OpenAPI file plus the result of the backend's own tests of that file |
| What is compared | the real response against the pact | the pact against the OpenAPI file, statically (the backend is not called) |
| Needs | a reachable staging backend with data the requests ask for | a PactFlow account and an OpenAPI file the backend keeps true |
| Broker | Pact Broker or PactFlow | PactFlow only |

Before either, FlutterProbe can check the OpenAPI file on its own, with no broker: `probe lint --contract` fails a mock the contract does not allow, `see response GET "/api/orders" matches contract` fails a real response the contract does not allow, and `see response "/api/orders" json "data.items" is array` checks a JSON type. They need `contracts.openapi` in `probe.yaml`; see [Backend responses and data](/advanced/backend-data/).

## What the exported file is, and its limits

- **One file per provider**, named `<consumer>-<provider>.json`. The consumer name is `project.name` (or `project.app`) of `probe.yaml`. The provider name is the host the app called, for example `api.example.com`. Use exactly these two names as the pacticipant names in every broker command.
- **The agent records `dart:io` traffic only.** A request made through a platform channel, a WebView or a native SDK is not in the file.
- **The agent keeps the last 300 exchanges** and **64 KiB of each body**. A longer body is written without a body and is not checked; an older exchange is gone.
- Only exchanges of tests that **passed** and were **not mocked** are written. Credentials are redacted; no `Authorization` header, cookie or API key reaches the file.
- A JSON member whose name holds a quote (`it's`) or is empty is **left out** of the example body (and counted in the run output): the official Pact path syntax has no escape for it, so a matching rule for it would make the file unreadable for the verifier.
- Response values are synthetic examples checked by type. A value is exact only where your test asserted it with `json "path" equals "..."`.
- There are **no provider states**. The verifier replays each request as it is against the real backend, so a path with an id needs that id on staging.

## Consumer side: publish and can-i-deploy

After `probe test ... --contracts-out pacts/`, the broker CLI publishes the files. The Pact CLI runs from the Pact project's `pactfoundation/pact-cli` container (published by the Pact Foundation, not by FlutterProbe) or as an installed `pact-broker` command; the broker address and credential come from `PACT_BROKER_BASE_URL` and `PACT_BROKER_TOKEN` (a bearer token, which PactFlow supports; a self-hosted broker uses `PACT_BROKER_USERNAME` and `PACT_BROKER_PASSWORD`).

```bash
probe test tests/ --device "$DEVICE_UDID" -y --contracts-out pacts/

pact-broker publish pacts \
  --consumer-app-version "$GIT_SHA" --branch "$BRANCH"

pact-broker can-i-deploy \
  --pacticipant my_app --version "$GIT_SHA" --to-environment staging

# after a successful deployment
pact-broker record-deployment \
  --pacticipant my_app --version "$GIT_SHA" --environment staging
```

- `publish` takes the files or directories, `--consumer-app-version` (use the git SHA), and `--branch`. Without a version the broker has nothing to attach the pact to.
- `can-i-deploy` exits 0 for "yes" and 1 for "no". `--retry-while-unknown TIMES` and `--retry-interval SECONDS` (default 10) make it wait while the provider's verification result is still unknown, which is the normal case right after a publish. `--dry-run` always exits 0, so you can add the step before you enforce it.
- `record-deployment` tells the broker which version is in an environment, so the next `can-i-deploy --to-environment` knows what it must be compatible with. Run it only after the real deployment. A missing deployment record is a common reason for a first `can-i-deploy` failure, according to SmartBear's tooling documentation.

## Provider side: the official verifier against staging

The backend team runs the verifier. It fetches the pacts of one provider from the broker, replays every request against a running backend and can publish the result:

```bash
pact verifier \
  --broker-url "$PACT_BROKER_BASE_URL" --token "$PACT_BROKER_TOKEN" \
  --provider-name api.example.com \
  --hostname staging.example.com --port 443 --transport https \
  --provider-version "$GIT_SHA" --provider-branch "$BRANCH" \
  --publish
```

`--broker-url` needs `--provider-name`; `--publish` needs `--broker-url` and `--provider-version`. Credentials the pact does not carry (the app's `Authorization` header is never written) are the verifier's job: give them through a request filter or a custom header option of the verifier you use. You can also verify a file without a broker with `--file pacts/my_app-api.example.com.json`, or `--dir pacts/`. `--filter-description` and `--filter-consumer` narrow the run. Then `can-i-deploy` for the provider, as above with the provider name.

## Bi-directional with PactFlow

The consumer side is unchanged: publish the pact with `pact-broker publish`. The provider does not run a verifier; it publishes its OpenAPI file and the report of its own tests of it:

```bash
pactflow publish-provider-contract api/openapi.yaml \
  --provider api.example.com --provider-app-version "$GIT_SHA" --branch "$BRANCH" \
  --content-type application/yaml \
  --verification-exit-code=0 \
  --verification-results results/report.txt \
  --verification-results-content-type text/plain \
  --verifier my-spec-tests
```

PactFlow checks that the pact uses only what the OpenAPI file allows, and `can-i-deploy` returns that result. Because the comparison is static, a provider with no spec tests proves nothing: the `--verification-exit-code` is only as true as the tests behind it. The page shows the provider-contract options as the PactFlow documentation gives them by example; read `pactflow publish-provider-contract --help` for the full list.

## The example workflows

The files live in the repository under `docs/ci-examples/`, outside `.github/workflows`, so they do not run there. Copy one to `.github/workflows/` of your own repository and replace each `CHANGE ME`. Each uses a read-only token, takes the broker credential from `${{ secrets.* }}` and has no step that commits, pushes, opens a pull request or merges.

### Consumer: publish and can-i-deploy (app repository)

```yaml
# Example only. This file is not under .github/workflows on purpose, so it does not run in the FlutterProbe repository.
# Copy it to .github/workflows/ in your own app repository and replace the placeholders marked CHANGE ME.
#
# What it does: runs the FlutterProbe tests, checks the mocks against your OpenAPI file, writes a Pact v3 consumer
# contract from the passing tests (probe test --contracts-out), publishes it to a Pact Broker (or PactFlow), asks the
# broker "can I deploy?" and, on main, records the deployment.
#
# What it never does: commit, push, open a pull request, approve or merge. The token has read-only access to the
# repository contents. The only thing it writes is to the broker, with a credential you keep in the repository's encrypted settings.
#
# Status: NOT run end to end. No broker, provider or hosted runner was available when it was written. The commands
# were checked against docs.pact.io on 2026-12-04. Run it once on a throwaway pull request before relying on it.
name: Publish the pact and check can-i-deploy

on:
  pull_request:
  push:
    branches: [main]

permissions:
  contents: read

env:
  # CHANGE ME: pin the image to a release you tested instead of latest.
  PACT_CLI_IMAGE: pactfoundation/pact-cli:latest
  # CHANGE ME: the consumer name is project.name (or project.app) of probe.yaml, the provider name is the host the app calls.
  CONSUMER: my_app

jobs:
  test:
    runs-on: macos-latest
    steps:
      - uses: actions/checkout@v6

      # CHANGE ME: build the app with the agent and start a simulator, as in the GitHub Actions page of the docs.
      # CHANGE ME: pin the version you tested with and add the checksum check the docs describe.
      - name: Install the probe CLI
        run: |
          sudo curl --fail --silent --show-error --location -o /usr/local/bin/probe \
            https://github.com/AlphaWaveSystems/flutter-probe/releases/download/v0.33.0/probe-darwin-arm64
          sudo chmod +x /usr/local/bin/probe

      # Fails a mock that the OpenAPI file in contracts.openapi of probe.yaml does not allow.
      - name: Check the mocks against the OpenAPI contract
        run: probe lint --contract tests/

      # Steps such as: see response GET "/api/orders" matches contract
      #                see response GET "/api/orders" json "data.items" is array
      # fail the test when the real response differs from the contract.
      - name: Run the tests and write the pact
        run: |
          probe test tests/ --device "$DEVICE_UDID" -y --contracts-out pacts/

      - name: Keep the pact files for the publish job
        uses: actions/upload-artifact@v4
        with:
          name: pacts
          path: pacts/
          if-no-files-found: error

  publish:
    needs: test
    # A pull request from a fork gets no secrets, so it does not publish.
    if: ${{ github.event_name == 'push' || github.event.pull_request.head.repo.full_name == github.repository }}
    runs-on: ubuntu-latest
    timeout-minutes: 15
    env:
      PACT_BROKER_BASE_URL: ${{ secrets.PACT_BROKER_BASE_URL }}
      # A bearer token (PactFlow). For a self-hosted broker with basic auth, set PACT_BROKER_USERNAME and
      # PACT_BROKER_PASSWORD from secrets instead.
      PACT_BROKER_TOKEN: ${{ secrets.PACT_BROKER_TOKEN }}
      VERSION: ${{ github.sha }}
      BRANCH: ${{ github.head_ref || github.ref_name }}
    steps:
      - uses: actions/download-artifact@v4
        with:
          name: pacts
          path: pacts

      - name: Publish the pact to the broker
        run: |
          docker run --rm -v "$PWD:/work" -w /work \
            -e PACT_BROKER_BASE_URL -e PACT_BROKER_TOKEN \
            "$PACT_CLI_IMAGE" pact-broker publish pacts \
            --consumer-app-version "$VERSION" --branch "$BRANCH"

      # Exit code 0 means yes, 1 means no. The retries wait for the provider's verification result to arrive.
      - name: Can I deploy to staging?
        run: |
          docker run --rm -e PACT_BROKER_BASE_URL -e PACT_BROKER_TOKEN \
            "$PACT_CLI_IMAGE" pact-broker can-i-deploy \
            --pacticipant "$CONSUMER" --version "$VERSION" --to-environment staging \
            --retry-while-unknown 12 --retry-interval 10

  record-deployment:
    needs: publish
    if: ${{ github.event_name == 'push' && github.ref == 'refs/heads/main' }}
    runs-on: ubuntu-latest
    timeout-minutes: 10
    env:
      PACT_BROKER_BASE_URL: ${{ secrets.PACT_BROKER_BASE_URL }}
      PACT_BROKER_TOKEN: ${{ secrets.PACT_BROKER_TOKEN }}
      VERSION: ${{ github.sha }}
    steps:
      # CHANGE ME: run this only after your real deployment to staging has succeeded; put your deploy step before it.
      - name: Record the deployment to staging
        run: |
          docker run --rm -e PACT_BROKER_BASE_URL -e PACT_BROKER_TOKEN \
            "$PACT_CLI_IMAGE" pact-broker record-deployment \
            --pacticipant "$CONSUMER" --version "$VERSION" --environment staging
```

### Provider: verify against staging (backend repository)

```yaml
# Example only. This file is not under .github/workflows on purpose, so it does not run in the FlutterProbe repository.
# Copy it to .github/workflows/ in the BACKEND repository (the provider) and replace the placeholders marked CHANGE ME.
#
# What it does: takes the pact files a FlutterProbe run wrote (probe test --contracts-out), fetched from the Pact
# Broker, replays each request against your STAGING backend with the official provider verifier, publishes the result
# to the broker and asks can-i-deploy for the provider.
#
# What it never does: commit, push, open a pull request, approve or merge. The token has read-only access to the
# repository contents.
#
# Status: NOT run end to end. No broker, provider or hosted runner was available when it was written. The verifier
# options were checked against docs.pact.io on 2026-12-04; the verifier install step is the least checked part.
# A pact written by FlutterProbe has no provider states, so every request is replayed as is against real data on
# staging: a path with an id needs that id to exist there.
name: Verify the consumer pacts against staging

on:
  workflow_dispatch:
  # CHANGE ME: also start this run from the broker with a webhook when a pact changes, or on a schedule.
  schedule:
    - cron: "0 5 * * *"

permissions:
  contents: read

env:
  # CHANGE ME: the provider name in the pact is the host the app called, for example api.example.com.
  PROVIDER: api.example.com
  PACT_CLI_IMAGE: pactfoundation/pact-cli:latest

jobs:
  verify:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    env:
      PACT_BROKER_BASE_URL: ${{ secrets.PACT_BROKER_BASE_URL }}
      PACT_BROKER_TOKEN: ${{ secrets.PACT_BROKER_TOKEN }}
      PROVIDER_VERSION: ${{ github.sha }}
      PROVIDER_BRANCH: ${{ github.ref_name }}
      STAGING_HOST: ${{ vars.STAGING_HOST }}
    steps:
      - uses: actions/checkout@v6
        with:
          persist-credentials: false

      # CHANGE ME: pin a release of the verifier. This is the unified Pact CLI installer from docs.pact.io; the
      # script is saved and read before it runs, and the place it installs the binary is for you to check.
      - name: Install the Pact verifier
        run: |
          curl --fail --silent --show-error --location -o install-pact.sh https://d.pactflow.io/pact/install.sh
          sh install-pact.sh
          # CHANGE ME: put the directory the script installed into on the PATH (this path is a guess).
          echo "$HOME/.pact/bin" >> "$GITHUB_PATH"

      # -b fetches every pact for the provider from the broker (it needs -n), --publish sends the result back and
      # needs --provider-version. --transport https and port 443 target a TLS staging host.
      - name: Verify the pacts against staging
        run: |
          pact verifier \
            --broker-url "$PACT_BROKER_BASE_URL" --token "$PACT_BROKER_TOKEN" \
            --provider-name "$PROVIDER" \
            --hostname "$STAGING_HOST" --port 443 --transport https \
            --provider-version "$PROVIDER_VERSION" --provider-branch "$PROVIDER_BRANCH" \
            --publish

      - name: Can the provider be deployed to staging?
        run: |
          docker run --rm -e PACT_BROKER_BASE_URL -e PACT_BROKER_TOKEN \
            "$PACT_CLI_IMAGE" pact-broker can-i-deploy \
            --pacticipant "$PROVIDER" --version "$PROVIDER_VERSION" --to-environment staging \
            --retry-while-unknown 6 --retry-interval 10
```

### Bi-directional: publish the OpenAPI file (backend repository)

```yaml
# Example only. This file is not under .github/workflows on purpose, so it does not run in the FlutterProbe repository.
# Copy it to .github/workflows/ in the BACKEND repository (the provider) and replace the placeholders marked CHANGE ME.
#
# What it does: the bi-directional flow of PactFlow. The consumer side is the pact that FlutterProbe wrote and the
# app's pipeline published (see contract-consumer-pact-broker.yml). The provider side is its OpenAPI file, published
# here together with the result of the backend's own tests of that file. PactFlow then compares the two statically;
# the backend is not called and no verifier runs. can-i-deploy asks for the outcome.
#
# What it never does: commit, push, open a pull request, approve or merge. The token has read-only access to the
# repository contents.
#
# Status: NOT run end to end. No PactFlow account, broker or hosted runner was available when it was written. The
# commands were checked against the PactFlow and Pact documentation on 2026-12-04, which shows the provider-contract
# options by example only: run `pactflow publish-provider-contract --help` in the image you pin.
name: Publish the OpenAPI file to PactFlow (bi-directional)

on:
  pull_request:
  push:
    branches: [main]

permissions:
  contents: read

env:
  PROVIDER: api.example.com  # CHANGE ME: the provider name the pact uses (the host the app calls)
  PACT_CLI_IMAGE: pactfoundation/pact-cli:latest  # CHANGE ME: pin a release

jobs:
  provider-contract:
    # A pull request from a fork gets no secrets, so it does not publish.
    if: ${{ github.event_name == 'push' || github.event.pull_request.head.repo.full_name == github.repository }}
    runs-on: ubuntu-latest
    timeout-minutes: 15
    env:
      PACT_BROKER_BASE_URL: ${{ secrets.PACT_BROKER_BASE_URL }}
      PACT_BROKER_TOKEN: ${{ secrets.PACT_BROKER_TOKEN }}
      VERSION: ${{ github.sha }}
      BRANCH: ${{ github.head_ref || github.ref_name }}
    steps:
      - uses: actions/checkout@v6
        with:
          persist-credentials: false

      # CHANGE ME: run the backend's own tests of the OpenAPI file (a spec test tool, not FlutterProbe) and write
      # their report to results/report.txt. The exit code of that run belongs in --verification-exit-code below.
      - name: Run the provider's own tests of the OpenAPI file
        run: |
          mkdir -p results
          echo "CHANGE ME: your spec test command" | tee results/report.txt

      - name: Publish the OpenAPI file and the self-verification result
        run: |
          docker run --rm -v "$PWD:/work" -w /work \
            -e PACT_BROKER_BASE_URL -e PACT_BROKER_TOKEN \
            "$PACT_CLI_IMAGE" pactflow publish-provider-contract api/openapi.yaml \
            --provider "$PROVIDER" --provider-app-version "$VERSION" --branch "$BRANCH" \
            --content-type application/yaml \
            --verification-exit-code=0 \
            --verification-results results/report.txt \
            --verification-results-content-type text/plain \
            --verifier my-spec-tests

      - name: Can the provider be deployed to staging?
        run: |
          docker run --rm -e PACT_BROKER_BASE_URL -e PACT_BROKER_TOKEN \
            "$PACT_CLI_IMAGE" pact-broker can-i-deploy \
            --pacticipant "$PROVIDER" --version "$VERSION" --to-environment staging \
            --retry-while-unknown 6 --retry-interval 10
```

## Things to know

- **The names must match.** The consumer name in the pact, the `--pacticipant` of the broker commands and the provider name of the verifier are compared as strings. A pact for `api.example.com` is verified by a provider called `api.example.com`.
- **Treat the pact as data from your own tests.** It holds paths and shapes your app used, not secrets, but read a first file before you publish it to a broker that others can read.
- **A pact that a run did not write is not checked.** If every test failed, no file is written and the publish step fails (`if-no-files-found: error`).
- **What was checked here.** `scripts/docs_contract_ci_test.go` checks that each workflow parses, that this page shows the same text, that the token cannot write contents, that no step commits, pushes or merges, that no secret value is written, and that every FlutterProbe and Pact option used exists. It does not run the workflows.

See also [GitHub Actions](/ci-cd/github-actions/), [Agent fixes a failing test in CI](/ci-cd/agent-fixes-failing-test/) and [Writing a Pact contract from a run](/tools/cli-reference/#writing-a-pact-contract-from-a-run).
