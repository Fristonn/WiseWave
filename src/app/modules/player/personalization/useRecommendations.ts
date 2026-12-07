import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import type { Track } from "../../../mygo";
import { loadRelatedTracks } from "../shared/relatedTracks";
import { cacheRelations, cachedRelations, diversifyTracks, eligibleTasteTrack, hasListeningEvidence, loadTaste, mostPlayedTracks, rankTaste, recommendationExcluded, rediscoverTracks, subscribeTaste, tasteGeneration, tasteVersion, uniqueRecommendations } from "./taste";

type RecommendationInputs = { history: Track[]; liked: Track[]; saved: Track[]; popular: Track[]; privateListening: boolean };
const youtubeID = /^[A-Za-z0-9_-]{11}$/;
const noTracks: Track[] = [];

function dailyOrder(items: Track[]): Track[] {
  const date = new Date().toDateString();
  const order = (track: Track) => [...date + track.id].reduce((hash, character) => Math.imul(hash ^ character.charCodeAt(0), 0x01000193), 0x811c9dc5) >>> 0;
  return items.map((track) => ({ track, order: order(track) })).sort((a, b) => a.order - b.order).map(({ track }) => track);
}

function relatedEvidence(groups: Track[][]) {
  const evidence = new Map<string, { matches: number; quality: number }>();
  for (const tracks of groups) {
    for (const [position, track] of uniqueRecommendations(tracks).slice(0, 18).entries()) {
      const quality = 1 / (1 + position / 5);
      const previous = evidence.get(track.id);
      evidence.set(track.id, { matches: (previous?.matches ?? 0) + 1, quality: Math.max(previous?.quality ?? 0, quality) });
    }
  }
  return new Map([...evidence].map(([id, { matches, quality }]) => [id, 1.25 + 2.5 * quality + Math.min(2, Math.log2(matches))]));
}

export function useRecommendations({ history, liked, saved, popular, privateListening }: RecommendationInputs) {
  const revision = useSyncExternalStore(subscribeTaste, tasteVersion);
  const [relations, setRelations] = useState<Map<string, Track[]>>(() => new Map());
  const [loading, setLoading] = useState(false);
  const generation = useRef(0);

  useEffect(() => {
    const timer = window.setTimeout(() => { void loadTaste(); }, 250);
    return () => { window.clearTimeout(timer); };
  }, []);

  const recentTop = useMemo(() => privateListening ? noTracks : mostPlayedTracks(), [privateListening, revision]);
  const rediscovered = useMemo(() => privateListening ? noTracks : rediscoverTracks(), [privateListening, revision]);
  const seeds = useMemo(() => {
    if (privateListening) return noTracks;
    const eligible = (track: Track) => youtubeID.test(track.id) && eligibleTasteTrack(track);
    const favoriteSeeds = diversifyTracks(dailyOrder(uniqueRecommendations(liked).filter(eligible)), 5);
    const savedSeeds = diversifyTracks(dailyOrder(uniqueRecommendations(saved, liked).filter(eligible)), 3);
    const listeningSeeds = diversifyTracks(uniqueRecommendations([...recentTop, ...history]).filter(eligible), 5);
    return diversifyTracks(uniqueRecommendations([
      ...listeningSeeds.slice(0, 2), ...favoriteSeeds, ...savedSeeds, ...listeningSeeds.slice(2), ...rediscovered.filter(eligible).slice(0, 2),
    ]), 12);
  }, [history, recentTop, rediscovered, saved, liked, privateListening, revision]);
  const ids = seeds.map((track) => track.id).join(",");
  const profile = tasteGeneration();

  useEffect(() => {
    const run = ++generation.current;
    if (!ids) { setLoading(false); setRelations(new Map()); return; }
    let active = true;
    const selected = ids.split(",");
    const timer = window.setTimeout(() => {
      if (!active) return;
      setLoading(true);
      void loadTaste().then(async () => {
        if (!active || run !== generation.current) return;
        const found = new Map<string, Track[]>();
        let cursor = 0;
        const worker = async () => {
          while (active && cursor < selected.length) {
            const seed = selected[cursor++];
            try {
              const tracks = await loadRelatedTracks(seed);
              if (!active || run !== generation.current) return;
              if (!tracks.length) continue;
              found.set(seed, tracks);
              const cached = cachedRelations(seed);
              if (profile === tasteGeneration() && (!cached || Date.now() - cached.fetchedAt >= 7 * 86_400_000) && tracks !== cached?.tracks) {
                cacheRelations(seed, tracks);
              }
              if (found.size === 1 || found.size === 6) setRelations(new Map(found));
            } catch {}
          }
        };
        await Promise.all([worker(), worker()]);
        if (active && run === generation.current) setRelations(found);
      }).finally(() => { if (active && run === generation.current) setLoading(false); });
    }, 450);
    return () => { active = false; window.clearTimeout(timer); };
  }, [ids, profile]);

  const recommendations = useMemo(() => {
    if (privateListening) {
      const neutral = popular.filter((track) => !recommendationExcluded(track));
      return { quickPicks: neutral.slice(0, 20), discover: neutral.slice(0, 24), mixSeeds: neutral.slice(0, 12) };
    }
    const related = (track: Track) => relations.get(track.id) ?? cachedRelations(track.id)?.tracks ?? noTracks;
    const known = uniqueRecommendations([...liked, ...history, ...saved, ...recentTop, ...rediscovered]);
    const groups = seeds.map(related);
    const evidence = relatedEvidence(groups);
    const relatedTracks = groups.flatMap((tracks) => tracks.slice(0, 18));
    const discoveryPool = uniqueRecommendations([...relatedTracks, ...popular], known)
      .filter((track) => !hasListeningEvidence(track));
    const discover = diversifyTracks(rankTaste(discoveryPool, liked, [], false, { saved, relevance: evidence, discovery: true }), 30);
    const pickPool = [...rediscovered.slice(0, 8), ...known, ...discover.slice(0, 20), ...popular];
    const quickPicks = diversifyTracks(rankTaste(pickPool, liked, recentTop, false, { saved, relevance: evidence }), 20, 2);
    const mixSeeds = diversifyTracks(rankTaste([...known, ...popular], liked, [], false, { saved }), 48);
    return { quickPicks, discover, mixSeeds };
  }, [seeds, relations, liked, history, saved, popular, rediscovered, recentTop, privateListening, revision]);

  return { ...recommendations, rediscovered, loading };
}
