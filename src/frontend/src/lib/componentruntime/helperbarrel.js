// The helper surface as compile.js loads it: a lazy entry to builtinhelpers.js
// (the one barrel for app helpers). The barrel is already in the app bundle
// (built-in and shared components import it as 'spectra/helpers'), so this
// module only re-exports it. Loading it through here keeps the barrel out of
// anything that imports compile.js without loading a component: the runtime
// tests evaluate compile.js outside the bundler.
export * from '../builtinhelpers.js';
