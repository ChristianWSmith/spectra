<script>
  // MapTile: one map as a tile, the map's own loading-screen art behind its logo and name. The Maps
  // directory (views/Maps.svelte) shows it as a navigation button with its counts (`counts`); the
  // utility library's map filter shows it as a toggle (`pressed`: true when the map is shown, false
  // when it is hidden, null for a plain button). Both read the same look, so the class names stay
  // .maps-tile / .maps-logo / .maps-name.
  //
  //   map     — the map name ('de_mirage')
  //   logo    — the map's logo URL (mapIconURL over the icon manifest), '' or null for the bare name
  //   tick    — the assets tick that suffixes the art's URL (a first-run extraction writes the file)
  //   pressed — null for a plain button; true/false for a toggle's aria-pressed state
  //   counts  — optional snippet under the name (the Maps directory's match and round counts)
  //   showName — false for a logo-only tile: no visible name, so the button's accessible name is its title
  //   disabled — true for a tile with nothing to open (its title says why)
  let {
    map,
    logo = null,
    tick = 0,
    pressed = null,
    disabled = false,
    title = undefined,
    onclick = () => {},
    counts = null,
    showName = true,
  } = $props();
</script>

<button
  type="button"
  class={["btn maps-tile", { "maps-tile-off": pressed === false }]}
  aria-pressed={pressed ?? undefined}
  aria-label={showName ? undefined : title}
  {title}
  {disabled}
  style={`background-image: url('/api/mappack/${map}/loading.png?v=${tick}')`}
  {onclick}
>
  {#if logo}<img src={logo} alt="" class="maps-logo" />{/if}
  {#if showName}<span class="maps-name">{map}</span>{/if}
  {#if counts}{@render counts()}{/if}
</button>

<style>
  .maps-tile {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    width: 100%;
    aspect-ratio: 1;
    padding: 12px;
    box-sizing: border-box;
    text-align: center;
    /* The map's own loading-screen art, cropped and dimmed by the extractor
       (no CSS filter — the file ships ready): a missing file 404s and the tile
       keeps its plain styling. */
    background-size: cover;
    background-position: center;
    background-repeat: no-repeat;
    /* Legibility over that art (its brightest patches are still a background):
       a soft shadow, inherited by the name and the counts line. */
    text-shadow: 0 1px 3px rgb(0 0 0 / 0.6);
  }
  /* A hidden map in a filter: the tile dims, the same art and name stay readable. */
  .maps-tile-off {
    opacity: 0.4;
  }
  .maps-logo {
    width: 85%;
    max-height: 60%;
    object-fit: contain;
  }
  .maps-name {
    font-family: var(--mono, monospace);
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 100%;
    white-space: nowrap;
  }
</style>
