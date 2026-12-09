<script>
  import { iconURL } from '../replay/icons.js';
  import { DASH } from '../fmt.js';
  // Weapon cell: a gun's icon in a table cell, in place of its name. The icon is the
  // manifest's silhouette for the canonical weapon name (icons.js iconURL); it is sized to
  // the row's text line (see the .weapon-icon rule), so the row keeps its height. The name
  // stays as the tooltip and the screen reader text. With no icon (no manifest, the icon not
  // extracted, a name the manifest does not list), the plain name shows as text.
  //
  //   name      — the canonical weapon name ('AK-47'); '' shows the dash
  //   manifest  — the icon manifest from loadIconManifest() (null until it loads)
  //   tint      — optional colour class ('side-ct', 'team-a') that paints the icon in that colour
  //               (the icon's shape is the mask; see .icon-tint in style.css). '' keeps the art.
  let { name = '', manifest = null, tint = '' } = $props();
  const src = $derived(iconURL(name, manifest));
</script>

{#if src && tint}
  <span class="icon-tint {tint}" style="--icon: url('{src}')" title={name} aria-hidden="true"><img class="weapon-icon" {src} alt="" /></span>
  <span class="sr-only">{name}</span>
{:else if src}
  <img class="weapon-icon" {src} alt="" aria-hidden="true" title={name} />
  <span class="sr-only">{name}</span>
{:else}
  {name || DASH}
{/if}

<style>
  /* The height is the body line-height in em (1.45), so the icon fills the cell's text line
     and no taller; width follows the aspect ratio. The td's padding and line-height are unchanged. */
  .weapon-icon {
    height: 1.45em;
    width: auto;
    object-fit: contain;
    vertical-align: middle;
  }
</style>
