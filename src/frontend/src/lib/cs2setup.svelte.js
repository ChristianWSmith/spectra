// cs2setup — the one shared open request for the CS2 data dialog
// (MapPackPrompt.svelte, mounted once in App). Settings calls openCS2Setup
// from its card's button; the dialog reacts to `request`. `returnTo` is the
// element that opened it, which the dialog hands focus back to on close.
export const cs2Setup = $state({ request: 0, fromSettings: false, returnTo: null });

export function openCS2Setup(returnTo = null) {
  cs2Setup.fromSettings = true;
  cs2Setup.returnTo = returnTo;
  cs2Setup.request += 1;
}
