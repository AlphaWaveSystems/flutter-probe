# Studio WiFi pairing: plan

Status: built. The agent half is `ProbeAgent.startPairing()` with `POST /probe/pair`, Studio's half is the pairing field in the WiFi overlay, and `ProbePairingOverlay` shows the code in any app. This note is the plan they were built from; where the build differs, the code and the docs of those changes win. Decisions taken: an 8-digit code, no Bonjour flag, pair again after an app restart, Studio only (no CLI). Goal: connecting Studio to a phone over WiFi needs no copying of a token from a console. The phone
shows a short code, the person types it into Studio once, and Studio keeps what it needs for the next time.

## Facts this plan rests on

- The agent makes a new random token every time it starts, prints it as `PROBE_TOKEN=` and writes it to a file in the app's cache. It is
  not announced over Bonjour, because anyone on the network could read an announcement. (`probe_agent/lib/src/server.dart`)
- Every request except `GET /probe/status` must carry the token, in the URL (`?token=`) or in the `x-probe-token` header. On a plain
  `ws://` or `http://` connection that token is already visible to anyone who can watch the network. Pairing does not make that worse;
  it also does not make it better.
- The agent can persist a token (`set_next_token`, called by the CLI after an authenticated connection) so the next start uses it.
- Studio already keeps a WiFi token per device in the platform keychain, after a connection with it succeeded, and connects with it
  without the window ever seeing it. (`studio/wifi_token.go`) The missing part is getting the token the first time, and again after the
  app restarts with a new one.
- The agent has no user interface of its own, and a production build refuses to start it. Anything the phone must show is drawn by the
  app, in a debug or profile build.

## What a person sees

1. In the app (a debug or profile build with `PROBE_WIFI=true`), a "Pair with Studio" button shows a code such as `4821 7305` for 60 seconds.
2. In Studio's WiFi overlay the phone is listed. Selecting it shows a **Pairing code** field next to the token field.
3. The person types the code and presses Pair. Studio connects, and saves the token in the keychain as it does today.

The token field stays: it is still the way to connect without the app's cooperation, and the only way to an app that has not added the
button.

## Design

### Agent

- A new API in the agent, called by the app, opens a pairing session and returns the code and its expiry for the app to draw. Nothing in
  the agent draws it.
- While a session is open, `POST /probe/pair` with the code returns the token. It needs no token, because it is how a token is obtained.
  Outside a session, the endpoint answers exactly as for any unknown path, so a scanner cannot tell that pairing exists.
- A session ends on the first correct code, on expiry (60 seconds), after 5 wrong codes, or when the app closes it. Opening a new one makes a
  new code. The code is compared in constant time. After 5 wrong tries the session is closed for good, so the chance of guessing an
  8-digit code in one session is 5 in 100 million.
- The endpoint exists only when the agent listens on the network (`PROBE_WIFI=true`), so a localhost-only agent has none, and a release
  build still refuses to start the agent at all.
- `GET /probe/status` gains `"pairing": true` while a session is open (no secret in it), so Studio can show the code field only then.
- Open decision: also announce `pair=1` in the Bonjour TXT record, so the overlay can show it in the list before connecting.

### Studio

- A new Go method makes the request, reads the token and connects, so the window never receives the token (the same rule as the saved
  token). A wrong code, an expired session and a closed one all show the same sentence: "The phone did not accept the code. Open the
  pairing screen again on the phone." The code is not written to logs, and neither is the token.
- On success Studio saves the token in the keychain with the existing method, so the second connection is one click.
- Studio asks only addresses it already allows for a manual connection: this machine and the local network.

### Surviving a restart (open decision)

The token changes when the app restarts, so a saved token goes stale. Two options:

- **A. Pair again.** Simple, and a restart in the middle of a test day costs a code each time.
- **B. Keep the paired token on the phone.** After pairing, Studio asks the agent to persist that token (`set_next_token`), so the same token
  comes back after a restart. The token then lives in the app's storage until someone removes it. It already sits in the cache directory
  today, so the exposure does not grow much, but it is a new lifetime for a secret and needs its own sentence in the docs.

I recommend A for the first release and B after one round of use.

## Security notes

- An attacker on the same network can try codes only while a session is open, which only a person at the phone opens, and gets 5 tries
  per session.
- An attacker who can watch the network sees the code's request and the token's response in clear text, as they can see the token today.
  A code long enough to stop guessing does not stop that. The step up is a key exchange that never sends the token in the clear, which needs a
  vetted library or a careful implementation of a password-based exchange, and a security review. Out of scope for the first version
  and recorded as the next one.
- The code is not a stored secret: it exists for 60 seconds, in the app's memory.

## Slices, each its own pull request

1. **Agent.** The session API, `POST /probe/pair`, the `pairing` flag in the status, unit tests (right code, wrong code, the fifth wrong code
   closes the session, expiry, one use, the endpoint absent outside a session and in localhost mode), CHANGELOG and the agent's README.
2. **Studio.** The Go method with a fake agent in tests, the overlay field and its states, the e2e test, the Studio docs.
3. **The fixture and the guide.** A "Pair with Studio" button in the Flutter fixture as the reference for apps, the iOS guide's WiFi section,
   and a run on the physical iPhone, named, with Studio doing the whole flow.

Each slice carries mutants that show every new test can fail, the repository's pre-push checks, and a disclosure scan.

## Open decisions for the owner

- Code shape: 8 digits (what is written above) or 6 digits with a lower guessing bound.
- Whether the Bonjour TXT record announces that pairing is open.
- Restart behaviour: A or B above.
- Whether the CLI gets the same flow (`probe pair`) in the first version. Studio and the CLI then share one protocol.
