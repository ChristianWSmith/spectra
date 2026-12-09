// clipboard.js — the one copy-to-clipboard write. Rejects when the platform refuses the write;
// callers show their own feedback.
export function copyText(text) {
  return navigator.clipboard.writeText(text);
}
