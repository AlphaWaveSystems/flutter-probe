# ProbeScript cheat sheet

Generated from website/src/content/docs/probescript/grammar.md by internal/mcp/cheatsheet.go. Do not edit by hand.
A file holds `test "name"` blocks (and recipes, hooks, composite tests); steps are indented two spaces under it, one per line. Strings are double-quoted. Words are case-insensitive. `#` starts a comment.

### Reserved words

test, recipe, use, before, after, on, open, tap, type, see, assert, wait, swipe, scroll, clear, close, drag, pinch, rotate, toggle, shake, press, if, otherwise, else, repeat, retry, times, optional, for, each, when, respond, the, a, an, in, into, at, of, to, from, is, are, that, this, it, with, as, and, until, appears, disappears, enabled, disabled, checked, contains, exactly, button, field, app, page, network, idle, load, seconds, second, dart, run, get, post, put, delete, body, examples, matching, between, take, compare, screenshot, called, dump, widget, tree, save, device, logs, pause, log, back, home, failure, restart, allow, deny, grant, revoke, permission, permissions, all, kill, copy, paste, call, below, above, left, right, focused, link, animations, animation, store, composite, sync, biometric, enroll, deliver, signal, read, travel, over, verify, set, location, language, clipboard, don't see, dont see, go back, press enter, long press, double tap, before all tests, after all tests, before all, after all, before each test, after each test, before each, after each, on failure, with examples, clear app data, grant all permissions, revoke all permissions, unset all permissions, unset permission, allow permission, deny permission, set location, set language, set appearance, set airplane mode, set dark mode, set orientation, set font scale, toggle appearance, toggle airplane mode, start recording, stop recording, verify external browser, add media

### Imports

```probe
use "recipes/auth.probe"

test "file imports a recipe file"
  open the app
  see "Welcome"
```

### Recipes

```probe
recipe "sign in as" (email, password)
  type "<email>" into "Email"
  type "<password>" into "Password"
  tap "Continue"
  see "Dashboard"

test "calls a recipe with parameters"
  sign in as "user@test.com" with "secret123"
```

```probe
recipe "dismiss onboarding"
  if "Skip" appears
    tap "Skip"
  wait for the page to load

test "calls a recipe without parameters"
  dismiss onboarding
  see "Home"
```

### Tests, tags and data tables

```probe
test "test with a name only"
  open the app
```

```probe
test "tags on the header line" @smoke @critical
  open the app
  see "Home"
```

```probe
test "tags on the first body line"
  @regression @ui
  open the app
  see "Home"
```

```probe
test "login validation"
  type "<email>" into "Email"
  type "<password>" into "Password"
  tap "Continue"
  see "<expected>"

with examples:
  email             password    expected
  "user@test.com"   "pass123"   "Dashboard"
  ""                "pass123"   "Email is required"
```

```probe
test "login with CSV data"
  type "<email>" into "Email"
  tap "Sign In"
  see "<expected>"

with examples from "fixtures/users.csv"
```

### Hooks

```probe
before all tests
  open the app
  tap "Accept Terms"

before each test
  see "Home"

after each test
  take screenshot "after_test"

after all tests
  log "suite done"

on failure
  take screenshot "failure_state"
  save logs
  dump tree

test "hooks wrap this test"
  tap "Settings"
  see "Account"
```

```probe
before all
  open the app

after all
  log "done"

test "short suite hooks"
  see "Home"
```

### Composite (multi-device) tests

```probe
composite test "alice messages bob" @smoke
  devices:
    A: iPhone 15 Simulator
    B: Pixel 9 Emulator
  A:
    open the app
    tap "Sign in as Alice"
  B:
    open the app
    tap "Sign in as Bob"
  sync "both signed in"
  A:
    tap "New message"
    type "hello bob" into "Message"
    tap "Send"
  B:
    wait until "hello bob" appears
```

### Selectors

```probe
test "selector forms"
  tap "Login"
  tap #login_button
  tap ElevatedButton
  tap 2nd "Add"
  tap 1st #card
  tap 3rd item
  tap "Edit" in "Settings"
  tap "Submit" below "Email"
  tap "Submit" above "Footer"
  tap "Cancel" left of "Submit"
  tap "Help" right of "Submit"
  tap exact "Item 1"
  tap regex "Item \\d+"
  tap 2nd regex "Order #\\d+"
  tap "Save" enabled
  tap #agree checked
  tap "Home" selected
  tap 2nd "Item" enabled
  tap "Buy" in #card_a enabled
  type "x" into "Email" focused
  clear #name filled
  tap "Save" in #save
  tap "Buy" in #card_a
  tap #buy_b in #card_b
  tap "Buy" below #header
  tap #footer above "Done"
  tap #card_a containing "Alpha"
  see "Row" containing #badge
  tap "Buy" in #row in #list
  tap #card containing "A" and "B"
  tap #card_${N}
```

