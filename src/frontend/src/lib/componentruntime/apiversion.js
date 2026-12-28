// The version of the functions Spectra offers to component code (the
// `spectra` prop's read API). It is 1 at the baseline. Raise it only AFTER
// the first release, together with the Go side's plugin.ComponentAPIVersion
// (internal/plugin/manifest.go); apiversion.test.js pins that the two agree.
// A plugin component's manifest "apiVersion" must equal it.
export const COMPONENT_API_VERSION = 1;
