import { ExplicitBadge } from "../shared/ExplicitBadge";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { ArrowLeft, Play, Radio, Shuffle } from "lucide-react";
import { Music, type ArtistDetail, type Track } from "../../../mygo";
import { Artwork } from "../../../shared/ui/Artwork";
import { PlayingSpectrum } from "../../../shared/ui/PlayingSpectrum";
import { Classic } from "../../../shared/ui/Classic";
import { MarqueeText } from "../../../shared/ui/MarqueeText";
import { ArtistLinks } from "../shared/ArtistLinks";
import { PlayerAlert } from "../shared/PlayerAlert";
import { trackDurationLabel } from "../shared/trackDuration";
import { useSongMenu } from "../shared/SongMenu";

const artistCache = new Map<string, { value: ArtistDetail; expires: number }>();
const artistRequests = new Map<string, Promise<ArtistDetail>>();
const normalizeArtistName = (name: string) => name.normalize("NFKC").trim().replace(/\s+/g, " ").toLowerCase();
const artistKey = (id: string, name: string) => `${id}\n${normalizeArtistName(name)}`;

export class ArtistNotFoundError extends Error {
  constructor() {
    super("couldn't find this artist");
  }
}

async function requestArtist(id: string) {
  const result = await Music.artist(id);
  if (!result) throw new Error("couldn't load this artist");
  return result;
}

async function resolveArtist(id: string, name: string) {
  let idError: unknown;
  if (id) {
    try {
      return await requestArtist(id);
    } catch (error) {
      idError = error;
    }
  }
  const normalizedName = normalizeArtistName(name);
  if (!normalizedName) throw idError ?? new ArtistNotFoundError();
  const matches = await Music.artists(name.trim());
  const match = matches.find((item) => item.id && item.id !== id && normalizeArtistName(item.name) === normalizedName);
  if (!match) throw idError ?? new ArtistNotFoundError();
  return requestArtist(match.id);
}

function cachedArtist(key: string) {
  const entry = artistCache.get(key);
  if (!entry || entry.expires <= Date.now()) { artistCache.delete(key); return null; }
  return entry.value;
}

export function loadArtist(id: string, name: string): Promise<ArtistDetail> {
  const key = artistKey(id, name);
  const cached = cachedArtist(key);
  if (cached) return Promise.resolve(cached);
  const pending = artistRequests.get(key);
  if (pending) return pending;
  const request = resolveArtist(id, name).then((result) => {
    if (!result.releases_incomplete) {
      if (artistCache.size >= 24) artistCache.delete(artistCache.keys().next().value!);
      artistCache.set(key, { value: result, expires: Date.now() + 10 * 60_000 });
    }
    return result;
  }).finally(() => artistRequests.delete(key));
  artistRequests.set(key, request);
  return request;
}

