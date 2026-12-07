import { Music, type Track } from "../../../mygo";
import { cachedRelations, diversifyTracks, loadTaste, rankTaste, uniqueRecommendations } from "../personalization/taste";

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

function assembleMix(track: Track, related: Track[], liked: Track[], fallback: Track[], neutral: boolean) {
  const relevance = new Map(related.map((item, position) => [item.id, 3 / (1 + position / 8)]));
  const candidates = uniqueRecommendations([...related, ...fallback], [track]);
  const ranked = rankTaste(candidates, liked, [track], neutral, { relevance, discovery: true });
  return [track, ...diversifyTracks(ranked, 24)];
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
