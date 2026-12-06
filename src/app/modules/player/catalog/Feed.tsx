import { CatalogCollection } from "./CatalogCollection";
import { cachedMix, loadMix, loadRelatedTracks } from "../shared/relatedTracks";
import { recommendationExcluded } from "../personalization/taste";
import { ExplicitBadge } from "../shared/ExplicitBadge";
import { Classic } from "../../../shared/ui/Classic";
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { ArrowLeft, ChevronLeft, ChevronRight, Clock3, Compass, History, ListPlus, MoreVertical, Play, Radio, Search, Shuffle } from "lucide-react";
import { Playback, type Track } from "../../../mygo";
import { SearchResults } from "../search/SearchResults";
import { Artwork, artworkURL, hasArtworkURL, preloadArtworkSource } from "../../../shared/ui/Artwork";
import { PlayingSpectrum } from "../../../shared/ui/PlayingSpectrum";
import { HomeHeroCarousel } from "./HomeHeroCarousel";
import type { Playlist } from "../library/useLibrary";
import { Tooltip } from "../../../shared/ui/Tooltip";
import { ArtistLinks } from "../shared/ArtistLinks";
import { MarqueeText } from "../../../shared/ui/MarqueeText";
import { extractArtworkTheme, useArtworkTheme } from "../shared/artworkColor";
import { trackDurationLabel } from "../shared/trackDuration";
import { useSongMenu } from "../shared/SongMenu";
import { PlayerAlert } from "../shared/PlayerAlert";

const MORNING_GREETINGS = [
  "Hey, good morning.",
  "Sleep well?",
  "Look who's awake.",
  "Morning, sleepyhead.",
  "What's on your mind?",
  "A little music to wake up?",
];

const AFTERNOON_GREETINGS = [
  "Hey, you’re back.",
  "How's your day been?",
  "Missed your music?",
  "Taking a little break?",
  "There you are.",
  "What are you in the mood for?",
];

const EVENING_GREETINGS = [
  "Hey, how was your day?",
  "You made it through today.",
  "Still awake?",
  "A little time for yourself?",
  "It's been a long day, huh?",
  "Stay for a song or two?",
];

function homeGreeting(now = new Date()) {
  const hour = now.getHours();
  const greetings =
    hour >= 5 && hour < 12 ? MORNING_GREETINGS
      : hour >= 12 && hour < 17 ? AFTERNOON_GREETINGS
        : EVENING_GREETINGS;
  const day = Math.floor((now.getTime() - new Date(now.getFullYear(), 0, 0).getTime()) / 86_400_000);
  return greetings[(day - 1 + greetings.length) % greetings.length];
}

function homeDateLabel(now = new Date()) {
  return now.toLocaleDateString(undefined, { weekday: "long", month: "long", day: "numeric" });
}

