import { Music, type Track } from "../../../mygo";
import { trackDurationSeconds } from "../shared/trackDuration";

type PlayStats = {
  track: Track;
  seconds: number;
  completed: number;
  skips: number;
  lastPlayed: number;
  days: [number, number][];
  excluded?: boolean;
};
type Related = { seed: string; fetchedAt: number; tracks: Track[] };
type TasteData = { version: 1; tracks: PlayStats[]; related: Related[]; earlierThan?: number };
type TrackIndex<T> = { byId: Map<string, T>; byRecording: Map<string, T[]> };
type RankingOptions = { saved?: Track[]; relevance?: ReadonlyMap<string, number>; discovery?: boolean };

const dayMs = 86_400_000;
const statsLimit = 400;
const relatedLimit = 32;
const videoId = /^[A-Za-z0-9_-]{11}$/;
const playableId = /^(?:[A-Za-z0-9_-]{11}|spotify:[A-Za-z0-9]{22}|(?:gaana|saavn|jiosaavn):[^/\\?#\s]{1,128})$/;
const subscribers = new Set<() => void>();
const pendingFlushDelay = 1200;
let data: TasteData = { version: 1, tracks: [], related: [] };
let earlierTracks: PlayStats[] = [];
let loading: Promise<void> | undefined;
let ready = false;
let retryRead = 0;
let retryDelay = pendingFlushDelay;
let resetting: Promise<boolean> | undefined;
let exclusions = 0;
const pendingPlays: Parameters<typeof recordListening>[] = [];
let revision = 0;
let clearGeneration = 0;
let flushTimer = 0;
let dirty = false;
let writes = Promise.resolve();
let learnedIndex: TrackIndex<PlayStats> | undefined;
let earlierIndex: TrackIndex<PlayStats> | undefined;

function text(value: unknown, max = 180): string {
  return typeof value === "string" ? value.trim().slice(0, max) : "";
}

function positive(value: unknown, max = 1e9): number {
  return typeof value === "number" && Number.isFinite(value) ? Math.max(0, Math.min(max, value)) : 0;
}

function cleanTrack(item: Track | undefined): Track | undefined {
  const id = text(item?.id);
  const title = text(item?.title);
  if (!item || !title || !playableId.test(id)) return;
  const artwork = text(item.album_art_url, 450);
  return {
    id, title, artist: text(item.artist), artist_id: text(item.artist_id), album: text(item.album), album_id: text(item.album_id),
    album_art_url: artwork.startsWith("https://") ? artwork : "", duration: text(item.duration, 16),
    duration_seconds: positive(trackDurationSeconds(item), 86_400), stream_url: "", is_favorite: false,
    is_explicit: item.is_explicit === true || undefined,
  };
}

function publish(): void {
  revision++;
  subscribers.forEach((listener) => listener());
}

export const tasteVersion = () => revision;
export const tasteGeneration = () => clearGeneration;

export function subscribeTaste(listener: () => void): () => void {
  subscribers.add(listener);
  return () => { subscribers.delete(listener); };
}

export function loadTaste(): Promise<void> {
  if (retryRead) return Promise.resolve();
  return loading ??= Music.readTaste().then((raw) => {
    if (!raw) return;
    const parsed = JSON.parse(raw);
    if (parsed?.version !== 1 || !Array.isArray(parsed.tracks)) throw new Error("invalid taste profile");
    const today = Math.floor(Date.now() / dayMs);
    data.earlierThan = positive(parsed.earlierThan, Date.now());
    data.tracks = parsed.tracks.slice(0, statsLimit).flatMap((item: PlayStats) => {
      const track = cleanTrack(item?.track);
      if (!track) return [];
      const days: PlayStats["days"] = Array.isArray(item.days) ? item.days.slice(-31).flatMap((entry) => {
        if (!Array.isArray(entry) || !Number.isInteger(entry[0]) || entry[0] > today || entry[0] <= today - 31) return [];
        return [[entry[0], positive(entry[1], 86_400)]];
      }) : [];
      return [{ track, seconds: positive(item.seconds), completed: positive(item.completed), skips: positive(item.skips), lastPlayed: positive(item.lastPlayed, Date.now()), days, excluded: item.excluded === true }];
    });
    data.related = Array.isArray(parsed.related) ? parsed.related.slice(0, relatedLimit).flatMap((entry: Related) => {
      if (!videoId.test(entry?.seed ?? "") || !Array.isArray(entry?.tracks)) return [];
      const tracks = entry.tracks.slice(0, 18).map(cleanTrack).filter((track): track is Track => Boolean(track));
      return tracks.length ? [{ seed: entry.seed, fetchedAt: positive(entry.fetchedAt, Date.now()), tracks }] : [];
    }) : [];
    learnedIndex = undefined;
  }).then(async () => {
    const records = await Music.readEarlierListening(data.earlierThan ?? 0).catch(() => []);
    earlierTracks = (records ?? []).flatMap((item): PlayStats[] => {
      const track = cleanTrack(item.track);
      if (!track) return [];
      return [{ ...item, track, skips: 0, days: (item.days ?? []).flatMap((day) => day.length === 2 ? [[day[0], day[1]]] : []) }];
    });
    earlierIndex = undefined;
    ready = true;
    retryDelay = pendingFlushDelay;
    replayPendingPlays();
    publish();
  }).catch(() => {
    if (ready) return;
    loading = undefined;
    retryRead = window.setTimeout(() => {
      retryRead = 0;
      void loadTaste();
    }, nextRetryDelay());
  });
}

function replayPendingPlays(): void {
  for (const play of pendingPlays.splice(0)) recordListening(...play);
}

function nextRetryDelay(): number {
  const delay = retryDelay;
  retryDelay = Math.min(delay * 2, 60_000);
  return delay;
}

const profileLimit = 1 << 20;
const encoder = new TextEncoder();

function snapshot(profile: TasteData): string {
  const serialized = JSON.stringify(profile);
  if (encoder.encode(serialized).length <= profileLimit) return serialized;
  const history = { ...profile, related: [] };
  const withoutRelations = JSON.stringify(history);
  if (encoder.encode(withoutRelations).length <= profileLimit) return withoutRelations;
  const tracks = profile.tracks.map(({ track, ...stats }) => ({
    ...stats, track: { ...track, album_art_url: "", album: "", artist_id: "", album_id: "" },
  }));
  const compact = JSON.stringify({ ...history, tracks });
  if (encoder.encode(compact).length <= profileLimit) return compact;
  const reduced = tracks.map(({ track, ...stats }) => ({
    ...stats, track: { ...track, title: track.title.slice(0, 64), artist: track.artist.slice(0, 64) },
  }));
  const abbreviated = JSON.stringify({ ...history, tracks: reduced });
  if (encoder.encode(abbreviated).length <= profileLimit) return abbreviated;
  return JSON.stringify({ ...history, tracks: reduced.map((row) => ({ ...row, days: [] })) });
}

function save(profile: TasteData): Promise<void> {
  const serialized = snapshot(profile);
  const write = writes.then(() => Music.writeTaste(serialized));
  writes = write.catch(() => {});
  return write;
}

export function flushTaste(): void {
  window.clearTimeout(flushTimer);
  flushTimer = 0;
  if (!dirty || !ready || resetting || exclusions) return;
  dirty = false;
  void save(data).then(() => {
    retryDelay = pendingFlushDelay;
  }, () => {
    dirty = true;
    if (!flushTimer && !resetting) flushTimer = window.setTimeout(flushTaste, nextRetryDelay());
  });
}

function changed(notify: boolean): void {
  dirty = true;
  if (!flushTimer) flushTimer = window.setTimeout(flushTaste, pendingFlushDelay);
  if (notify) publish();
}

export async function clearTaste(): Promise<boolean> {
  await loadTaste();
  if (!ready || exclusions) return false;
  return resetting ??= resetProfile().finally(() => {
    resetting = undefined;
    replayPendingPlays();
    if (dirty && !flushTimer) flushTimer = window.setTimeout(flushTaste, pendingFlushDelay);
  });
}

async function resetProfile(): Promise<boolean> {
  const excluded = data.tracks.filter((entry) => entry.excluded).map(({ track }): PlayStats => ({
    track, seconds: 0, completed: 0, skips: 0, lastPlayed: 0, days: [], excluded: true,
  }));
  const reset: TasteData = { version: 1, tracks: excluded, related: [], earlierThan: Date.now() };
  window.clearTimeout(flushTimer);
  flushTimer = 0;
  try {
    await save(reset);
  } catch {
    return false;
  }
  clearGeneration++;
  dirty = false;
  data = reset;
  earlierTracks = [];
  learnedIndex = undefined;
  earlierIndex = undefined;
  publish();
  return true;
}

function artist(track: Track): string {
  return text(track.artist).replace(/\s+-\s+topic$/i, "").normalize("NFKC").toLowerCase();
}

function recording(track: Track): string {
  const title = text(track.title).replace(/\s*[([]\s*(?:official (?:music )?(?:video|audio)|lyrics?(?: video)?)\s*[)\]]/gi, "").trim().normalize("NFKC").toLowerCase();
  const name = artist(track);
  return title && name && name !== "unknown artist" ? `${title}\u0000${name}` : "";
}

function provider(id: string): string {
  if (!id.includes(":")) return "youtube";
  const name = id.split(":", 1)[0];
  return name === "jiosaavn" ? "saavn" : name;
}

function sameRecording(a: Track, b: Track): boolean {
  if (a.id === b.id) return true;
  const left = trackDurationSeconds(a);
  const right = trackDurationSeconds(b);
  return provider(a.id) !== provider(b.id) && left > 0 && right > 0 && Math.abs(left - right) <= 3 && Boolean(recording(a) && recording(a) === recording(b));
}

function indexTracks<T>(items: T[], getTrack: (item: T) => Track): TrackIndex<T> {
  const byId = new Map<string, T>();
  const byRecording = new Map<string, T[]>();
  for (const item of items) {
    const track = getTrack(item);
    byId.set(track.id, item);
    const name = recording(track);
    if (!name) continue;
    const matches = byRecording.get(name);
    if (matches) matches.push(item);
    else byRecording.set(name, [item]);
  }
  return { byId, byRecording };
}

function findStats(index: TrackIndex<PlayStats>, track: Track): PlayStats | undefined {
  const exact = index.byId.get(track.id);
  if (exact) return exact;
  const similar = index.byRecording.get(recording(track))?.filter((item) => sameRecording(item.track, track));
  return similar?.length === 1 ? similar[0] : undefined;
}

function learnedStats(track: Track): PlayStats | undefined {
  learnedIndex ??= indexTracks(data.tracks, (item) => item.track);
  return findStats(learnedIndex, track);
}

function statsFor(track: Track): PlayStats | undefined {
  const learned = learnedStats(track);
  earlierIndex ??= indexTracks(earlierTracks, (item) => item.track);
  const earlier = findStats(earlierIndex, track);
  if (!learned || !earlier) return learned ?? earlier;
  return {
    ...learned, seconds: learned.seconds + earlier.seconds, completed: learned.completed + earlier.completed,
    lastPlayed: Math.max(learned.lastPlayed, earlier.lastPlayed), days: [...learned.days, ...earlier.days],
  };
}

function allStats(): PlayStats[] {
  return uniqueRecommendations([...data.tracks, ...earlierTracks].map((item) => item.track))
    .map(statsFor).filter((item): item is PlayStats => Boolean(item));
}

function touchTrack(track: Track): PlayStats {
  const existing = learnedStats(track);
  if (existing) {
    if (videoId.test(track.id) && !videoId.test(existing.track.id)) {
      existing.track = track;
      learnedIndex = undefined;
    }
    return existing;
  }
  if (data.tracks.length >= statsLimit) {
    data.tracks.sort((a, b) => Number(Boolean(b.excluded)) - Number(Boolean(a.excluded)) || b.lastPlayed - a.lastPlayed);
    data.tracks.pop();
  }
  const stats = { track, seconds: 0, completed: 0, skips: 0, lastPlayed: 0, days: [] };
  data.tracks.push(stats);
  learnedIndex = undefined;
  return stats;
}

export function recommendationExcluded(track: Track): boolean {
  return learnedStats(track)?.excluded === true;
}

export async function setRecommendationExcluded(item: Track, excluded: boolean): Promise<void> {
  await loadTaste();
  const track = cleanTrack(item);
  if (resetting) await resetting;
  if (!track || !ready) throw new Error("could not update recommendation exclusion");
  const stats = touchTrack(track);
  const previous = stats.excluded;
  stats.excluded = excluded;
  changed(true);
  exclusions++;
  try { await save(data); }
  catch (error) {
    if (stats.excluded === excluded) stats.excluded = previous;
    changed(true);
    throw error;
  } finally {
    exclusions--;
    if (dirty && !flushTimer) flushTimer = window.setTimeout(flushTaste, pendingFlushDelay);
  }
}

export function recordListening(item: Track, seconds: number, outcome: "complete" | "skip" | "partial", checkpoint = false, at = Date.now()): void {
  if (seconds <= 0 && outcome === "partial") return;
  const track = cleanTrack(item);
  if (!track) return;
  if (!ready || resetting) {
    if (pendingPlays.length >= statsLimit) pendingPlays.shift();
    pendingPlays.push([track, seconds, outcome, checkpoint, at]);
    if (!ready) void loadTaste();
    return;
  }
  const stats = touchTrack(track);
  const date = Math.floor(at / dayMs);
  if (seconds > 0) {
    stats.days = stats.days.filter(([day]) => day > date - 31);
    const current = stats.days.find(([day]) => date === day);
    if (current) current[1] += seconds;
    else stats.days.push([date, seconds]);
    stats.seconds += seconds;
  }
  stats.lastPlayed = Math.max(at, stats.lastPlayed);
  if (outcome === "complete") stats.completed++;
  if (outcome === "skip") stats.skips++;
  changed(!checkpoint);
}

export function cachedRelations(id: string): Related | undefined {
  return data.related.find((row) => row.seed === id);
}

export function cacheRelations(id: string, items: Track[]): void {
  if (!ready || resetting || !videoId.test(id)) return;
  const tracks = items.slice(0, 18).map(cleanTrack).filter((track): track is Track => Boolean(track));
  if (!tracks.length) return;
  data.related = [{ seed: id, fetchedAt: Date.now(), tracks }, ...data.related.filter((row) => row.seed !== id)].slice(0, relatedLimit);
  changed(false);
}

export function eligibleTasteTrack(track: Track): boolean {
  const stats = statsFor(track);
  return !stats || (!stats.excluded && (stats.skips < 2 || stats.seconds > 45));
}

export function hasListeningEvidence(track: Track): boolean {
  const stats = statsFor(track);
  return Boolean(stats && (stats.completed > 0 || stats.seconds >= 20));
}

export function uniqueRecommendations(tracks: Track[], omitted: Track[] = []): Track[] {
  const seen = new Set(omitted.map((track) => track.id));
  const versions = new Map<string, Track[]>();
  const add = (track: Track) => {
    const name = recording(track);
    if (name) versions.set(name, [...(versions.get(name) ?? []), track]);
  };
  omitted.forEach(add);
  return tracks.filter((track) => {
    if (!track || !playableId.test(track.id) || !track.title || seen.has(track.id) || versions.get(recording(track))?.some((item) => sameRecording(item, track))) return false;
    seen.add(track.id);
    add(track);
    return true;
  });
}

function artistAffinityKey(track: Track): string {
  const name = artist(track);
  return name === "unknown artist" ? "" : name;
}

function albumAffinityKey(track: Track): string {
  const name = artistAffinityKey(track);
  const album = text(track.album).normalize("NFKC").toLowerCase();
  return name && album && album !== "unknown album" ? `${name}\u0000${album}` : "";
}

function playedRecently(stats: PlayStats, now: number): number {
  return stats.days.reduce((seconds, [day, played]) => now - day * dayMs < 7 * dayMs ? seconds + played : seconds, 0);
}

function trackAffinity(liked: Track[], saved: Track[], now: number) {
  const artists = new Map<string, number>();
  const albums = new Map<string, number>();
  const add = (track: Track, weight: number) => {
    const name = artistAffinityKey(track);
    const album = albumAffinityKey(track);
    if (name) artists.set(name, (artists.get(name) ?? 0) + weight);
    if (album) albums.set(album, (albums.get(album) ?? 0) + weight);
  };
  for (const track of uniqueRecommendations(liked)) if (!recommendationExcluded(track)) add(track, 2);
  for (const track of uniqueRecommendations(saved, liked)) if (!recommendationExcluded(track)) add(track, 0.65);
  for (const stats of allStats()) {
    if (stats.excluded || stats.seconds <= 0 || !eligibleTasteTrack(stats.track)) continue;
    const recent = playedRecently(stats, now);
    const weight = Math.min(3, Math.log1p(stats.seconds / 90) + Math.log1p(stats.completed) * 0.4)
      + Math.min(1.5, Math.log1p(recent / 120));
    add(stats.track, weight);
  }
  return (track: Track) => Math.min(3, Math.log1p(artists.get(artistAffinityKey(track)) ?? 0) * 0.9)
    + Math.min(1.2, Math.log1p(albums.get(albumAffinityKey(track)) ?? 0) * 0.55);
}

export function rankTaste(candidates: Track[], liked: Track[], context: Track[] = [], neutral = false, options: RankingOptions = {}): Track[] {
  const now = Date.now();
  const favorites = indexTracks(neutral ? [] : liked, (track) => track);
  const affinity = neutral ? undefined : trackAffinity(liked, options.saved ?? [], now);
  const contextArtists = new Set(context.map(artistAffinityKey).filter(Boolean));
  return uniqueRecommendations(candidates).map((track, index) => {
    const stats = neutral ? learnedStats(track) : statsFor(track);
    if (stats?.excluded || (!neutral && stats && stats.skips >= 2 && stats.seconds <= 45)) return undefined;
    const isLiked = favorites.byId.has(track.id) || favorites.byRecording.get(recording(track))?.some((item) => sameRecording(track, item));
    const selection = (options.relevance?.get(track.id) ?? 0) + 1 / (1 + index / 12);
    if (neutral) return { track, score: selection };
    const listened = Math.min(5, 1.7 * Math.log1p((stats?.seconds ?? 0) / 60));
    const replayed = Math.min(2, Math.log1p(stats?.completed ?? 0));
    const recent = stats ? Math.min(1.5, Math.log1p(playedRecently(stats, now) / 100)) : 0;
    const skipped = Math.min(10, Math.max(0, (stats?.skips ?? 0) - 1) * 2.5);
    const cooldown = stats?.lastPlayed && stats.seconds > 0 ? Math.max(0, 1 - (now - stats.lastPlayed) / dayMs) * 2 : 0;
    const familiarity = options.discovery ? 0.3 : 1;
    const score = (listened + replayed + recent + (isLiked ? 4 : 0)) * familiarity
      + (affinity?.(track) ?? 0) + (contextArtists.has(artistAffinityKey(track)) ? 1 : 0)
      + selection - skipped - cooldown;
    return { track, score };
  }).filter((item) => item !== undefined).sort((a, b) => b.score - a.score).map(({ track }) => track);
}

export function diversifyTracks(tracks: Track[], limit: number, gap = 3): Track[] {
  const remaining = tracks.map((track) => ({ track, artist: artistAffinityKey(track) }));
  const selected: Track[] = [];
  const recentArtists: string[] = [];
  while (remaining.length && selected.length < limit) {
    const index = remaining.findIndex((item) => !item.artist || !recentArtists.includes(item.artist));
    const [{ track, artist }] = remaining.splice(Math.max(0, index), 1);
    selected.push(track);
    recentArtists.push(artist);
    if (recentArtists.length > gap) recentArtists.shift();
  }
  return selected;
}

export function mostPlayedTracks(): Track[] {
  const now = Date.now();
  return allStats().filter((stats) => eligibleTasteTrack(stats.track)).map((stats) => ({ track: stats.track, score: playedRecently(stats, now) })).filter((item) => item.score > 0)
    .sort((a, b) => b.score - a.score).slice(0, 5).map((item) => item.track);
}

export function rediscoverTracks(): Track[] {
  const now = Date.now();
  return allStats().flatMap((stats) => {
    const recent = stats.days.reduce((seconds, [day, played]) => now - day * dayMs < 30 * dayMs ? seconds + played : seconds, 0);
    const older = stats.seconds - recent;
    return older >= 60 && recent < older / 5 && eligibleTasteTrack(stats.track) ? [{ track: stats.track, older }] : [];
  }).sort((a, b) => b.older - a.older).slice(0, 20).map(({ track }) => track);
}
