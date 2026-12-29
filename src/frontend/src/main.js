import { mount } from 'svelte'
// VS Code's icon font (bundled: Vite emits the .ttf into dist/assets and
// rewrites the @font-face url, so the embedded build stays self-contained).
import '@vscode/codicons/dist/codicon.css'
// Noto Sans / Noto Sans Mono — the app's UI and monospace families,
// bundled so rendering is identical on every platform. src/fonts.css holds
// the @font-face rules (derived from Fontsource, woff2-only; PER-SUBSET at
// the weights the app uses — never a package index/weight css, which would
// pull every subset into dist). A CSS file under src/ is processed by Vite;
// the generic tails in the font stacks stay as glyph-coverage backstop
// (Noto has no CJK/Arabic/Hebrew/emoji).
import './fonts.css'
import App from './App.svelte'
import { applyTheme, getTheme, followSystemTheme, reconcileTheme, PREF as THEME_PREF } from './lib/theme.js'
import { getPref, systemIsDark, onSystemThemeChanged } from './lib/services.js'
import { applyFontSize, getFontSize, reconcileFontSize } from './lib/fontsize.js'
import { applyColorblind, getColorblind, reconcileColorblind } from './lib/colorblind.js'
import { applyHighVis, getHighVis, reconcileHighVis } from './lib/highvis.js'
import { startAppear, reconcileAppear } from './lib/appear.js'
import { applyStoredOverrides, reconcileOverrides } from './lib/cssoverrides-apply.js'

// Theme boot: the cached choice ('system' | 'light' | 'dark') is applied before first paint, so
// the resolved theme is on <html> for the first frame (index.html has already set it from the OS
// hint, which this keeps). The OS answer takes over after mount: followSystemTheme below.
applyTheme(getTheme())

// Font-size boot: same pre-paint localStorage cache as the
// theme — the persisted small/medium/large size paints immediately. The
// kvstore pref is the durable source of truth and reconciles right after
// mount (never-set / corrupt → "medium").
// DATA-BOUNDARY-EXCEPTION-9 — Six pre-paint preferences keep a synchronous localStorage cache read before boot; the kvstore pref is the durable record; never view or navigation state; declared in PRODUCT.md data-boundary exceptions list (pre-paint prefs).
applyFontSize(getFontSize())

// Colorblind mode: the same pre-paint cache pattern. The attribute swaps the team/side/win-loss
// tokens before the first frame; the kvstore pref reconciles after mount.
applyColorblind(getColorblind())

// High vis replay: the same pre-paint cache pattern (the replay outlines read the attribute).
applyHighVis(getHighVis())

// CSS overrides: the cached text is applied before first paint, on top of the
// base theme and size. The kvstore copy reconciles after mount.
applyStoredOverrides()

// Boot-time Noto load: canvas drawing (replay HUD, kill feed, chat, heatmaps)
// measures its font before the DOM has necessarily triggered a load, so ask
// FontFaceSet for both families up front — fire-and-forget, guarded for
// environments without document.fonts (the headless harnesses).
if (
  typeof document !== 'undefined' &&
  document.fonts &&
  typeof document.fonts.load === 'function'
) {
  for (const spec of [
    '400 16px "Noto Sans"',
    '600 16px "Noto Sans"',
    '700 16px "Noto Sans"',
    '400 16px "Noto Sans Mono"',
    '600 16px "Noto Sans Mono"',
    '700 16px "Noto Sans Mono"',
  ]) {
    document.fonts.load(spec).catch(() => {})
  }
}

mount(App, { target: document.getElementById("app") })

// Appear animations start after mount, so the boot render is not animated. The observer covers
// the whole body, so dialogs, menus and toasts mounted outside #app animate too.
startAppear()

// Follow the OS theme in system mode (IsDarkMode is the authority; the media query answers until it
// does, and when it fails).
followSystemTheme({ isDarkMode: systemIsDark, subscribe: onSystemThemeChanged })

// Rejections are already handled inside reconcileFontSize; the catch keeps
// the boot path free of unhandled-rejection noise.
reconcileFontSize().catch(() => {})
reconcileColorblind().catch(() => {})
reconcileHighVis().catch(() => {})
reconcileAppear().catch(() => {})
// The kvstore theme wins over the cache (a valid value only; see reconcileTheme).
getPref(THEME_PREF).then(reconcileTheme).catch(() => {})
reconcileOverrides().catch(() => {})