function Rows({
  tracks,
  onPlay,
  onArtist,
  onQueue,
  current,
  queue,
  rowRef,
  liked,
  playlists,
  onLike,
  onAdd,
  extra,
  onRemoveTrack,
  edgeFade,
  playing = false,
}: {
  liked: Track[];
  playlists: Playlist[];
  onLike: (track: Track) => void;
  onAdd: (id: string, track: Track) => void;
  tracks: Track[];
  onPlay: (track: Track, queue: Track[]) => void;
  onArtist: (track: Track) => void;
  onQueue: (track: Track) => void;
  current: Track | null;
  queue: Track[];
  rowRef?: RefObject<HTMLDivElement | null>;
  extra?: ReactNode;
  onRemoveTrack?: (id: string) => void;
  edgeFade?: boolean;
  playing?: boolean;
}) {
  const openSongMenu = useSongMenu();
  const [failedIds, setFailedIds] = useState<Set<string>>(() => new Set());
  const [fade, setFade] = useState({ left: false, right: false });
  const handleFail = useCallback((trackId: string) => {
    setFailedIds((prev) => new Set(prev).add(trackId));
    onRemoveTrack?.(trackId);
  }, [onRemoveTrack]);

  useEffect(() => {
    const onFailed = (event: Event) => {
      const detail = (event as CustomEvent).detail;
      const bad = tracks.find((t) => t.album_art_url === detail?.src || artworkURL(t.album_art_url) === detail?.url || artworkURL(t.album_art_url, 288) === detail?.url);
      if (bad) {
        handleFail(bad.id);
      }
    };
    window.addEventListener("wisewave-artwork-failed", onFailed);
    return () => window.removeEventListener("wisewave-artwork-failed", onFailed);
  }, [tracks, handleFail]);

  const validTracks = tracks.filter((track) => track && track.id && hasArtworkURL(track.album_art_url) && !failedIds.has(track.id));

  useEffect(() => {
    if (!edgeFade) {
      setFade({ left: false, right: false });
      return;
    }
    const row = rowRef?.current;
    if (!row) {
      setFade({ left: false, right: false });
      return;
    }
    const update = () => setFade((previous) => { const left = row.scrollLeft > 1; const right = row.scrollLeft + row.clientWidth < row.scrollWidth - 1; return previous.left === left && previous.right === right ? previous : { left, right }; });
    const observer = new ResizeObserver(update);
    observer.observe(row);
    row.addEventListener("scroll", update, { passive: true });
    update();
    return () => {
      observer.disconnect();
      row.removeEventListener("scroll", update);
    };
  }, [edgeFade, rowRef, validTracks.length]);

  return (
    <div className={edgeFade ? `track-row track-row-fade${fade.left ? " fade-left" : ""}${fade.right ? " fade-right" : ""}` : "track-row"} ref={rowRef}>
      {validTracks.map((track) => (
        <article className="track-card" key={track.id} onContextMenu={(event) => openSongMenu(event, track)}>
          <div
            className="track-art-wrap"
            onPointerLeave={(event) => {
              const focused = document.activeElement;
              if (focused instanceof HTMLElement && event.currentTarget.contains(focused)) focused.blur();
            }}
          >
            <Artwork
              className="track-art"
              src={track.album_art_url}
              size={144}
              lazy
              onFail={() => handleFail(track.id)}
            />
            <PlayingSpectrum active={current?.id === track.id} playing={playing} size={32} placement="corner" />
            <Tooltip className="card-queue" label={current ? "Add to queue" : "Play now"}>
              <button
                className="card-action"
                type="button"
                aria-label={current ? `Add ${track.title} to queue` : `Play ${track.title}`}
                onClick={() => (current ? onQueue(track) : onPlay(track, validTracks))}
              >
                <ListPlus size={24} />
              </button>
            </Tooltip>
            <Tooltip className="card-play" label="Play now">
              <button
                className="card-action"
                type="button"
                aria-label={`Play ${track.title} now`}
                onClick={() => onPlay(track, validTracks)}
              >
                <Play size={16} fill="currentColor" />
              </button>
            </Tooltip>
          </div>
          <button className="card-title song-menu-title" type="button" onContextMenu={(event) => openSongMenu(event, track)} onClick={() => onPlay(track, validTracks)}>
            <span className="explicit-title"><ExplicitBadge explicit={track.is_explicit} /><MarqueeText className="track-title">{track.title}</MarqueeText></span>
          </button>
          <MarqueeText className="track-artist" title={track.artist}>
            <ArtistLinks track={track} onOpen={onArtist} />
          </MarqueeText>
        </article>
      ))}
      {extra}
    </div>
  );
}

function chunkTracks(tracks: Track[], size: number) {
  const chunks: Track[][] = [];
  for (let index = 0; index < tracks.length; index += size) chunks.push(tracks.slice(index, index + size));
  return chunks;
}

