---
title: Data-Driven Tests
description: Run the same test with multiple data sets using Examples blocks and variable substitution.
---

Data-driven tests let you run the same test logic with different input values. ProbeScript uses `with examples:` blocks with `<variable>` substitution.

## Environment variables

`${NAME}` inside a quoted text is replaced by the value of the environment variable `NAME` when the step runs:

```probe
test "login"
  type "${TEST_EMAIL}" into #email_field
  type "${TEST_PASSWORD}" into #password_field
```

Where the value comes from, first match wins: `probe test -e NAME=VALUE` (repeatable), the shell's environment, then the
`environment:` block of `probe.yaml` ([configuration](/advanced/configuration/#environment)). The same names work inside
every recipe a test calls with `use`, and a recipe call can set a value for its own length with a [named argument](/probescript/recipes/#arguments-by-name) (`login with USER="ana"`), which is looked up first. Three built-ins are always available: `${PROBE_DEVICE_ID}` (the serial or UDID of
the device the test runs on), `${PROBE_SHARD_INDEX}` (the `N` of `--shard N/M`, or the device's number 1..N of `--shard-split N` and
`--shard-all N`; unset when not sharded) and `${PROBE_SHARD_COUNT}` (the `M` or the `N`).

`${NAME:-default}` uses `default` when `NAME` is unset or empty, like the shell (the default ends at the first `}`):

```probe
test "login"
  type "${TEST_EMAIL:-qa@example.com}" into #email_field
```

Only the braced form is expanded (a `$5` price stays text). The step line in the output shows `${TEST_EMAIL}`, never the
value, and credentials among the values are scrubbed from error messages and reports. An unset variable without a default is left as written, with a
warning on stderr. A value given with `-e` that looks like a credential (by its name, such as `API_TOKEN`, or by its length) is masked in output like any other `${NAME}` value ([which values are masked](/ci-cd/reports/#secrets-in-reports)); a secret is still better passed through the shell environment, since a value on the command line shows in the process list. Screenshots show what is on screen, so keep real secrets out of fields captured by failure screenshots.
`probe migrate maestro` leaves Maestro's `${VAR}` placeholders as they are for exactly this reason.

## Basic Example

```
test "login validation"
  open the app
  type "<email>" into "Email"
  type "<password>" into "Password"
  tap "Continue"
  see "<expected>"

with examples:
  email              password     expected
  "user@test.com"    "pass123"    "Dashboard"
  ""                 "pass123"    "Email is required"
  "user@test.com"    ""           "Password is required"
```

The test runs once for each row in the examples table. Each column header becomes a variable that can be referenced with `<variable>` syntax in the test body.

## How It Works

1. The parser reads the `with examples:` block and identifies column headers from the first row
2. Each subsequent row creates a separate test instance
3. All `<variable>` references in the test body are replaced with the corresponding column value
4. Each instance is reported as a separate test result (e.g., "login validation [row 1]", "login validation [row 2]")

## Column Formatting

Column values are separated by whitespace. Quoted strings can contain spaces:

```
with examples:
  name            email                 expected
  "Alice Smith"   "alice@test.com"      "Welcome, Alice"
  "Bob Jones"     "bob@test.com"        "Welcome, Bob"
```

## Combining with Tags

Tags apply to all rows:

```
test "search results"
  @regression
  type "<query>" into "Search"
  tap "Go"
  see "<result>"

with examples:
  query          result
  "flutter"      "Flutter SDK"
  "dart"         "Dart Language"
  "probe"        "FlutterProbe"
```

## Combining with Recipes

A recipe called from a data-driven test reads the same `<column>` names as the test. Give such a recipe no parameters of its own:

```
recipe "sign in with the example"
  open the app
  type "<email>" into #email
  type "<password>" into #password
  tap #loginButton
```

```
use "recipes/auth.probe"

test "role-based access"
  sign in with the example
  see "<page>"

with examples:
  email               password     page
  "admin@test.com"    "admin123"   "Admin Panel"
  "user@test.com"     "user123"    "Dashboard"
  "guest@test.com"    "guest123"   "Read Only"
```

`probe lint` on the recipe file alone warns that `<email>` and `<password>` are not defined, because that file has no examples table; lint the test file that uses the recipe (it reads the recipe through `use` or the recipes folder and sees the columns), and the warnings are gone.

Do not pass a column to a recipe as an argument (`sign in as "<email>" with "<password>"`) and do not give a recipe a parameter with the name of a column. A call binds its argument text as it is, so a parameter named `email` receives the text `<email>` and replaces the row's value, and the step then types `<email>` literally.

## Loading Data from CSV

For large data sets, load examples from an external CSV file instead of inline tables:

```
test "login with CSV data"
  open the app
  type "<email>" into "Email"
  type "<password>" into "Password"
  tap "Sign In"
  see "<expected>"

with examples from "fixtures/users.csv"
```

The CSV file should have headers as the first row:

```csv
email,password,expected
user@test.com,pass123,Dashboard
admin@test.com,admin456,Admin Panel
guest@test.com,guest1,Limited Access
```

CSV paths are resolved relative to the `.probe` file's directory. Absolute paths are also supported.

## Random Data Generators

Use built-in generators to create random test data on each run:

```
test "registration with random data"
  open the app
  type "<random.email>" into "Email"
  type "<random.name>" into "Full Name"
  type "<random.phone>" into "Phone"
  type "<random.uuid>" into "Reference ID"
  type "<random.number(18,65)>" into "Age"
  type "<random.text(8)>" into "Invite Code"
  tap "Register"
  see "Success"
```

Available generators:

| Generator | Example Output | Description |
|---|---|---|
| `<random.email>` | `user_x7k2m@test.probe` | Random email address |
| `<random.name>` | `Alice Johnson` | Random first + last name |
| `<random.phone>` | `+1-555-042-7831` | US-format phone number |
| `<random.uuid>` | `550e8400-e29b-...` | UUID v4 |
| `<random.number(min,max)>` | `42` | Random integer in range |
| `<random.text(length)>` | `aB3kM9xQ` | Random alphanumeric string |

Random generators are expanded before variable substitution, so they work in both inline and CSV-based data-driven tests.