### Tap and gestures

```probe
test "tap family"
  tap "Submit"
  tap "Rate this app" optional
  tap "Aceptar" if visible
  tap "Cerrar" if visible optional
  tap native "Choose from Gallery"
  long press "Item"
  long press #row if visible
  double tap "Image" optional
  clear "Search"
  clear #email if visible
  clear 2nd "Field"
  toggle "Dark Mode"
  toggle #unit_toggle
  drag "Item A" to "Item B"
  drag #source to #target
```

```probe
test "swipe and scroll"
  swipe left
  swipe up on "Card"
  swipe down
  swipe right on #pager
  swipe down over 30 percent
  scroll down
  scroll
  scroll up on "ListView"
  scroll down until "Rate this app" appears
  scroll until #share_button is visible
  scroll down on "Feed" until "Footer" appears
```

### Typing

```probe
test "typing"
  type "hello@world.com" into "Email"
  type "secret123" into the "Password" field
  type "42" into #age
  type "x" into "Field" if visible
  type "x" into "Field" optional
  type "no target"
  type native "wifi" into "Search settings"
```

### Assertions

```probe
test "assertions"
  see "Dashboard"
  see the "Submit" button
  see "Submit" is enabled
  see "Submit" is disabled
  see "Terms" is checked
  see "Email" is focused
  see "Home" is selected
  see appearance dark
  see #password_field is filled
  see #password_field is empty
  see "Price" contains "$9.99"
  see "Email" matching ".*@.*"
  see "Price" contains "$" matching "[0-9]+"
  see "0 ml" matching "^0 ml$"
  see exact "0 ml"
  see regex "Item \\d+"
  see exactly 3 regex "Item \\d+"
  see exactly 3 "Item"
  see any of "Create Your Account", "Confirm Your Details"
  don't see any of "Error", "Failed"
  see exactly 2 2nd "Row"
  see #welcome_banner
  see 2nd "Item"
  see "Price" in "Product Card"
  see "Submit" below "Email"
  see "Maybe there" optional
```

```probe
test "negative assertions"
  don't see "Error"
  dont see #spinner
  don't see exactly 3 "Item"
  don't see "Promo" optional
  see native "IMG_0001.jpg"
  don't see native "Error"
```

### WebView steps

```probe
test "webview steps"
  tap "Contact support" in webview
  tap css:"#submit" in webview
  tap "Pay" in webview "checkout"
  type "hello" into css:"#message" in webview
  type "42" into "Quantity" in webview "order form"
  see "Getting Started" in webview
  don't see css:".error" in webview
  wait until "Message sent" appears in webview
  wait until css:"#result" appears in webview "help"
  store text of css:"#total" in webview as total
  store text of css:"#total" in webview "checkout" as "order total"
```

### AI-assisted steps

```probe
test "ai steps"
  see "the checkout total looks correct" with ai
  see "the banner is readable" with ai optional
  assert no visual defects with ai
  assert no defects with ai
  read "the 6-digit OTP code" with ai into otp
  type "<otp>" into "Code"
```

### Waits

```probe
test "waits"
  wait 5 seconds
  wait 1 second
  wait 1.5 seconds
  wait 2
  wait until "Dashboard" appears
  wait until "0 ml" appears matching "^0 ml$"
  wait until "Loading" disappears
  wait until Dashboard
  wait until #spinner disappears
  wait until #home_title appears
  wait #toast disappears
  wait until any of "Got it", "Login", "Home" appears
  wait until any of "A" or "B" or "C"
  wait for idle
  wait until idle
  wait for animations to end
  wait for network idle
  wait until network
  wait for the page to load
  wait for the app to be idle
```

### System dialogs

```probe
test "system dialogs"
  tap "Allow" in system dialog
  tap "OK" in system dialog "Apple Account"
  type "$PROBE_SANDBOX_PASSWORD" into system field "Password"
  see system dialog "Sign in to Apple Account"
  don't see system dialog "Notifications"
  wait for system dialog "Notifications" appears
  wait for system dialog "Notifications" disappears
  dismiss system dialog
  sign in sandbox tester
  tap "Allow" in system dialog optional
```

### App lifecycle, device actions and utilities

