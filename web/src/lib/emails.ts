// Finds the emails in typed or pasted text, such as a spreadsheet column or a
// list copied from a mail app. Words that aren't emails are kept, so a typo
// shows up instead of silently going missing.
export function parseEmails(text: string): string[] {
  const words = text
    .split(/[\s,;<>"]+/)
    .map((w) => w.replace(/^mailto:/i, '').toLowerCase())
    .filter(Boolean)
  // In "Cooper Flagg <flagg@wisc.edu>" the other words are names, not typos.
  const named = /<[^<>]+@[^<>]+>/.test(text)
  return [...new Set(named ? words.filter((w) => w.includes('@')) : words)]
}

// Only catches typos. The server has the final say.
export function looksLikeEmail(email: string): boolean {
  return /^[^\s@()[\]\\:]+@[^\s@.]+(\.[^\s@.]+)+$/.test(email)
}
