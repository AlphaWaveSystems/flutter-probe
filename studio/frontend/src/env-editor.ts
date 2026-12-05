// The environment editor of Settings (FP-270): probe.yaml's `environment:` block as one NAME=VALUE per line. A run reads these as ${NAME}
// below `probe test -e NAME=VALUE` and the shell's own environment (the Go side checks the names again; this only gives the form's
// own message before anything is sent). A value is never put in a message: it can be a credential.

/** The same shape `probe test -e NAME=VALUE` and ${NAME} read. */
const NAME_RE = /^[A-Za-z_][A-Za-z0-9_]*$/;

export type EnvParse = { ok: true; env: Record<string, string> } | { ok: false; error: string };

/** The form text for a block: one line per name, in the order given. */
export function envToText(env: Record<string, string> | undefined | null): string {
  if (!env) return "";
  return Object.entries(env)
    .map(([name, value]) => `${name}=${value}`)
    .join("\n");
}

/**
 * The block a form text says. Blank lines are skipped. The name is what is left of the first `=` (trimmed); the value is everything right of
 * it, as typed (it may hold `=` and spaces). A line with no `=`, a name that is not a name, and a name written twice are refused with the line
 * number, so no edit is half applied.
 */
export function parseEnvText(text: string): EnvParse {
  const env: Record<string, string> = {};
  const lines = text.split(/\r\n|\r|\n/);
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (line.trim() === "") continue;
    const eq = line.indexOf("=");
    if (eq < 0) return { ok: false, error: `Environment line ${i + 1} is not NAME=VALUE.` };
    const name = line.slice(0, eq).trim();
    if (!NAME_RE.test(name)) {
      return { ok: false, error: `Environment line ${i + 1}: the name must be letters, digits and _, not starting with a digit.` };
    }
    if (Object.prototype.hasOwnProperty.call(env, name)) {
      return { ok: false, error: `Environment line ${i + 1}: ${name} is already set above.` };
    }
    // defineProperty: a plain assignment of a string to `__proto__` is silently dropped
    Object.defineProperty(env, name, { value: line.slice(eq + 1), enumerable: true, writable: true, configurable: true });
  }
  return { ok: true, env };
}