```probe
test "app lifecycle"
  open the app
  open app
  restart the app
  restart
  kill the app
  kill
  kill the app "com.example.other"
  clear app data
  clear app data "com.example.other"
  clear keychain
  open the app with "-ui_test" "key=value"
  open the app "com.example.other"
  close the app
  close keyboard
  close "Dialog"
  close
  go back
  press enter
  shake
  pause
  log "checkpoint reached"
  log
  rotate landscape
  rotate portrait
  rotate
  press home
  background the app for 3 seconds
```

```probe
test "deep links and browser"
  open link "https://example.com"
  verify external browser opened
  open link "myapp://profile/42" in the app
  open link "myapp://profile/43" into the app
  open link "myapp://profile/44" in app
```

```probe
test "permissions"
  allow permission "notifications"
  deny permission "camera"
  allow "microphone"
  grant all permissions
  revoke all permissions
  unset permission "camera"
  unset all permissions
  allow permission "location always"
  allow permission "android.permission.CAMERA"
```

```probe
test "clipboard"
  copy "user@example.com" to clipboard
  paste from clipboard
  type "<clipboard>" into "Email"
```

```probe
test "copy a generated id and type it elsewhere"
  copy text of #orderId to clipboard
  tap on #search_field
  erase 5 characters
  type "<clipboard>"
```

```probe
test "location and media"
  set location 37.7749, -122.4194
  set language "de"
  tap l10n "saveButton"
  set location -33.8688, 151.2093
  add media "fixtures/photo.jpg"
```

```probe
test "device state and screen recording"
  start recording "dark-offline"
  toggle appearance
  toggle airplane mode
  see "You are offline"
  toggle airplane mode
  toggle appearance
  stop recording
```

```probe
test "dark mode, orientation and font scale"
  set dark mode on
  see dark mode
  set dark mode to off
  see light mode
  set orientation landscape
  set orientation to "reverse-portrait"
  set font scale 1.3
  set font scale "2.0"
  set font scale accessibility-large
```

### Screenshots, diagnostics and variables

```probe
test "screenshots and diagnostics"
  take screenshot "checkout_page"
  take screenshot called "named"
  take screenshot
  compare screenshot "baseline"
  compare screenshot "price_tag" of "Price Label"
  compare screenshot called "hero"
  take screenshot "price_crop" of "Price Label"
  compare screenshot "hero" against "baselines/hero.png"
  compare screenshot "hero" within 95 percent
  compare screenshot "price_tag" of "Price Label" against "baselines/price.png" within 99 percent
  dump tree
  dump the widget tree
  save logs
  save device logs
```

```probe
test "variables and signals"
  store "Alice" as username
  type "<username>" into "Name"
  deliver signal "payment_ready"
  deliver signal "payment_ready" "true"
```

### Biometrics

```probe
test "biometrics"
  enroll biometric
  biometric match
  biometric no match
```

### HTTP calls

```probe
test "http calls"
  call GET "https://api.example.com/health"
  call POST "https://api.example.com/seed" with body "{\"env\":\"test\"}"
  call PUT "https://api.example.com/users/1" with body "{\"name\":\"updated\"}"
  call PATCH "https://api.example.com/users/1" with header "Authorization: Bearer <token>" and body "{\"name\":\"new\"}"
  call DELETE "https://api.example.com/sessions"
  call POST "https://api.example.com/login" with body "{\"user\":\"a\"}" and store json "data.token" as token
  call POST "https://api.example.com/avatar" with header "X-Token: <token>" and field "caption" "me" and file "avatar" "fixtures/me.png"
  see "<response.status>"
```

### Conditionals

```probe
test "conditionals"
  if "Accept Cookies" appears
    tap "Accept Cookies"
  if "Welcome Back" appears
    tap "Continue"
  otherwise
    tap "Sign In"
  if platform is ios
    tap "Allow"
  otherwise
    tap "While using the app"
  store text of #count as n
  if "<n>" equals "3"
    tap "Done"
  if #promo_banner appears
    tap "Close"
  else
    log "no promo"
  if "Outer" appears
    if "Inner" appears
      tap "Inner"
```

### Loops and retries

```probe
test "loops and retries"
  repeat 3 times
    swipe left
    wait 1 second
  repeat 2
    tap "Next"
  retry 3 times
    tap "Submit"
    see "Success"
  retry
    tap "Refresh"
  repeat while "Load more" appears up to 5 times
    tap "Load more"
  repeat until "Done" appears
    swipe up
  repeat until "<n>" equals "3" up to 8 times
    tap "Add"
    store text of #count as n
```

### Dart escape hatch

```probe
test "dart block"
  open the app
  run dart:
    print("hello")
  see "Dashboard"
```