function QuickPicks({
  tracks,
  onPlay,
  onArtist,
  current,
  playing = false,
}: {
  tracks: Track[];
  onPlay: (track: Track, queue: Track[]) => void;
  onArtist: (track: Track) => void;
  current: Track | null;
  playing?: boolean;
}) {
  const openSongMenu = useSongMenu();
  const rowRef = useRef<HTMLDivElement>(null);
  const [available, setAvailable] = useState({ left: false, right: false });
  const [failedIds, setFailedIds] = useState<Set<string>>(() => new Set());
  const tracksPerColumn = 3;
  const tracksWithArtwork = tracks.filter((track) => track?.id && hasArtworkURL(track.album_art_url) && !failedIds.has(track.id));
  const completeCount = tracksWithArtwork.length - tracksWithArtwork.length % tracksPerColumn;
  const visibleTracks = completeCount ? tracksWithArtwork.slice(0, completeCount) : tracksWithArtwork;
  const columns = chunkTracks(visibleTracks, tracksPerColumn);

  useEffect(() => {
    const row = rowRef.current;
    if (!row) { setAvailable({ left: false, right: false }); return; }
    const update = () => setAvailable((previous) => { const left = row.scrollLeft > 1; const right = row.scrollLeft + row.clientWidth < row.scrollWidth - 1; return previous.left === left && previous.right === right ? previous : { left, right }; });
    const observer = new ResizeObserver(update);
    observer.observe(row);
    row.addEventListener("scroll", update, { passive: true });
    update();
    return () => { observer.disconnect(); row.removeEventListener("scroll", update); };
  }, [visibleTracks.length]);

  const scroll = (direction: number) => rowRef.current?.scrollBy({ left: direction * rowRef.current.clientWidth * 0.8, behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });

  return (
    <section className="feed quick-picks">
      <div className="feed-heading">
        <div className="feed-heading-copy">
          <h2>For You</h2>
          <span>More of what you love</span>
        </div>
        <div className="quick-picks-controls">
          <button className="quick-picks-play" type="button" disabled={!visibleTracks.length} onClick={() => { if (visibleTracks[0]) onPlay(visibleTracks[0], visibleTracks); }}>
            <Play size={16} fill="currentColor" />
            Play all
          </button>
          <div className="row-navigation">
            <button type="button" aria-label="Scroll For You left" disabled={!available.left} onClick={() => scroll(-1)}><ChevronLeft size={20} /></button>
            <button type="button" aria-label="Scroll For You right" disabled={!available.right} onClick={() => scroll(1)}><ChevronRight size={20} /></button>
          </div>
        </div>
      </div>
      {visibleTracks.length ? (
        <div className={`quick-picks-row${available.left ? " fade-left" : ""}${available.right ? " fade-right" : ""}`} ref={rowRef}>
          {columns.map((group, columnIndex) => (
            <div className="quick-picks-column" key={`for-you-${columnIndex}-${group[0]?.id || columnIndex}`}>
              {group.map((track) => (
                <article
                  className="quick-pick-card"
                  key={track.id}
                  role="button"
                  tabIndex={0}
                  aria-label={`Play ${track.title}`}
                  onClick={() => onPlay(track, visibleTracks)}
                  onKeyDown={(event) => {
                    if (event.key === "Enter" || event.key === " ") {
                      event.preventDefault();
                      onPlay(track, visibleTracks);
                    }
                  }}
                  onContextMenu={(event) => openSongMenu(event, track)}
                >
                  <span className="quick-pick-art-wrap">
                    <Artwork className="quick-pick-art" src={track.album_art_url} size={56} lazy onFail={() => setFailedIds((prev) => new Set(prev).add(track.id))} />
                    <PlayingSpectrum active={current?.id === track.id} playing={playing} size={28} />
                    <span className="quick-pick-play-overlay" aria-hidden="true">
                      <Play size={16} fill="currentColor" />
                    </span>
                  </span>
                  <span className="quick-pick-meta">
                    <button
                      className="quick-pick-title song-menu-title"
                      type="button"
                      onClick={(event) => {
                        event.stopPropagation();
                        onPlay(track, visibleTracks);
                      }}
                      onContextMenu={(event) => {
                        event.stopPropagation();
                        openSongMenu(event, track);
                      }}
                    >
                      <span className="explicit-title"><ExplicitBadge explicit={track.is_explicit} /><MarqueeText>{track.title}</MarqueeText></span>
                    </button>
                    <span className="quick-pick-artist" onClick={(event) => event.stopPropagation()} onKeyDown={(event) => event.stopPropagation()}>
                      <MarqueeText title={track.artist}>
                        <ArtistLinks track={track} onOpen={onArtist} />
                      </MarqueeText>
                    </span>
                  </span>
                  <Tooltip label="More">
                    <button
                      className="quick-pick-more"
                      type="button"
                      aria-label={`More options for ${track.title}`}
                      onClick={(event) => {
                        event.stopPropagation();
                        openSongMenu(event, track);
                      }}
                    >
                      <MoreVertical size={18} />
                    </button>
                  </Tooltip>
                </article>
              ))}
            </div>
          ))}
        </div>
      ) : (
        <div className="feed-empty">
          <Radio size={28} />
          <strong>no recommendations yet</strong>
          <span>Listen to or like songs to shape your feed.</span>
        </div>
      )}
    </section>
  );
}

