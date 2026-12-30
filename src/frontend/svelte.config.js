import { vitePreprocess } from '@sveltejs/vite-plugin-svelte'

export default {
  // Consult https://svelte.dev/docs#compile-time-svelte-preprocess
  // for more information about preprocessors
  preprocess: vitePreprocess(),
  // Components are runes-only: builtins
  // compile in the same mode as user components (componentruntime/compile.js).
  compilerOptions: { runes: true },
  // Warning gate: every Svelte compiler warning fails the build. Warnings never
  // fail a build by themselves (GitHub only fails on a nonzero exit), so we print
  // the warning ourselves and set process.exitCode = 1 — a flag the plugin's
  // error handling cannot swallow, which then propagates npm run build →
  // wails3 build → make artifact → red CI. A code that must stay needs a
  // svelte-ignore comment beside its cause with the reason (see PRODUCT.md and
  // AGENTS.md, "Warnings are errors"), not an entry here.
  onwarn(warning) {
    console.error(
      `[svelte warning gate] ${warning.code}: ${warning.message} (${warning.filename ?? 'unknown file'})`
    );
    // make dev prints the warning and keeps running: only a build fails on it, so a
    // normal quit of the dev server is not turned into an error.
    if (process.argv.includes('build')) process.exitCode = 1;
  },
}
