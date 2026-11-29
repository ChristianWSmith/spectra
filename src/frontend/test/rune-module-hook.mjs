// Rune-module load hook for node --test: a `.svelte.js` module (the Svelte
// rune modules, e.g. profilescopeactive.svelte.js) uses $state, which node
// cannot run as written. The app's bundler (Vite) compiles it; this hook does
// the same for node by compiling it with svelte's compileModule before node
// loads it. Install BEFORE the dynamic import of anything that reaches it:
//
//   import { installRuneModuleHook } from '../../test/rune-module-hook.mjs';
//   installRuneModuleHook();
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { registerHooks } from 'node:module';
import { compileModule } from 'svelte/compiler';

export function installRuneModuleHook() {
  registerHooks({
    load(url, context, nextLoad) {
      if (url.startsWith('file:') && url.endsWith('.svelte.js')) {
        const filename = fileURLToPath(url);
        const source = compileModule(readFileSync(filename, 'utf8'), { filename, generate: 'client' }).js.code;
        return { format: 'module', source, shortCircuit: true };
      }
      return nextLoad(url, context);
    },
  });
}
