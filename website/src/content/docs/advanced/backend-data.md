---
title: Testing against backend data
description: React to what your backend or BFF returns - wait for responses, assert on status and JSON, branch on server data, count requests and mock slow, failing or different answers.
---

Some behaviour depends on data the screen never shows: a plan flag, an order status, a feature toggle your BFF sends. FlutterProbe
records the app's HTTP traffic so a test can read it, and can answer chosen requests itself.

## What is recorded

The agent installs an `HttpOverrides` wrapper when `ProbeAgent.start()` runs, so every `dart:io` `HttpClient` created afterwards is
recorded: the `http` package, dio's default adapter and most Dart clients. Not recorded: WebViews, `dart:html`, and native SDK
calls (a native analytics or payment SDK). Start the agent before the app creates its HTTP clients (the usual `main` does).

Each exchange keeps the method, URL, status, duration, headers (`Authorization`, `Cookie`, `Set-Cookie`, `x-api-key`, `x-goog-api-key`, `x-auth-token` and similar are
replaced by `<redacted>`; so are the values of `?key=`, `?access_token=`, `?token=` and similar query parameters in the URL) and up to 64 KB of request and response body. The last 300 exchanges are kept. Capture exists in debug and
profile builds only, bodies are kept as they are (a token inside a JSON body is not masked: it stays in memory on the device and in reports only if a test stores it), and `--dart-define=PROBE_HTTP_CAPTURE=false` turns it off. The log starts empty in every test.

## Naming a request

A reference is an optional method and a path:

```
GET "/api/orders"        # exactly this path
"/api/orders/*"          # * matches any run of characters; the whole path must match
"https://api.example.com/v2/me"   # a full URL when the text contains ://
```

`"/api/orders"` does **not** match `/api/orders/42` (use `"/api/orders/*"`). The query string is ignored unless the pattern has a `?`.

## Waiting for and reading responses

```
tap "Refresh"
wait for response GET "/api/orders" status 200      # waits for a new matching response
see response "/api/orders" json "data.count" equals "3"
see response "/api/me" contains "premium"
see response "/api/me" json "data.plan" exists
store response "/api/me" json "data.plan" as plan  # then use <plan> in later steps
```

- `wait for response` takes each exchange once: two waits for the same endpoint need two responses, and a response that arrived
  before the wait started still counts (so `tap` then `wait for response` is safe even when the answer is instant). The step timeout applies.
- `see response`, `store response` and `if response` look at the **newest** matching response and do not wait. With
  `--implicit-wait` a missing response is retried for that long.
- JSON paths are dotted with `[n]` indexes: `data.plan`, `items[0].id`, `items.0.id`. `equals` compares the value as text
  (`42`, `true`, `null`; strings without quotes).
  `json "path" is number|string|boolean|array|object|null` checks the JSON type instead of the value, and `is not <type>` negates it
  (`is not null`); a path that does not exist fails both forms.

## Branching on server data

```
if response "/api/me" json "data.plan" equals "pro"
  see "Premium"
otherwise
  see "Upgrade"
```

Check the shape of a value without pinning it: `see response "/api/me" json "data.items" is array`, `json "data.total" is number` or
`json "data.plan" is not null` (types: number, string, boolean, array, object, null). A path that does not exist fails these checks.

The condition is false when no such response was recorded (it does not wait).

## Counting requests

```
see exactly 1 request GET "/api/me"
see no requests "/api/analytics/*"
clear recorded requests
```

When a count, a wait or a `see response` fails, the message lists the last requests the app made, so a wrong path or a call that
never happened is obvious.

## Mocking

```
when the app calls GET "/api/orders"
  respond with 200 and body "[]" after 3 seconds       # a slow, empty list
when the app calls POST "/api/pay"
  respond with 503 and body "{ \"error\": \"down\" }"
when the app calls PATCH "/api/profile"
  respond with network failure                          # the connection is dropped
```

Mocks are real: the app's client gets the status, headers and body (or a socket error) as if the server sent them, and the log
shows the URL the app asked for. They apply to matching requests from then on, last for the test, and are re-applied when the app
is restarted by `restart the app`. Register them before the step that triggers the request. Use `before each test` for mocks every
test needs.

A mock can drift from the real API without any check noticing. Name your OpenAPI file in `contracts.openapi` of `probe.yaml` and run `probe lint --contract`: it fails a mock whose status, content type or JSON body the contract does not allow. See [Checking mocks against an OpenAPI contract](/tools/cli-reference/#checking-mocks-against-an-openapi-contract).

The same contract also checks what the app really sent and received: `see response GET "/api/orders" matches contract` takes the newest recorded exchange for that url and fails when its status, content type or JSON body is not what the OpenAPI operation allows. It fails as "not checked", and never passes, when it cannot decide: no `contracts.openapi`, a url the contract does not declare, a request that failed with no response, or a body the agent recorded only in part (it keeps the first 64 KiB; the status and the content type are still checked).

## Reading and checking the traffic from an AI agent

The MCP server has the same checks as tools (all JSON, redacted, bounded): `http_log` reads the app's recorded exchanges from a held session or a `--record` folder, `contract_check` checks them against the OpenAPI contract with the checker of `see response ... matches contract`, and `contract_export` writes the Pact file of `--contracts-out`. See [the MCP page](/tools/mcp/).

## Writing a Pact contract from a run

`probe test --contracts-out pacts/` writes a Pact v3 consumer contract per backend host from the real, non-mocked exchanges of the tests that passed, so the backend team can verify its API against what the app relies on. Credentials are redacted and response values are synthetic examples checked by type; a value is exact only where your test asserted it with `json "path" equals "..."`. See [Writing a Pact contract from a run](/tools/cli-reference/#writing-a-pact-contract-from-a-run) and, for the broker, verifier and `can-i-deploy` steps, [Contract testing in CI](/ci-cd/contract-testing/).

## Putting it together

```
test "slow orders show a spinner, then an empty state"
  when the app calls GET "/api/orders"
    respond with 200 and body "[]" after 3 seconds
  open the app
  tap "Orders"
  see "Loading"
  wait for response GET "/api/orders" status 200
  see "No orders yet"
  see exactly 1 request GET "/api/orders"
```

Statements are specified in the [grammar](/probescript/grammar/#backend-responses). Because reading the recorded traffic needs agent
0.22+, upgrade `flutter_probe_agent` together with the CLI.