function FeedSection({ title, description, count, children, empty, onNearEnd, noNav, actions }: { title: string; description: string; count: number; children: (ref: RefObject<HTMLDivElement | null>) => ReactNode; empty: ReactNode; onNearEnd?: () => void; noNav?: boolean; actions?: ReactNode }) {
  const rowRef = useRef<HTMLDivElement>(null);
  const [available, setAvailable] = useState({ left: false, right: false });
  useEffect(() => {
    const row = rowRef.current;
    if (!row) { setAvailable({ left: false, right: false }); return; }
    const update = () => {
      if (!noNav) setAvailable((previous) => { const left = row.scrollLeft > 1; const right = row.scrollLeft + row.clientWidth < row.scrollWidth - 1; return previous.left === left && previous.right === right ? previous : { left, right }; });
      if (onNearEnd && row.scrollLeft + row.clientWidth >= row.scrollWidth - 600) {
        onNearEnd();
      }
    };
    const observer = new ResizeObserver(update);
    observer.observe(row);
    row.addEventListener("scroll", update, { passive: true });
    update();
    return () => { observer.disconnect(); row.removeEventListener("scroll", update); };
  }, [count, onNearEnd, noNav]);
  const scroll = (direction: number) => rowRef.current?.scrollBy({ left: direction * rowRef.current.clientWidth * .8, behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
  return <section className="feed"><div className="feed-heading"><div className="feed-heading-copy"><h2>{title}</h2><span>{description}</span></div>{(actions || !noNav) && <div className="feed-heading-actions">{actions}{!noNav && <div className="row-navigation"><button type="button" aria-label={`Scroll ${title} left`} disabled={!available.left} onClick={() => scroll(-1)}><ChevronLeft size={20} /></button><button type="button" aria-label={`Scroll ${title} right`} disabled={!available.right} onClick={() => scroll(1)}><ChevronRight size={20} /></button></div>}</div>}</div>{count ? children(rowRef) : empty}</section>;
}

async function preloadMixTracks(id: string) {
  const tracks = await loadRelatedTracks(id);
  for (const track of tracks.slice(0, 4)) preloadArtworkSource(track.album_art_url, 48);
}

function DailyMix({ track, liked, fallback, privateListening, onBack, onPlay, onArtist, current, playing }: {
  track: Track; liked: Track[]; fallback: Track[]; privateListening: boolean;
  onBack: () => void; onPlay: (track: Track, tracks: Track[], options?: { collection?: boolean }) => void;
  onArtist: (track: { artist: string; artist_id?: string }) => void; current: Track | null; playing: boolean;
}) {
  const [input] = useState(() => ({ track, liked: privateListening ? [] : liked, fallback, privateListening }));
  const [tracks, setTracks] = useState(() => cachedMix(input.track, input.liked, input.fallback, input.privateListening));
  const [retry, setRetry] = useState(0);
  const [error, setError] = useState("");
  const preloadedAudio = useRef(false);
  const ready = Boolean(tracks);
  useEffect(() => {
    if (ready || error) return;
    let active = true;
    void loadMix(input.track, input.liked, input.fallback, input.privateListening, retry > 0).then((loaded) => {
      if (active) setTracks(loaded);
    }).catch(() => { if (active) setError("couldn't load this mix"); });
    return () => { active = false; };
  }, [input, ready, error, retry]);

  const first = tracks?.[0];
  useEffect(() => {
    if (!first || current || playing || privateListening || preloadedAudio.current) return;
    const timer = window.setTimeout(() => {
      preloadedAudio.current = true;
      void Playback.prefetchTrack(first).catch(() => {});
    }, 200);
    return () => window.clearTimeout(timer);
  }, [current, first, playing, privateListening]);

  const id = `mix:${track.id}`;
  return <CatalogCollection kind="playlist" searchContext="mix" id={id} category="Made for you" localData={{ id, title: "Daily Mix", author: "", description: `${track.artist} and more music to get lost in`, artwork_url: track.album_art_url, tracks: tracks ?? [] }} loading={!ready && !error} loadError={error} onRetry={() => { setError(""); setRetry((value) => value + 1); }} onBack={onBack} onPlay={(item, queue) => onPlay(item, queue, { collection: true })} onArtist={onArtist} current={current} playing={playing} />;
}

function FeedContent({ history, popular, forYou, recommendations, privateListening, searchQuery, searchParams, onSearchCategory, onPlay, mix, onMix, onBack, onArtist, onAlbum, onPlaylist, onQueue, current, queue, liked, playlists, onLike, onAdd, playing = false }: { liked: Track[]; playlists: Playlist[]; onLike: (track: Track) => void; onAdd: (id: string, track: Track) => void; onArtist: (track: { artist: string; artist_id?: string }) => void; onAlbum?: (albumId: string) => void; onPlaylist?: (playlistId: string) => void; onQueue: (track: Track) => void; current: Track | null; queue: Track[]; mix: Track | null; onMix: (track: Track | null) => void; onBack: () => void; history: Track[]; popular: Track[]; forYou: Track[]; recommendations: { discover: Track[]; mixSeeds: Track[]; rediscovered: Track[]; loading: boolean }; privateListening: boolean; searchQuery: string; searchParams: string; onSearchCategory: (params: string) => void; onPlay: (track: Track, queue: Track[], options?: { collection?: boolean }) => void; playing?: boolean }) {
  const openSongMenu = useSongMenu();
  const heroTracks = useMemo(() => [...forYou, ...popular.filter((track) => !recommendationExcluded(track))].filter((track, index, items) =>
    hasArtworkURL(track.album_art_url) && items.findIndex((item) => item.id === track.id) === index).slice(0, 24), [forYou, popular]);
  const mixes = useMemo(() => {
    const seen = new Set<string>();
    return recommendations.mixSeeds.filter((track) => {
      const artist = track.artist.trim().toLowerCase();
      if (!hasArtworkURL(track.album_art_url) || seen.has(artist)) return false;
      seen.add(artist);
      return true;
    }).slice(0, 16);
  }, [recommendations.mixSeeds]);
  const [failedMixIds, setFailedMixIds] = useState<Set<string>>(() => new Set());
  const mixArtworkUrls = mixes.map((track) => artworkURL(track.album_art_url, 256)).filter(Boolean).join("\n");
  const mixPreloads = privateListening || searchQuery || mix ? "" : mixes.filter((track) => !failedMixIds.has(track.id) && /^[A-Za-z0-9_-]{11}$/.test(track.id)).slice(0, 3).map((track) => track.id).join(",");
  const mixIntent = useRef(0);

  useEffect(() => {
    if (!mixPreloads) return;
    let active = true;
    const timer = window.setTimeout(() => {
      void (async () => {
        for (const id of mixPreloads.split(",")) {
          if (!active) break;
          await preloadMixTracks(id).catch(() => {});
        }
      })();
    }, 1000);
    return () => { active = false; window.clearTimeout(timer); };
  }, [mixPreloads]);

  useEffect(() => () => window.clearTimeout(mixIntent.current), [privateListening, searchQuery, mix]);

  const preloadOnIntent = (track: Track) => {
    window.clearTimeout(mixIntent.current);
    if (privateListening) return;
    mixIntent.current = window.setTimeout(() => { void preloadMixTracks(track.id).catch(() => {}); }, 150);
  };

  useEffect(() => {
    let active = true;
    const urls = mixArtworkUrls.split("\n").filter(Boolean);
    let index = 0;
    const warm = async () => {
      while (active && index < urls.length) {
        const url = urls[index++];
        await extractArtworkTheme(url);
      }
    };
    const timer = window.setTimeout(() => { void warm(); void warm(); }, 500);
    return () => { active = false; window.clearTimeout(timer); };
  }, [mixArtworkUrls]);

  useEffect(() => {
    const onFailed = (event: Event) => {
      const detail = (event as CustomEvent).detail;
      const bad = mixes.find((t) => t.album_art_url === detail?.src || artworkURL(t.album_art_url) === detail?.url || artworkURL(t.album_art_url, 560) === detail?.url);
      if (bad) {
        setFailedMixIds((prev) => new Set(prev).add(bad.id));
      }
    };
    window.addEventListener("wisewave-artwork-failed", onFailed);
    return () => window.removeEventListener("wisewave-artwork-failed", onFailed);
  }, [mixes]);


  const [missingArt, setMissingArt] = useState<Set<string>>(() => new Set());
  const discoverTracks = useMemo(() => recommendations.discover.filter((track) =>
    !missingArt.has(track.id) && hasArtworkURL(track.album_art_url)), [recommendations.discover, missingArt]);
  const discoverLoading = recommendations.loading;
  const removeDiscoverTrack = useCallback((id: string) => setMissingArt((previous) => new Set([...previous, id])), []);

  if (searchQuery) return <SearchResults query={searchQuery} params={searchParams} onCategory={onSearchCategory} current={current} playing={playing} onPlay={onPlay} onArtist={onArtist} onAlbum={onAlbum || (() => {})} onPlaylist={onPlaylist || (() => {})} />;
  if (mix) return <DailyMix key={`${mix.id}:${privateListening}`} track={mix} liked={liked} fallback={privateListening ? popular : forYou} privateListening={privateListening} onBack={onBack} onPlay={onPlay} onArtist={onArtist} current={current} playing={playing} />;

  return <>
    <div className="home-hero-wrap">
      <header className="home-hero-greeting">
        <h2 className="home-hero-hello">{homeGreeting()}</h2>
        <p className="home-hero-date">{homeDateLabel()}</p>
      </header>
      <HomeHeroCarousel tracks={heroTracks} onPlay={onPlay} current={current} playing={playing} />
    </div>
    <FeedSection
      title="Discover"
      description="A mix shaped around your listening"
      count={discoverTracks.length}
      actions={
        <button
          className="quick-picks-play"
          type="button"
          disabled={!discoverTracks.length}
          onClick={() => {
            const playable = discoverTracks.filter((track) => track?.id && hasArtworkURL(track.album_art_url));
            if (playable[0]) onPlay(playable[0], playable, { collection: true });
          }}
        >
          <Play size={16} fill="currentColor" />
          Play all
        </button>
      }
      empty={
        discoverLoading ? (
          <div className="feed-empty" role="status">
            <Classic />
            <strong>Finding music to discover…</strong>
          </div>
        ) : (
          <div className="feed-empty">
            <Compass size={28} />
            <strong>nothing to discover yet</strong>
            <span>play a few songs to get started</span>
          </div>
        )
      }
    >
      {(ref) => (
        <Rows
          liked={liked}
          playlists={playlists}
          onLike={onLike}
          onAdd={onAdd}
          onArtist={onArtist}
          onQueue={onQueue}
          current={current}
          queue={queue}
          tracks={discoverTracks}
          onPlay={onPlay}
          rowRef={ref}
          onRemoveTrack={removeDiscoverTrack}
          edgeFade
          playing={playing}
          extra={
            discoverLoading ? (
              <div
                className="track-card"
                style={{
                  width: 160,
                  flex: "0 0 160px",
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "center",
                  minHeight: 160,
                  opacity: 0.6,
                }}
              >
                <Classic />
              </div>
            ) : null
          }
        />
      )}
    </FeedSection>
    <FeedSection title="Recents" description="Your latest listens" count={history.length} empty={<div className="feed-empty"><History size={28} /><strong>nothing here yet</strong><span>songs you listen to will show up here</span></div>}>{(ref) => <Rows liked={liked} playlists={playlists} onLike={onLike} onAdd={onAdd} onArtist={onArtist} onQueue={onQueue} current={current} queue={queue} tracks={history} onPlay={onPlay} rowRef={ref} playing={playing} />}</FeedSection>
    {recommendations.rediscovered.length > 0 && <FeedSection title="Forgotten Favorites" description="Songs worth coming back to" count={recommendations.rediscovered.length} empty={null}>
      {(ref) => <Rows liked={liked} playlists={playlists} onLike={onLike} onAdd={onAdd} onArtist={onArtist} onQueue={onQueue} current={current} queue={queue} tracks={recommendations.rediscovered} onPlay={onPlay} rowRef={ref} playing={playing} />}
    </FeedSection>}
    <FeedSection title="Daily Mix" description="A fresh mix of your favorites" count={mixes.length} empty={<div className="feed-empty"><Radio size={28} /><strong>no mixes yet</strong><span>listen to a few songs to get your daily mix</span></div>}>{(ref) => {
      const visibleMixes = mixes.filter((track) => hasArtworkURL(track.album_art_url) && !failedMixIds.has(track.id));
      const pages = chunkTracks(visibleMixes, 8);
      return (
        <div className="daily-mix-row" ref={ref}>
          {pages.map((page, pageIndex) => (
            <div className="daily-mix-grid" key={`daily-mix-page-${pageIndex}`}>
              {page.map((track, index) => (
                <button className="mix-card" key={track.id} type="button" onClick={() => onMix(track)} onPointerEnter={() => preloadOnIntent(track)} onPointerLeave={() => window.clearTimeout(mixIntent.current)} onFocus={() => preloadOnIntent(track)} onBlur={() => window.clearTimeout(mixIntent.current)}>
                  <Artwork src={track.album_art_url} size={280} lazy onFail={() => setFailedMixIds((prev) => new Set(prev).add(track.id))} />
                  <span>Daily Mix {pageIndex * 8 + index + 1}</span>
                </button>
              ))}
            </div>
          ))}
        </div>
      );
    }}</FeedSection>
    <QuickPicks tracks={forYou} onPlay={onPlay} onArtist={onArtist} current={current} playing={playing} />
  </>;
}

type FeedProps = Parameters<typeof FeedContent>[0];
const MemoizedFeed = memo(FeedContent);

export function Feed(props: FeedProps) {
  const latest = useRef(props);
  useLayoutEffect(() => { latest.current = props; });
  const actions = useMemo(() => ({
    onPlay: (...args: Parameters<FeedProps["onPlay"]>) => latest.current.onPlay(...args),
    onArtist: (...args: Parameters<FeedProps["onArtist"]>) => latest.current.onArtist(...args),
    onAlbum: (id: string) => latest.current.onAlbum?.(id),
    onPlaylist: (id: string) => latest.current.onPlaylist?.(id),
    onQueue: (track: Track) => latest.current.onQueue(track),
    onLike: (track: Track) => latest.current.onLike(track),
    onAdd: (id: string, track: Track) => latest.current.onAdd(id, track),
    onMix: (track: Track | null) => latest.current.onMix(track),
    onBack: () => latest.current.onBack(),
    onSearchCategory: (params: string) => latest.current.onSearchCategory(params),
  }), []);
  return <MemoizedFeed {...props} {...actions} onAlbum={props.onAlbum ? actions.onAlbum : undefined} onPlaylist={props.onPlaylist ? actions.onPlaylist : undefined} />;
}
