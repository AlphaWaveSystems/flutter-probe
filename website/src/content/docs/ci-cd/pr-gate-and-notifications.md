---
title: Pull request check, long runs and notifications
description: Recipes for a required check on a pull request, a long run that nobody waits for, and failure notifications by Slack, email or a GitHub issue, all from your own CI with no hosted service.
---

FlutterProbe has no hosted run service, so a pull request check, a long run and a failure message are all things your CI does around `probe test`. This page gives a working shape for each. Coming from Maestro Cloud: [Switching from Maestro Cloud](/comparisons/switching-from-maestro-cloud/) maps the rest.

**Status: not run green.** Both workflows below were written from the documentation of GitHub Actions and the FlutterProbe command line and are checked by a test that they parse, that the token cannot write the code or merge, and that no secret value is written in them. Neither has run on a hosted runner. Run each once on a throwaway pull request or with "Run workflow", with a test that fails on purpose, before you rely on it. The macOS jobs need the app build and simulator steps from [GitHub Actions](/ci-cd/github-actions/), left as placeholders. Where a recipe uses a flag or a report field, it is one the [CLI reference](/tools/cli-reference/) lists; the jq paths read the JSON report that `--format json` writes and have not been run against a real report from a failing run.

## A required check on a pull request

The job is the check. `probe test` exits non-zero when a test fails, the job goes red, and the pull request shows it. To block the merge, add the job's name to the required status checks in your repository settings (a branch protection rule or a ruleset). FlutterProbe does not set that for you.

What the workflow adds on top of a plain `probe test`:

| Item | How |
|---|---|
| Failures shown on the run | one `::error` annotation per failed test, from the JSON report with `jq` (no third-party action) |
| A summary | written to the run page (`$GITHUB_STEP_SUMMARY`) and posted as one comment on the pull request |
| The reports | the JSON file and the HTML report (`probe report`) uploaded as artifacts |
| A flaky test | `--retry-failed 1` re-runs a failed test once; the pass is reported with its attempt count |
| Fork pull requests | a fork gets a read-only token, so the comment step runs only for a branch of the same repository; the check itself still runs |

The token is `contents: read` and `pull-requests: write` for the comment. Each push adds a new comment; delete the comment step if you only want the summary on the run page.

