import { mount } from 'svelte'
// VS Code's icon font (bundled: Vite emits the .ttf into dist/assets and
// rewrites the @font-face url, so the embedded build stays self-contained).
import '@vscode/codicons/dist/codicon.css'
import App from './App.svelte'
import { applyTheme, getTheme, followSystemTheme, reconcileTheme, PREF as THEME_PREF } from './lib/theme.js'
import { getPref, systemIsDark, onSystemThemeChanged } from './lib/services.js'
import { applyFontSize, getFontSize, reconcileFontSize } from './lib/fontsize.js'
import { applyColorblind, getColorblind, reconcileColorblind } from './lib/colorblind.js'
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
applyFontSize(getFontSize())

// Colorblind mode: the same pre-paint cache pattern. The attribute swaps the team/side/win-loss
// tokens before the first frame; the kvstore pref reconciles after mount.
applyColorblind(getColorblind())

// CSS overrides: the cached text is applied before first paint, on top of the
// base theme and size. The kvstore copy reconciles after mount.
applyStoredOverrides()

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
reconcileAppear().catch(() => {})
// The kvstore theme wins over the cache (a valid value only; see reconcileTheme).
getPref(THEME_PREF).then(reconcileTheme).catch(() => {})
reconcileOverrides().catch(() => {})
