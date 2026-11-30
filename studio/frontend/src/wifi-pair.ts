// The pure part of pairing over WiFi: what a person types as the code, and the sentences the overlay shows. The window never holds the token:
// PairWiFi (Go) trades the code for it, connects and saves it.

export const PAIR_REFUSED = "The phone did not accept the code. Open the pairing screen again on the phone.";
export const PAIR_CODE_HINT = "The pairing code is 8 digits, as shown on the phone.";
export const PAIR_CLOSED_NOTE = "Open Pair with Studio on the phone to get a code.";
export const PAIR_LABEL = "Pairing code shown on the phone";
export const TOKEN_LABEL = "or paste the agent token";

/** The digits of what was typed (spaces and hyphens dropped), or null when that is not exactly 8 ASCII digits. */
export function normalizePairCode(typed: string): string | null {
  const digits = typed.replace(/[ -]/g, "");
  return /^[0-9]{8}$/.test(digits) ? digits : null;
}

/** The code as the field shows it while it is typed: digits only, in two groups of four ("1234 5678"), at most 8 digits. */
export function formatPairCode(typed: string): string {
  const digits = typed.replace(/[^0-9]/g, "").slice(0, 8);
  return digits.length > 4 ? `${digits.slice(0, 4)} ${digits.slice(4)}` : digits;
}

/** The sentence for a refusal. The Go side already words every refusal the same way; any other text it returns is shown as it is. */
export function pairFailureText(err: unknown): string {
  const text = String(err ?? "").replace(/^Error:\s*/, "").trim();
  return text || PAIR_REFUSED;
}