export function Artist({ id, name, onBack, onPlay, onArtist, onAlbum, current = null, playing = false }: {
  id: string; name: string; onBack: () => void;
  onPlay: (track: Track, tracks: Track[], options?: { collection?: boolean }) => void;
  onArtist: (track: Track) => void; onAlbum: (id: string) => void;
  current?: Track | null; playing?: boolean;
}) {
  const openSongMenu = useSongMenu();
  const [artist, setArtist] = useState<ArtistDetail | null>(() => cachedArtist(artistKey(id, name)));
  const [loading, setLoading] = useState(() => !cachedArtist(artistKey(id, name)));
  const [error, setError] = useState("");
  const [expanded, setExpanded] = useState(false);
  const [descriptionOverflowing, setDescriptionOverflowing] = useState(false);
  const [descriptionTop, setDescriptionTop] = useState(0);
  const contentRef = useRef<HTMLDivElement>(null);
  const biographyRef = useRef<HTMLParagraphElement>(null);
  const [showAll, setShowAll] = useState(false);
  const [retry, setRetry] = useState(0);
  const [bannerFailed, setBannerFailed] = useState(false);
  const [bannerLoaded, setBannerLoaded] = useState(false);
  const [mixLoading, setMixLoading] = useState(false);
  const [mixError, setMixError] = useState("");
  const mixRequest = useRef(0);

  useEffect(() => {
    let active = true;
    const cached = cachedArtist(artistKey(id, name));
    setLoading(!cached); setError(""); setArtist(cached); setExpanded(false); setDescriptionOverflowing(false);
    setShowAll(false); setBannerFailed(false); setBannerLoaded(false); setMixLoading(false); setMixError("");
    void loadArtist(id, name).then((result) => { if (active) setArtist(result); }).catch((reason: unknown) => {
      if (active) setError(reason instanceof ArtistNotFoundError ? reason.message : "couldn't load this artist");
    }).finally(() => { if (active) setLoading(false); });
    return () => { active = false; mixRequest.current++; };
  }, [id, name, retry]);

  useLayoutEffect(() => {
    const element = biographyRef.current;
    if (!element) {
      setDescriptionOverflowing(false);
      return;
    }
    if (expanded) return;
    const measure = () => setDescriptionOverflowing(element.scrollHeight > element.clientHeight + 1);
    measure();
    const frame = window.requestAnimationFrame(measure);
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => {
      window.cancelAnimationFrame(frame);
      observer.disconnect();
    };
  }, [artist?.description, expanded, loading]);

  const tracks = artist?.tracks || [];
  const visible = showAll ? tracks : tracks.slice(0, 20);
  const play = (track: Track, list: Track[]) => {
    mixRequest.current++; setMixLoading(false);
    onPlay(track, list);
  };
  const shuffle = () => {
    const shuffled = [...tracks];
    for (let i = shuffled.length - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [shuffled[i], shuffled[j]] = [shuffled[j], shuffled[i]]; }
    if (shuffled.length) play(shuffled[0], shuffled);
  };
  const startMix = async () => {
    if (!tracks.length || mixLoading) return;
    const request = ++mixRequest.current;
    const seed = tracks[0];
    setMixLoading(true); setMixError("");
    try {
      const related = await Music.related(seed.id);
      if (request === mixRequest.current) onPlay(seed, [seed, ...related.filter((track) => track.id !== seed.id)], { collection: true });
    } catch { if (request === mixRequest.current) setMixError("couldn't load this artist mix. try again"); }
    finally { if (request === mixRequest.current) setMixLoading(false); }
  };
  const banner = artist?.banner_url;
  const backButton = <button className="artist-back" type="button" aria-label="Back from artist" onClick={onBack}><ArrowLeft size={20} /></button>;

  if (loading || error || !artist) return <div className="artist-page artist-page-status">
    {backButton}
    {loading ? <p className="feed-message loading-state" role="status"><Classic />loading artist…</p> : <><PlayerAlert reportSource="catalog" message={error} onDismiss={() => {}} action={{ label: "retry", onClick: () => setRetry((value) => value + 1) }} /><button className="artist-secondary" type="button" onClick={() => setRetry((value) => value + 1)}>try again</button></>}
  </div>;

  return <div className="artist-page">
    <header className="artist-hero" style={expanded ? { paddingTop: descriptionTop, alignItems: "flex-start" } : undefined}>
      {banner && !bannerFailed && !bannerLoaded && <div className="artist-banner-loading" role="status" aria-label="loading artist banner" />}
      {banner && !bannerFailed && <img className={`artist-banner ${bannerLoaded ? "loaded" : ""}`} onLoad={() => setBannerLoaded(true)} fetchPriority="high" decoding="async" src={banner} alt="" referrerPolicy="no-referrer" onError={() => setBannerFailed(true)} />}
      {backButton}
      <div className="artist-hero-content" ref={contentRef}>
        <h1>{artist.name}</h1>
        {artist.description && <div className="artist-biography"><p ref={biographyRef} className={expanded ? "expanded" : ""}>{artist.description}</p>{descriptionOverflowing && <button type="button" aria-expanded={expanded} onClick={() => { if (!expanded && contentRef.current) setDescriptionTop(contentRef.current.offsetTop); setExpanded(!expanded); }}>{expanded ? "Less" : "More"}</button>}</div>}
        <div className="artist-hero-actions">
          <button type="button" disabled={!tracks.length} onClick={shuffle}><Shuffle size={21} />Shuffle</button>
          <button type="button" disabled={!tracks.length || mixLoading} aria-busy={mixLoading} onClick={() => { void startMix(); }}>{mixLoading ? <Classic /> : <Radio size={21} />}Mix</button>
        </div>
        <PlayerAlert reportSource="catalog" message={mixError} onDismiss={() => setMixError("")} />
      </div>
    </header>
    <div className="artist-catalog">
      <section aria-labelledby="catalog-songs">
        <div className="artist-section-heading"><h2 id="catalog-songs">Top songs</h2><span>{tracks.length} songs</span></div>
        {tracks.length ? <div className="artist-top-list">{visible.map((track, index) => <div className="catalog-song" key={track.id} onContextMenu={(event) => openSongMenu(event, track)} onClick={(event) => { if (event.target instanceof Element && event.target.closest("button, .artist-links")) return; play(track, tracks); }}>
          <span className="catalog-song-number">{index + 1}</span>
          <button className="catalog-song-cover" type="button" aria-label={`Play ${track.title}`} onClick={() => play(track, tracks)}><Artwork src={track.album_art_url} size={48} lazy /><PlayingSpectrum active={current?.id === track.id} playing={playing} size={28} /><span><Play size={16} fill="currentColor" /></span></button>
          <div className="catalog-song-info"><button className="song-menu-title" type="button" onContextMenu={(event) => openSongMenu(event, track)} onClick={() => play(track, tracks)}><MarqueeText>{track.title}</MarqueeText></button><MarqueeText><ArtistLinks track={track} onOpen={onArtist} /></MarqueeText></div>
          <span className="catalog-song-duration"><ExplicitBadge explicit={track.is_explicit} /><span>{trackDurationLabel(track)}</span></span>
        </div>)}</div> : <p className="feed-message">no songs for this artist yet</p>}
        {tracks.length > 20 && <button className="artist-show-all" type="button" aria-expanded={showAll} onClick={() => setShowAll(!showAll)}>{showAll ? "Show less" : `Show all ${tracks.length} songs`}</button>}
      </section>
      <section className="artist-releases" aria-labelledby="artist-releases">
        <div className="artist-section-heading"><h2 id="artist-releases">Releases</h2></div>
        {artist.albums?.length ? <div className="artist-album-grid">{artist.albums.map((album) => <button type="button" className="artist-album" key={album.id} onClick={() => onAlbum(album.id)}>
          <span className="artist-album-cover"><Artwork src={album.artwork_url} size={192} lazy /><span><Play size={22} fill="currentColor" /></span></span>
          <MarqueeText>{album.title}</MarqueeText><small>{[album.year, album.release_type].filter(Boolean).join(" - ")}</small>
        </button>)}</div> : !artist.releases_incomplete && <p className="feed-message">no releases for this artist yet</p>}
        {artist.releases_incomplete && <button className="artist-show-all" type="button" onClick={() => setRetry((count) => count + 1)}>couldn’t load all releases. try again</button>}
      </section>
    </div>
  </div>;
}
