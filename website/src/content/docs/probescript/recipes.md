---
title: Recipes
description: Define reusable step sequences with recipes and import them with use statements.
---

Recipes are reusable step sequences that reduce duplication across tests. They accept parameters and can be imported into any test file.

## Defining a Recipe

A recipe is declared with `recipe` followed by a quoted name and optional parameters in parentheses:

```
recipe "sign in as" (email, password)
  open the app
  wait until "Sign In" appears
  tap "Sign In"
  type "<email>" into "Email"
  type "<password>" into "Password"
  tap "Continue"
  see "Dashboard"
```

Parameters are referenced with angle brackets (`<email>`, `<password>`) inside the recipe body.

### Naming a recipe

A call is the name written as a step, so a call has to be read as that name. Two kinds of name are not:

- A name that starts with a ProbeScript keyword. `recipe "log in as"` parses, but `log in as "user@test.com" with "secret123"` is read as the `log` step followed by a stray call, and the run stops with `unknown step "as <arg> with <arg>"`.
- A name that starts with a filler word the parser drops from a step (`to`, `in`, `on`, `is`, `from`, `at`, `of`, `for`, `a`, `an`, `it`, `this`, `that`, `are`, `into`). `recipe "on the home screen"` is called as `on the home screen`, which is looked up as `home screen`, so the run stops with `unknown step "home screen"`.

Start the name with another word (`sign in as`, `login as`). Capital letters make no difference: `recipe "Sign In"` is called as `Sign In` or `sign in` (FlutterProbe 0.36.0 and older find only a name in lower case). `probe lint` warns on a recipe declared with a name that a call cannot reach, and names the word.

## Using Recipes

Import a recipe file with `use`, then call the recipe by name, passing arguments as quoted strings:

```
use "recipes/auth.probe"

test "logged-in user can view profile"
  sign in as "user@test.com" with "secret123"
  tap "Profile"
  see "user@test.com"
```

The `use` path is relative to the project root or the `recipes_folder` defined in `probe.yaml`.

## Arguments by name

A call can give an argument by name instead of by position: write `NAME="text"` (or `NAME=3`) with no spaces around the `=`. The names can come in any order, and they can follow positional arguments:

```
recipe "sign in as" (email, password)
  type "<email>" into "Email"
  type "<password>" into "Password"

test "by name"
  sign in as with email="user@test.com" password="secret123"
  sign in as "user@test.com" with password="secret123"
```

- A named argument wins over a positional one for the same parameter. Giving the same name twice in one call is an error.
- A name that is not a parameter is still passed: the recipe reads it as `<NAME>` and as `${NAME}`, and a recipe it calls sees it too. A named argument is looked up before `probe test -e`, the shell's environment and `probe.yaml`. `probe lint` warns when the recipe never reads a name you pass (`usr="a"` for a parameter called `user`).
- The value is read in the caller's scope when the call starts, so `with who="<me>"` hands over the value of `<me>`, and `with USER="${USER}"` hands the environment value on under the same name.

This is what `probe migrate maestro` writes for a Maestro `runFlow` with `env:`: `flow login with PASS="${SECRET}" USER="bob"`. Maestro `runFlow` commands that come with `env:` become a recipe of their own in the same converted file (`inline <flow name> 1`), called the same way. A literal env value is written into the call as it is in the flow, so keep a secret in `${NAME}` and pass it with `probe test -e`.

## Variables inside a recipe

A parameter, or a named argument, exists for the length of the call: when the recipe ends, the variable has the value it had before the call (or does not exist, if it did not). Two recipes can use the same parameter name, and a recipe never changes a variable of the test that called it:

```
recipe "first" (name)
  store "<name>-1" as seen

test "scoped"
  store "mine" as name
  first "a"
  see "<name>"        # still "mine"
```

A value a recipe stores under a name that is not a parameter stays after the call, so a recipe can hand a result back with `store`. An argument is read when the call starts: a `<random.*>` generator in it gives one value for the whole call, and a recipe that passes its own parameter on (`inner "<user>"`) hands over the value even when the inner recipe has a parameter of the same name.

Before this, parameters stayed set after the call, so a recipe could overwrite a variable of the test; a script that relied on that must `store` the value under another name inside the recipe.

## Recipes Without Parameters

Recipes can also define fixed step sequences with no parameters:

```
recipe "dismiss onboarding"
  if "Get Started" appears
    tap "Get Started"
  if "Skip" appears
    tap "Skip"
  wait for the page to load
```

Called as:

```
test "user reaches home"
  dismiss onboarding
  see "Home"
```

## File Organization

A common pattern is to keep recipes in a dedicated folder:

```
tests/
  recipes/
    auth.probe         # login, signup recipes
    navigation.probe   # menu, tab navigation recipes
    setup.probe        # data setup, cleanup recipes
  smoke/
    login.probe        # imports auth.probe
    profile.probe      # imports auth.probe, navigation.probe
```

Configure the recipe folder in `probe.yaml`:

```yaml
recipes_folder: tests/recipes
```

## Multiple Parameters

Arguments are matched by position using connecting words like "and", "with", or "into":

```
recipe "create account with" (name, email, password)
  tap "Sign Up"
  type "<name>" into "Name"
  type "<email>" into "Email"
  type "<password>" into "Password"
  tap "Create Account"
```

Called as:

```
create account with "Alice" and "alice@test.com" and "pass123"
```

## Recipe names that start with a built-in verb

A recipe may start with a verb word such as `open`, `add` or `clear`: `recipe "clear search"` is called with
`clear search`. The built-in `clear` needs a quoted text, an `#id` or an ordinal (`clear "Email"`, `clear #email`), so
`clear` followed by a bare word is treated as a recipe call. A recipe name that continues with a quoted text or `#id`
after the verb would still read as the built-in; name such recipes differently.
