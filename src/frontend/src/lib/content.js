// The content notices of a match (models.ContentNotice from
// LibraryService.GetContentNotices): one line per notice, in the strings
// catalog. The kinds are the Go constants models.ContentMap/Gun/Grenade.
import * as S from './strings/index.js';

// contentNoticeText returns the line one notice shows: a gun the user's CS2
// data lacks asks for a re-read; anything Spectra does not know names the
// effect on the stats or the replay and says a Spectra update is needed; a map
// whose pack an OLDER extractor wrote asks for the same re-read, named as a
// stale pack.
export function contentNoticeText(n) {
  if (n.kind === 'map') {
    if (n.stale) return S.fill(S.match.contentMapStale, { name: n.name });
    return S.fill(n.missing ? S.match.contentMapMissing : S.match.contentMapUnsupported, { name: n.name });
  }
  if (n.kind === 'weapon') {
    return n.name ? S.fill(S.match.contentWeaponUnknown, { name: n.name }) : S.match.contentWeaponNoName;
  }
  if (n.kind === 'gun') {
    return S.fill(n.missing ? S.match.contentGunMissing : S.match.contentGunUnsupported, { name: n.name });
  }
  if (n.kind === 'grenade') return S.fill(S.match.contentGrenadeUnsupported, { name: n.name });
  return '';
}
