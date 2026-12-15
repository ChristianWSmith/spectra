// Theme. The stored CHOICE is 'system' | 'light' | 'dark' (default 'system'). The RESOLVED theme,
// always 'light' or 'dark', goes on <html data-theme>: the CSS tokens, charts, the replay renderer
// and the editor all observe that attribute. In system mode the resolved value is never stored as
// the choice.
//
// Storage follows the appearance split: localStorage (CACHE_KEY) is the synchronous pre-paint
// cache, and the kvstore pref (PREF) is the durable record, reconciled after boot. An old cached
// 'light' or 'dark' simply counts as that choice.
// DATA-BOUNDARY-EXCEPTION-9 — Five pre-paint preferences keep a synchronous localStorage cache read before boot; the kvstore pref is the durable record; never view or navigation state; declared in PRODUCT.md data-boundary exceptions list (pre-paint prefs).
//
// The OS answer comes from the Wails runtime (System.IsDarkMode, re-asked on the common
// ThemeChanged event) and, before that answer arrives or when it fails, from the media query.
// This module is pure: the runtime and the DOM are passed in by main.js and Settings, so
// node --test can pin the rules (theme.test.js).

export const CACHE_KEY = 'spectra:theme'; // localStorage pre-paint cache of the choice
export const PREF = 'theme'; // kvstore key
export const MODES = ['system', 'light', 'dark'];
const MODE_SET = new Set(MODES);

let choice = 'system';
// The OS answer last heard from IsDarkMode. null means none yet (or the last ask failed): the
// media query answers instead.
let systemDark = null;
let tracker = null; // { refresh } once followSystemTheme has started

// normalizeTheme maps anything to a choice. Unset and corrupt values are 'system'.
export function normalizeTheme(v) {
  return MODE_SET.has(v) ? v : 'system';
}

// mediaSaysDark is the pre-answer OS hint: dark when the query asks for dark, or when it asks for
// nothing (the app's default is dark); light only when the OS asks for light.
export function mediaSaysDark() {
  const mq = globalThis.matchMedia;
  if (!mq) return true;
  if (mq('(prefers-color-scheme: dark)').matches) return true;
  return !mq('(prefers-color-scheme: light)').matches;
}

// resolveTheme turns a choice into the theme that paints. dark is the OS answer for 'system'.
export function resolveTheme(c, dark) {
  if (c === 'light' || c === 'dark') return c;
  return dark ? 'dark' : 'light';
}

// getTheme reads the cached choice; absent or unreadable is 'system'.
export function getTheme() {
  try {
    return normalizeTheme(localStorage.getItem(CACHE_KEY));
  } catch {
    /* private mode / disabled storage — fall through to the default */
  }
  return 'system';
}

function cacheTheme(c) {
  try {
    localStorage.setItem(CACHE_KEY, c);
  } catch {
    /* non-fatal — the choice still applies for this session */
  }
}

// paint writes the resolved theme onto <html> and returns it.
function paint() {
  const v = resolveTheme(choice, systemDark ?? mediaSaysDark());
  document.documentElement.dataset.theme = v;
  return v;
}

// applyTheme sets the choice, caches it, paints, and (in system mode) asks the OS again.
// Returns the choice. Takes effect at once, without a reload.
export function applyTheme(c) {
  choice = normalizeTheme(c);
  cacheTheme(choice);
  paint();
  if (choice === 'system') tracker?.refresh();
  return choice;
}

// reconcileTheme takes the durable kvstore value (read by the caller). A valid value wins and is
// applied when it differs from the cache; a missing or corrupt one keeps the cached choice, so a
// choice made before the kvstore held it is not lost. Returns the choice in effect.
export function reconcileTheme(stored) {
  if (!MODE_SET.has(stored)) return choice;
  return applyTheme(stored);
}

// followSystemTheme starts following the OS. isDarkMode is async (System.IsDarkMode); subscribe
// registers a callback for the OS theme-change event and returns nothing. The media query's
// change event is followed too. Every change re-asks isDarkMode, in system mode only. When the ask
// rejects, the media query's answer is used (never a guess). Call once, after boot.
export function followSystemTheme({ isDarkMode, subscribe, query = globalThis.matchMedia?.('(prefers-color-scheme: dark)') }) {
  const refresh = async () => {
    if (choice !== 'system') return;
    let dark;
    try {
      dark = await isDarkMode();
    } catch {
      systemDark = null; // keep the media query's answer
      paint();
      return;
    }
    if (choice !== 'system') return; // the choice moved while the ask was in flight
    if (typeof dark !== 'boolean') return;
    systemDark = dark;
    paint();
  };
  tracker = { refresh };
  subscribe?.(() => refresh());
  refresh();
  query?.addEventListener?.('change', () => {
    if (choice !== 'system') return;
    systemDark = null; // the old OS answer is stale: the media answer shows until IsDarkMode replies
    paint();
    refresh();
  });
  return refresh;
}
