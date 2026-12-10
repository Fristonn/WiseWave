import type { Track } from "../../../mygo";
import { loadRelatedTracks, supportsRelatedTracks } from "../shared/relatedTracks";
import { eligibleTasteTrack, rankTaste } from "../personalization/taste";

export type RecommendationBucket = { seed: string; tracks: Track[] };

function normalized(value: string): string {
  return value.normalize("NFKC").toLocaleLowerCase().replace(/[^\p{L}\p{M}\p{N}]+/gu, " ").trim();
}

function artistKey(track: Track): string {
  return track.artist_id || normalized(track.artist.replace(/\s*-\s*Topic$/i, ""));
}

function songKey(track: Track): string {
  const title = normalized(track.title.replace(/\s*[([]\s*(?:official (?:music )?(?:video|audio)|lyrics?(?: video)?)\s*[)\]]/gi, ""));
  const artist = normalized(track.artist.replace(/\s*-\s*Topic$/i, ""));
  return title && artist ? `${title}\u0000${artist}` : "";
}

export function recommendationSeeds(tracks: Track[], refresh: number): string {
  const unique = new Map(tracks.filter((track) => supportsRelatedTracks(track.id)).map((track) => [track.id, track]));
  const groups = new Map<string, Track[]>();
  for (const track of unique.values()) {
    const key = artistKey(track) || track.id;
    groups.set(key, [...(groups.get(key) ?? []), track]);
  }
  const rankedArtists = [...groups.values()].sort((a, b) => b.length - a.length);
  const start = rankedArtists.length > 5 ? refresh % rankedArtists.length : 0;
  const artists = [...rankedArtists.slice(start), ...rankedArtists.slice(0, start)];
  const seeds: string[] = [];
  const counts = new Map<Track[], number>();
  while (seeds.length < Math.min(5, unique.size)) {
    const unrepresented = artists.find((items) => !counts.has(items));
    const group = unrepresented ?? artists.filter((items) => (counts.get(items) ?? 0) < items.length)
      .sort((a, b) => b.length / (1 + (counts.get(b) ?? 0)) - a.length / (1 + (counts.get(a) ?? 0)))[0];
    if (!group) break;
    const count = counts.get(group) ?? 0;
    const offset = Math.floor(group.length / 2) + refresh;
    const track = group[(offset + count) % group.length];
    seeds.push(track.id);
    counts.set(group, count + 1);
  }
  return seeds.join(",");
}

export async function loadRecommendationBuckets(seeds: string[], fresh: boolean) {
  const results = await Promise.allSettled(seeds.map(async (seed) => ({ seed, tracks: await loadRelatedTracks(seed, fresh) })));
  const buckets = results.flatMap((result) => result.status === "fulfilled" && result.value.tracks.length ? [result.value] : []);
  return { buckets, failed: !buckets.length && results.some((result) => result.status === "rejected") };
}

export function recommendedTracks(buckets: RecommendationBucket[], playlist: Track[], excluded: ReadonlySet<string>, limit: number, previous: Track[] = []): Track[] {
  if (limit <= 0) return [];
  const previousIds = new Set(previous.map((track) => track.id));
  const savedSongs = new Set([...playlist, ...previous].map(songKey).filter(Boolean));
  for (const bucket of buckets) {
    for (const track of bucket.tracks) {
      if (excluded.has(track.id)) {
        const identity = songKey(track);
        if (identity) savedSongs.add(identity);
      }
    }
  }
  const artists = new Set(playlist.map(artistKey).filter(Boolean));
  const candidates = new Map<string, { track: Track; seeds: Set<string>; quality: number; order: number }>();
  const identities = new Map<string, string>();
  for (const bucket of buckets) {
    for (const [index, track] of bucket.tracks.slice(0, 30).entries()) {
      const identity = songKey(track);
      if (!/^[A-Za-z0-9_-]{11}$/.test(track.id) || !track.title.trim() || excluded.has(track.id) || previousIds.has(track.id) || (identity && savedSongs.has(identity)) || !eligibleTasteTrack(track)) continue;
      const key = identities.get(track.id) || identity || track.id;
      identities.set(track.id, key);
      const quality = 1 / (1 + index / 5);
      const previous = candidates.get(key);
      if (previous) {
        previous.seeds.add(bucket.seed);
        if (quality > previous.quality) {
          previous.track = track;
          previous.quality = quality;
        }
      } else candidates.set(key, { track, seeds: new Set([bucket.seed]), quality, order: candidates.size });
    }
  }
  const score = (candidate: { track: Track; seeds: Set<string>; quality: number }) =>
    candidate.quality + 0.35 * Math.log2(candidate.seeds.size) + (artists.has(artistKey(candidate.track)) ? 0.1 : 0);
  const rankedBySource = [...candidates.values()].sort((a, b) => score(b) - score(a) || a.order - b.order);
  const ranked = rankTaste(rankedBySource.map(({ track }) => track), [], playlist).map((track) => ({ track }));
  const selected: Track[] = [];
  const selectedArtists = new Map<string, number>();
  while (ranked.length && selected.length < limit) {
    const index = ranked.findIndex(({ track }) => {
      const artist = artistKey(track);
      return !artist || (selectedArtists.get(artist) ?? 0) < 2;
    });
    if (index < 0) break;
    const [{ track }] = ranked.splice(index, 1);
    selected.push(track);
    const artist = artistKey(track);
    if (artist) selectedArtists.set(artist, (selectedArtists.get(artist) ?? 0) + 1);
  }
  return [...selected, ...ranked.map(({ track }) => track)].slice(0, limit);
}