### HTTP mocking

```probe
test "http mocking"
  when the app calls POST "/api/auth/login"
    respond with 503 and body "{ \"error\": \"Service Unavailable\" }"
  when the app calls GET "/api/users"
    respond with 200 and body "[]"
  when the app calls DELETE "/api/session"
    respond with 204
  when the app calls GET "/api/orders"
    respond with 200 and body "[]" after 3 seconds
  when the app calls patch "/api/profile"
    respond with network failure
  tap "Sign In"
```

### Time budget

```probe
test "time budgets"
  tap "Export" within 5 seconds
  wait until "Report ready" appears within 90 seconds
  wait for response "/api/export" status 200 within 120 seconds
  see "Done" within 500 ms
```

### Performance

```probe
test "checkout stays light"
  open the app
  start measuring "checkout"
  tap "Pay"
  wait for response POST "/api/pay" status 200 within 10 seconds
  stop measuring
  see memory below 300 MB
  see memory growth below 20 MB
  see cpu below 60 percent
  see slow frames below 5 percent
  see data transferred below 500 KB
  see response POST "/api/pay" below 2000 ms
```

### Backend responses

```probe
test "premium users see the premium badge"
  open the app
  wait for response GET "/api/me" status 200
  store response "/api/me" json "data.plan" as plan
  see exactly 1 request GET "/api/me"
  see response GET "/api/orders" json "items" is array
  see response "/api/me" json "data.plan" is not null
  see response GET "/api/orders" matches contract    # needs contracts.openapi in probe.yaml
  if response "/api/me" json "data.plan" equals "pro"
    see "Premium"
  otherwise
    see "Upgrade"
  clear recorded requests
```

### GPS routes

```probe
test "gps route"
  travel to
    37.7749, -122.4194
    37.7849, -122.4094
    37.7949, -122.3994
  over 10 seconds
  see "Arrived"
```

### 5. Recipe calls

```probe
recipe "sign in as" (email, password)
  type "<email>" into "Email"
  type "<password>" into "Password"

recipe "dismiss onboarding"
  tap "Skip"

recipe "increment counter" (label, amount)
  tap "<label>"
  log "<amount>"

recipe "step 2 of onboarding"
  tap "Next"

recipe "clear search"
  clear "Search"

recipe "open most recent post"
  tap 1st "Post"

test "recipe call forms"
  dismiss onboarding
  sign in as "a@b.co" with "pw"
  sign in as "a@b.co" and "pw"
  increment counter "Likes" 3
  step 2 of onboarding
  clear search
  open most recent post
  the dismiss onboarding
  sign in as with email="a@b.co" password="pw"
  sign in as "a@b.co" with password="pw"
```

### 6. Lexical conventions in practice

```probe
# A comment line: ignored, may start with anything, even a letter
test "comments and strings"   # inline comment: "#" followed by a space
  tap "Submit"               # trailing comment
  tap #submit_button         # "#id" (a letter after #) is a selector, not a comment
  type "line one\nline two" into "Notes"
  type "tab\there" into "Notes"
  type "say \"hi\"" into "Notes"
  tap "has # hash inside a string"
  wait 1.5 seconds
  tap 3rd "Item"
```

```probe
test "case-insensitive keywords"
  TAP "Login"
  Wait Until "Dashboard" Appears
  Don't See "Error"
  See Exactly 2 "Item"
```

```probe
test "tabs count as four spaces"
	tap "Tab indented"
	if "Dialog" appears
		tap "OK"
```

```probe
recipe "looking-for item"
  tap "Search"

test "hyphens and apostrophes in words"
  looking-for item
  don't see "Error"
```

### 7. Placeholders and variables

```probe
recipe "fill profile" (name, city)
  type "<name>" into "Name"
  type "<city>" into "City"

test "placeholders"
  fill profile "Alice" with "Lisbon"
  type "<random.email>" into "Email"
  type "<random.name>" into "Full Name"
  type "<random.phone>" into "Phone"
  type "<random.uuid>" into "Reference"
  type "<random.number(1,100)>" into "Age"
  type "<random.text(8)>" into "Code"
  store "Alice" as username
  see "<username>"
```

```probe
test "filler words"
  the tap "Login"
  tap the "Login"
  type "x" into the "Email" field
  see the "Welcome" button
  scroll down on the "Feed"
  wait for the page to load
```

### 8. Semantic notes that EBNF cannot express

```probe
test "sign in with a default"
  type "${TEST_USER:-guest@example.com}" into "Email"
  open link "${BASE_URL:-https://example.com}/login"
```
