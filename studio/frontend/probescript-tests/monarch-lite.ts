// A small interpreter of the Monarch rules the ProbeScript tokenizer uses, so the highlighter can be tested under Node without Monaco. It
// covers what probeMonarch has: ordered regex rules per state, a token name or {token, next} or {cases} action, "@keywords" case lookups,
// and "@pop". It does not cover everything Monarch does (nested states, "@rematch", embedded languages); a rule that uses one throws.

type Action = string | { token?: string; next?: string; bracket?: string; cases?: Record<string, string> };
type Rule = [RegExp, Action];

export interface Token {
  text: string;
  token: string;
}

export function tokenize(language: { tokenizer: Record<string, Rule[]>; keywords?: string[]; defaultToken?: string }, line: string): Token[] {
  const out: Token[] = [];
  const stack = ["root"];
  const keywords = new Set(language.keywords ?? []);
  let pos = 0;
  while (pos < line.length) {
    const state = stack[stack.length - 1];
    const rules = language.tokenizer[state];
    if (!rules) throw new Error(`no state ${state}`);
    let matched = false;
    for (const [re, action] of rules) {
      const sticky = new RegExp(re.source, re.flags.replace(/[gy]/g, "") + "y");
      sticky.lastIndex = pos;
      const m = sticky.exec(line);
      if (!m || m[0].length === 0) continue;
      const text = m[0];
      let token = "";
      let next: string | undefined;
      if (typeof action === "string") token = action;
      else if (action.cases) {
        const key = keywords.has(text) ? "@keywords" : "@default";
        token = action.cases[key] ?? "";
      } else {
        token = action.token ?? "";
        next = action.next;
      }
      if (next) {
        if (next === "@pop") stack.pop();
        else if (next.startsWith("@")) stack.push(next.slice(1));
        else throw new Error(`unsupported next ${next}`);
      }
      out.push({ text, token });
      pos += text.length;
      matched = true;
      break;
    }
    if (!matched) {
      out.push({ text: line[pos], token: language.defaultToken ?? "" });
      pos++;
    }
  }
  return out;
}

/** The tokens that carry text, with whitespace left out. */
export function significant(tokens: Token[]): Token[] {
  return tokens.filter((t) => t.text.trim() !== "");
}