**JUnit instead of JSON.** `--format` takes one value per run, so a run writes either JSON or JUnit. If you prefer a test-report action that reads JUnit, change the run step to `--format junit -o reports/results.xml` and publish it as shown under [JUnit Integration](/ci-cd/github-actions/#junit-integration); that action is third party and not checked by this project, and the annotation and summary steps here read JSON, so you would replace them. `--junit-attempts` and `--junit-artifacts` add the attempts and the screenshots to the file.

```yaml
# Example only. This file is not under .github/workflows on purpose, so it does not run in the FlutterProbe repository.
# Copy it to .github/workflows/ in your own app repository and replace the placeholders marked CHANGE ME.
#
# What it does: runs the FlutterProbe tests on every pull request. The job is the check: it fails when a test fails,
# and you make it a required check in the repository settings (Branch protection or a ruleset, "Require status checks").
# It then shows each failed test as an annotation on the run, writes a summary on the run page, uploads the JSON report
# and an HTML report as artifacts, and posts the summary as one comment on the pull request.
#
# What it never does: commit, push, approve or merge. The token has read access to the contents and can write
# pull request comments, nothing else.
#
# Status: not yet run green on a hosted runner. Run it once on a throwaway pull request before relying on it.
name: Probe tests (pull request check)

on:
  pull_request:

permissions:
  contents: read

jobs:
  probe:
    runs-on: macos-latest
    timeout-minutes: 45
    permissions:
      contents: read
      pull-requests: write
    steps:
      - uses: actions/checkout@v6
        with:
          persist-credentials: false

      # CHANGE ME: build the app with the agent and start a simulator, as in the GitHub Actions page of the docs.
      # CHANGE ME: pin the version you tested with and add the checksum check the docs describe.
      - name: Install the probe CLI
        run: |
          sudo curl --fail --silent --show-error --location -o /usr/local/bin/probe \
            https://github.com/AlphaWaveSystems/flutter-probe/releases/download/v0.35.0/probe-darwin-arm64
          sudo chmod +x /usr/local/bin/probe

      # continue-on-error lets the steps below report on a failed run; the last step makes the job red again.
      - name: Run the tests
        id: probe
        continue-on-error: true
        run: |
          mkdir -p reports
          probe test tests/ --device "$DEVICE_UDID" -y --retry-failed 1 --format json -o reports/results.json

      - name: Annotate the failed tests and write the summary
        if: always()
        run: |
          test -f reports/results.json || { echo "No report was written: the run stopped before it produced one." >> "$GITHUB_STEP_SUMMARY"; exit 0; }
          # One annotation per failed test. Commas and colons are removed from the title, newlines are escaped.
          jq -r '.results[] | select(.passed == false and (.skipped // false) == false)
            | "::error file=\(.file),title=\(.name | gsub("[,:]"; " "))::\((.error // "failed") | gsub("\r?\n"; "%0A"))"' reports/results.json
          jq -r '"### Probe tests: \(.passed) passed, \(.failed) failed, \(.skipped) skipped (of \(.total_tests))\n"
            + ([.results[] | select(.passed == false and (.skipped // false) == false)
                | "- **\(.name)** (`\(.file)`): \((.error // "failed") | split("\n")[0])"] | join("\n"))' \
            reports/results.json > reports/summary.md
          cat reports/summary.md >> "$GITHUB_STEP_SUMMARY"

      - name: Build the HTML report
        if: always()
        run: probe report --input reports/results.json -o reports/report.html || true

      - name: Keep the reports
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: probe-reports
          path: reports/
          if-no-files-found: ignore

      # A pull request from a fork gets a read-only token, so the comment is only posted for a branch of this repository.
      - name: Comment the summary on the pull request
        if: ${{ always() && github.event.pull_request.head.repo.full_name == github.repository && hashFiles('reports/summary.md') != '' }}
        env:
          GH_TOKEN: ${{ github.token }}
          PR_NUMBER: ${{ github.event.pull_request.number }}
        run: gh pr comment "$PR_NUMBER" --body-file reports/summary.md

      # The check on the pull request is this step's result.
      - name: Fail the job when the tests failed
        if: steps.probe.outcome == 'failure'
        run: exit 1
```

## A long run that nobody waits for

For a suite that takes an hour, do not hold a pull request for it. Two ways, both without a hosted service:

- **A scheduled or manual workflow in CI.** The second workflow below runs on `schedule` and `workflow_dispatch`, has its own `timeout-minutes`, keeps the reports as artifacts and tells you when it fails. Shard it with `--shard 1/3` in a matrix to shorten it ([Test Sharding](/ci-cd/github-actions/#test-sharding)).
- **A background run driven by an agent or a script, over MCP.** `start_tests` starts the same run in the background and returns a `job_id` at once; `test_status` shows the state, the elapsed time and the last lines of output; `test_result` returns the full output and the exit code when it has finished; `cancel_tests` stops it. Pass `format: "json"` to `start_tests` and then to `test_result` to get the structured result instead of terminal text. Poll `test_status` (the server does not send progress notifications). See the [MCP guide](/tools/mcp/) for the arguments. On a machine that has the devices, an agent can start the run, do other work and come back for the result.

From a plain shell, the same idea is `probe test tests/ --format json -o reports/results.json &` and a look at the file when the process has exited; the exit code is the outcome.

## Notifications when a run fails

FlutterProbe sends no notification itself. The workflow below does it in steps that run only when the tests failed, each independent of the others; keep the ones you want. Every address, password and webhook URL comes from a repository secret, and the names in the file (`..._SECRET_NAME`) are placeholders for your own.

| Channel | How | Needs |
|---|---|---|
| Slack | a POST of a JSON message to an incoming webhook with `curl` | a secret holding the webhook URL |
| Email | `curl` over SMTP with TLS to your own mail server, no third-party action | secrets for the SMTP URL, login, sender and recipient |
| GitHub issue | `gh issue create` with the run URL and the failed tests | `issues: write` on the job |
| Anything else | a webhook to the tool of your choice, the same `curl` step with its own URL and body | its own secret |

The text of the message is built from the JSON report: how many tests failed, the failed test names with the first line of each error, and the run URL. Treat that text as data; it contains strings from the app under test.

```yaml
# Example only. This file is not under .github/workflows on purpose, so it does not run in the FlutterProbe repository.
# Copy it to .github/workflows/ in your own app repository and replace the placeholders marked CHANGE ME.
#
# What it does: runs a long suite on a schedule or by hand, with nobody waiting for it, and tells you when it fails:
# a message to a Slack incoming webhook, an email through your own SMTP server, and a GitHub issue. Keep only the
# notification steps you want; each one is independent and each needs its secret.
#
# What it never does: commit, push, approve or merge. The token can write issues, nothing else.
#
# Status: not yet run green on a hosted runner. Run it once with "Run workflow" and a test that fails on purpose.
name: Nightly probe run with notifications

on:
  schedule:
    - cron: "0 5 * * *"
  workflow_dispatch:

permissions:
  contents: read

jobs:
  probe:
    runs-on: macos-latest
    timeout-minutes: 120
    permissions:
      contents: read
      issues: write
    steps:
      - uses: actions/checkout@v6
        with:
          persist-credentials: false

      # CHANGE ME: build the app with the agent and start a simulator, as in the GitHub Actions page of the docs.
      # CHANGE ME: pin the version you tested with and add the checksum check the docs describe.
      - name: Install the probe CLI
        run: |
          sudo curl --fail --silent --show-error --location -o /usr/local/bin/probe \
            https://github.com/AlphaWaveSystems/flutter-probe/releases/download/v0.35.0/probe-darwin-arm64
          sudo chmod +x /usr/local/bin/probe

      - name: Run the tests
        id: probe
        continue-on-error: true
        run: |
          mkdir -p reports
          probe test tests/ --device "$DEVICE_UDID" -y --format json -o reports/results.json

      - name: Keep the reports
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: probe-reports
          path: reports/
          if-no-files-found: ignore

      - name: Write the failure text
        if: steps.probe.outcome == 'failure'
        env:
          RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}
        run: |
          if [ -f reports/results.json ]; then
            jq -r --arg url "$RUN_URL" '"Probe run failed: \(.failed) of \(.total_tests) tests failed. Run: \($url)\n"
              + ([.results[] | select(.passed == false and (.skipped // false) == false) | "- \(.name): \((.error // "failed") | split("\n")[0])"] | join("\n"))' \
              reports/results.json > reports/failure.txt
          else
            echo "Probe run failed and wrote no report. Run: $RUN_URL" > reports/failure.txt
          fi

      # Slack: create an incoming webhook for a channel (Slack app, "Incoming Webhooks") and store its URL as a secret.
      - name: Tell Slack
        if: steps.probe.outcome == 'failure'
        env:
          # CHANGE ME: the name of the repository secret that holds the incoming webhook URL.
          SLACK_WEBHOOK_URL: ${{ secrets.SLACK_WEBHOOK_URL_SECRET_NAME }}
        run: |
          jq -n --rawfile text reports/failure.txt '{text: $text}' > "$RUNNER_TEMP/slack.json"
          curl --fail --silent --show-error -X POST -H 'Content-Type: application/json' \
            --data @"$RUNNER_TEMP/slack.json" "$SLACK_WEBHOOK_URL"

      # Email: any SMTP server that accepts a login over TLS. curl sends it; there is no third-party action.
      - name: Send an email
        if: steps.probe.outcome == 'failure'
        env:
          # CHANGE ME: secrets that hold the SMTP server (like smtps://smtp.example.com:465), the login, and the addresses.
          SMTP_URL: ${{ secrets.SMTP_URL_SECRET_NAME }}
          SMTP_USER: ${{ secrets.SMTP_USER_SECRET_NAME }}
          SMTP_PASSWORD: ${{ secrets.SMTP_PASSWORD_SECRET_NAME }}
          MAIL_FROM: ${{ secrets.MAIL_FROM_SECRET_NAME }}
          MAIL_TO: ${{ secrets.MAIL_TO_SECRET_NAME }}
        run: |
          {
            printf 'From: %s\nTo: %s\nSubject: Probe nightly run failed\n\n' "$MAIL_FROM" "$MAIL_TO"
            cat reports/failure.txt
          } > "$RUNNER_TEMP/mail.txt"
          curl --fail --silent --show-error --ssl-reqd --url "$SMTP_URL" \
            --user "$SMTP_USER:$SMTP_PASSWORD" \
            --mail-from "$MAIL_FROM" --mail-rcpt "$MAIL_TO" \
            --upload-file "$RUNNER_TEMP/mail.txt"

      # GitHub issue: one issue per failed run. Put your own label name in --label, or drop the flag.
      - name: Open an issue
        if: steps.probe.outcome == 'failure'
        env:
          GH_TOKEN: ${{ github.token }}
        run: |
          gh issue create --title "Nightly probe run failed ($(date -u +%Y-%m-%d))" --body-file reports/failure.txt

      # The run itself stays red.
      - name: Fail the job when the tests failed
        if: steps.probe.outcome == 'failure'
        run: exit 1
```

## What you can rely on

The shape and the command-line flags are checked against the CLI reference. The workflows, the `jq` filters, the Slack and SMTP calls and the issue step have not run on a hosted runner. A self-hosted runner with real devices is a separate setup and is untested.
