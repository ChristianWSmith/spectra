// portal: a Svelte attachment ({@attach portal}) that moves its node to document.body on mount and removes
// it on destroy. A full-screen layer (PreviewOverlay) uses it so no ancestor's
// positioning, transform or overflow can trap it inside a card: a positioned
// ancestor (the heatmap card's `.heat-view .panel { position: relative }`) would
// otherwise turn its position: fixed into a card-sized box. Its styles are global
// classes, so moving the node changes nothing else.
export function portal(node) {
  if (typeof document === 'undefined') return;
  document.body.appendChild(node);
  // The attachment's cleanup: removes the node when it leaves the DOM.
  return () => node.remove();
}
