import { mount } from 'svelte'
// VS Code's icon font (bundled: Vite emits the .ttf into dist/assets and
// rewrites the @font-face url, so the embedded build stays self-contained).
import '@vscode/codicons/dist/codicon.css'
import App from './App.svelte'
import { applyTheme, getTheme } from './lib/theme.js'
import { applyFontSize, getFontSize, reconcileFontSize } from './lib/fontsize.js'
import { applyColorblind, getColorblind, reconcileColorblind } from './lib/colorblind.js'
import { startAppear, reconcileAppear } from './lib/appear.js'
import { applyStoredOverrides, reconcileOverrides } from './lib/cssoverrides-apply.js'

// Theme boot (M5 §2.6): resolve + apply before first paint so the dark
// default never flashes when light is persisted.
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

// Rejections are already handled inside reconcileFontSize; the catch keeps
// the boot path free of unhandled-rejection noise.
reconcileFontSize().catch(() => {})
reconcileColorblind().catch(() => {})
reconcileAppear().catch(() => {})
reconcileOverrides().catch(() => {})
