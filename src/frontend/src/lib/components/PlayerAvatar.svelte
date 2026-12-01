<script>
  // A player's profile picture as a circle (the one shared class, player-avatar):
  // a fixed square cropped to a circle, as on Steam profiles. It renders nothing
  // when the player has no stored picture (fail-soft: no picture, no image).
  import { avatarUrl } from '../avatars.svelte.js';

  let { steam = '' } = $props();
  const src = $derived(avatarUrl(steam));
</script>

{#if src}
  <img class="player-avatar" {src} alt="" />
{/if}

<style>
  .player-avatar {
    display: inline-block;
    flex: none;
    vertical-align: middle;
    width: 2.5rem;
    height: 2.5rem;
    border-radius: 50%;
    object-fit: cover;
    margin-inline-end: 0.5rem;
  }
</style>
