// tileDetail: the resolution of the next high-res render, shared by the resolution choice
// (TileDetailChoice) and the map list (MapRenderList), so the list can refuse a size that would not be
// finer than a map's game radar as soon as the choice changes. The stored value is the Go pref
// (MapPackService.TileDetail); loadTileDetail reads it and setTileDetail writes it.
import { writable } from 'svelte/store';
import { getTileDetail, setTileDetail } from './services.js';
import { MAP_DETAIL_DEFAULT, mapDetailKey } from './replay/exportSettings.js';

export const tileDetail = writable(MAP_DETAIL_DEFAULT);

// loadTileDetail reads the stored resolution into the store (an unset or unknown value is the default).
export function loadTileDetail() {
  return getTileDetail()
    .then((key) => tileDetail.set(mapDetailKey(key)))
    .catch(() => {});
}

// chooseTileDetail stores a resolution; the store follows only once the pref took (the caller rolls back
// its own optimistic view on a throw).
export async function chooseTileDetail(key) {
  await setTileDetail(key);
  tileDetail.set(mapDetailKey(key));
}
