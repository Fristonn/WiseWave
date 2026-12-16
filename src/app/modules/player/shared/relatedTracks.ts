import { Music, type Track } from "../../../mygo";
import { cachedRelations, loadTaste, rankTaste, uniqueRecommendations } from "../personalization/taste";

const relatedTTL = 7 * 86_400_000;
const relatedCache = new Map<string, { tracks: Track[]; expiresAt: number }>();
const relatedRequests = new Map<string, { refresh: boolean; promise: Promise<Track[]> }>();

export function supportsRelatedTracks(id: string): boolean {
  return /^[A-Za-z0-9_-]{11}$/.test(id);
}

function getCachedRelatedTracks(id: string): Track[] | undefined {
  if (!supportsRelatedTracks(id)) return [];
  const cached = relatedCache.get(id);
  if (cached && cached.expiresAt > Date.now()) return cached.tracks;
  const saved = cachedRelations(id);
  if (saved && Date.now() - saved.fetchedAt < relatedTTL) return saved.tracks;
}

export function loadRelatedTracks(id: string, refresh = false): Promise<Track[]> {
  if (!supportsRelatedTracks(id)) return Promise.resolve([]);
  const cached = getCachedRelatedTracks(id);
  if (cached && !refresh) return Promise.resolve(cached);
  const pending = relatedRequests.get(id);
  const withFallback = (promise: Promise<Track[]>) => refresh ? promise : promise.catch((error: unknown) => {
    const previous = relatedCache.get(id)?.tracks ?? cachedRelations(id)?.tracks;
    if (previous?.length) return previous;
    throw error;
  });
  if (pending && (!refresh || pending.refresh)) return withFallback(pending.promise);
  const ready = pending ? pending.promise.then(() => {}, () => {}) : loadTaste();
  const request = ready.then(async () => {
    const existing = getCachedRelatedTracks(id);
    if (existing && !refresh) return existing;
    const tracks = await Music.related(id);
    const related = (tracks ?? []).filter((track) => track.id !== id);
    relatedCache.delete(id);
    if (relatedCache.size >= 64) {
      const oldest = relatedCache.keys().next().value;
      if (oldest !== undefined) relatedCache.delete(oldest);
    }
    relatedCache.set(id, { tracks: related, expiresAt: Date.now() + (related.length ? relatedTTL : 60_000) });
    return related;
  }).finally(() => {
    if (relatedRequests.get(id)?.promise === request) relatedRequests.delete(id);
  });
  relatedRequests.set(id, { refresh, promise: request });
  return withFallback(request);
}

function normalizedCredit(value: string): string {
  return value.trim().replace(/\s+-\s+topic$/i, "").trim().normalize("NFKC").toLowerCase();
}

function creditedArtists(track: Track): string[] {
  return (track.artist || "").split(/\s*(?:,|\s+(?:feat\.?|ft\.?|featuring)\s+)\s*/i).map(normalizedCredit)
    .filter((artist) => artist && artist !== "unknown artist");
}

export function primaryMixArtist(track: Track): string {
  return creditedArtists(track)[0] || (track.artist_id ? `id:${track.artist_id}` : "");
}

function mixCredits(track: Track) {
  const artists = creditedArtists(track);
  if (track.artist_id) artists.push(`id:${track.artist_id}`);
  const primary = primaryMixArtist(track);
  const album = normalizedCredit(track.album || "");
  return {
    artists,
    album: track.album_id || (primary && album && album !== "unknown album" ? `${primary}\u0000${album}` : ""),
  };
}

function assembleMix(track: Track, related: Track[], liked: Track[], fallback: Track[], neutral: boolean) {
  const relevance = new Map(related.map((item, position) => [item.id, 3 / (1 + position / 8)]));
  const candidates = uniqueRecommendations([...related, ...fallback], [track]);
  const ranked = rankTaste(candidates, liked, [track], neutral, { relevance, discovery: true })
    .map((item) => ({ track: item, related: relevance.has(item.id), ...mixCredits(item) }));
  const seed = mixCredits(track);
  const neighboringTracks = ranked.filter((item) => item.related);
  const closeArtists = new Set([...seed.artists, ...neighboringTracks.slice(0, 10).flatMap((item) => item.artists)]);
  const remaining = neighboringTracks.length
    ? ranked.filter((item) => item.related || item.artists.some((artist) => closeArtists.has(artist)))
    : ranked;
  const selected = [track];
  const recent = [seed];
  const artistPlays = new Map(seed.artists.map((artist) => [artist, 1]));

  while (remaining.length && selected.length < 25) {
    const artistGap = new Set(recent.slice(-3).flatMap((item) => item.artists));
    const albumGap = new Set(recent.map((item) => item.album).filter(Boolean));
    const hasArtistGap = (item: typeof remaining[number]) => !item.artists.some((artist) => artistGap.has(artist));
    const hasAlbumGap = (item: typeof remaining[number]) => !albumGap.has(item.album);
    const varied = (item: typeof remaining[number]) => hasArtistGap(item) && hasAlbumGap(item)
      && item.artists.every((artist) => (artistPlays.get(artist) ?? 0) < 4);
    let index = remaining.findIndex((item) => item.related && varied(item));
    if (index < 0) index = remaining.findIndex(varied);
    if (index < 0) index = remaining.findIndex((item) => item.related && hasArtistGap(item) && hasAlbumGap(item));
    if (index < 0) index = remaining.findIndex((item) => hasArtistGap(item) && hasAlbumGap(item));
    if (index < 0) index = remaining.findIndex((item) => item.related && hasArtistGap(item));
    if (index < 0) index = remaining.findIndex(hasArtistGap);
    if (index < 0) index = remaining.findIndex((item) => item.related && hasAlbumGap(item));
    if (index < 0) index = remaining.findIndex((item) => item.related);
    const [next] = remaining.splice(Math.max(0, index), 1);
    selected.push(next.track);
    recent.push(next);
    if (recent.length > 5) recent.shift();
    for (const artist of new Set(next.artists)) artistPlays.set(artist, (artistPlays.get(artist) ?? 0) + 1);
  }

  return selected;
}

export function cachedMix(track: Track, liked: Track[], fallback: Track[], neutral: boolean): Track[] | undefined {
  const related = getCachedRelatedTracks(track.id);
  if (related) return assembleMix(track, related, liked, fallback, neutral);
}

export async function loadMix(track: Track, liked: Track[] = [], fallback: Track[] = [], neutral = false, refresh = false) {
  const related = await loadRelatedTracks(track.id, refresh).catch((error: unknown) => {
    if (!refresh && fallback.length) return [];
    throw error;
  });
  return assembleMix(track, related, liked, fallback, neutral);
}
