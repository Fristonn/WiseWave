import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { Check, ChevronDown, ListMusic, Play } from "lucide-react";
import { Music, type SearchEntry, type SearchGroup, type SearchPage, type Track } from "../../../mygo";
import { Artwork } from "../../../shared/ui/Artwork";
import { PlayingSpectrum } from "../../../shared/ui/PlayingSpectrum";
import { MarqueeText } from "../../../shared/ui/MarqueeText";
import { ExplicitBadge } from "../shared/ExplicitBadge";
import { trackDurationLabel } from "../shared/trackDuration";
import { useSongMenu } from "../shared/SongMenu";
import { PlayerAlert } from "../shared/PlayerAlert";
import { SearchSkeleton } from "./SearchSkeleton";
import { ArtistLinks } from "../shared/ArtistLinks";
import { searchSubtitle } from "./SearchTrackMetadata";
import { loadSearchPage, peekSearchPage, searchPageKey } from "./searchCache";

interface SearchResultsProps {
  query: string;
  params: string;
  onCategory: (params: string) => void;
  current: Track | null;
  playing?: boolean;
  onPlay: (track: Track, tracks: Track[]) => void;
  onArtist: (artist: { artist: string; artist_id?: string }) => void;
  onAlbum: (albumId: string) => void;
  onPlaylist: (playlistId: string) => void;
}

type LoadedPage = { key: string; page: SearchPage | null; error: string };

const searchSectionLabels = {
  tracks: "Tracks",
  albums: "Albums",
  artists: "Artists",
  playlists: "Playlists",
  podcasts: "Podcasts",
  other: "Other results",
} as const;

type SearchSection = keyof typeof searchSectionLabels;

function searchSection(entry: SearchEntry): SearchSection {
  if (entry.kind === "artist") return "artists";
  if (entry.kind === "playlist") return "playlists";
  if (entry.kind === "album") return "albums";
  if (entry.kind === "podcast" || entry.kind === "episode") return "podcasts";
  if (entry.track || entry.kind === "track" || entry.kind === "video") return "tracks";
  return "other";
}

function searchEntryKey(entry: SearchEntry) {
  const section = searchSection(entry);
  return JSON.stringify([section, section === "other" ? entry.kind : "", entry.track?.id || entry.id]);
}

function groupSearchResults(groups: SearchGroup[], top?: SearchEntry) {
  const sections: Record<SearchSection, SearchEntry[]> = {
    tracks: [], albums: [], artists: [], playlists: [], podcasts: [], other: [],
  };
  const seen = new Set(top ? [searchEntryKey(top)] : []);
  for (const group of groups) {
    for (const entry of group.items) {
      const key = searchEntryKey(entry);
      if (seen.has(key)) continue;
      seen.add(key);
      sections[searchSection(entry)].push(entry);
    }
  }
  return (Object.keys(sections) as SearchSection[])
    .filter((section) => sections[section].length > 0)
    .map((section) => ({ id: section, title: searchSectionLabels[section], items: sections[section] }));
}

function appendSearchPage(page: SearchPage, next: SearchPage): SearchPage {
  const groups = [...(page.groups || [])];
  const seen = new Set(groups.flatMap((group) => group.items.map(searchEntryKey)));
  if (page.top) seen.add(searchEntryKey(page.top));
  for (const group of next.groups || []) {
    const items = group.items.filter((item) => {
      const key = searchEntryKey(item);
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
    if (!items.length) continue;
    const previous = groups.at(-1);
    if (previous && (!group.title || previous.title === group.title)) {
      groups[groups.length - 1] = { ...previous, items: [...previous.items, ...items] };
    } else {
      groups.push({ ...group, items });
    }
  }
  return { ...page, groups, continuation: next.continuation === page.continuation ? undefined : next.continuation };
}

export function SearchResults({ query, params, onCategory, current, playing = false, onPlay, onArtist, onAlbum, onPlaylist }: SearchResultsProps) {
  const openSongMenu = useSongMenu();
  const [loaded, setLoaded] = useState<LoadedPage | null>(null);
  const [unfiltered, setUnfiltered] = useState<LoadedPage | null>(null);
  const [loadingMore, setLoadingMore] = useState("");
  const [filtersOpen, setFiltersOpen] = useState(false);
  const filterRef = useRef<HTMLDivElement>(null);
  const filterButtonRef = useRef<HTMLButtonElement>(null);
  const key = searchPageKey(query, params);
  const currentKey = useRef("");
  currentKey.current = key;
  const baseKey = searchPageKey(query, "");
  const selected = loaded?.key === key ? loaded : null;
  const page = selected?.page ?? peekSearchPage(query, params);
  const error = selected?.error || "";
  const base = (unfiltered?.key === baseKey ? unfiltered.page : null) ?? peekSearchPage(query, "");
  const filters = [{ label: "All", params: "" }, ...(base?.filters || page?.filters || []).filter((filter) => filter.label && filter.params)];

  useEffect(() => {
    let active = true;
    void loadSearchPage(query, params).then((page) => {
      if (active) setLoaded({ key, page, error: "" });
    }).catch(() => {
      if (active) setLoaded({ key, page: null, error: "couldn't search right now. try again" });
    });
    return () => { active = false; };
  }, [query, params, key]);

  useEffect(() => {
    if (!params) return;
    let active = true;
    void loadSearchPage(query, "").then((page) => {
      if (active) setUnfiltered({ key: baseKey, page, error: "" });
    }).catch(() => {});
    return () => { active = false; };
  }, [query, params, baseKey]);

  useEffect(() => {
    if (!filtersOpen) return;
    const dismiss = (event: PointerEvent) => {
      if (!filterRef.current?.contains(event.target as Node)) setFiltersOpen(false);
    };
    const escape = (event: globalThis.KeyboardEvent) => {
      if (event.key !== "Escape") return;
      setFiltersOpen(false);
      filterButtonRef.current?.focus();
    };
    window.addEventListener("pointerdown", dismiss);
    window.addEventListener("keydown", escape);
    return () => {
      window.removeEventListener("pointerdown", dismiss);
      window.removeEventListener("keydown", escape);
    };
  }, [filtersOpen]);

  const top = page?.top;
  const groups = useMemo(() => groupSearchResults(page?.groups || [], top), [page?.groups, top]);
  const tracks = useMemo(() => {
    const tracks: Track[] = [];
    const seen = new Set<string>();
    const add = (track?: Track) => {
      if (!track || seen.has(track.id)) return;
      seen.add(track.id);
      tracks.push(track);
    };
    add(top?.track);
    for (const group of groups) for (const entry of group.items) add(entry.track);
    return tracks;
  }, [groups, top]);

  const loadMore = () => {
    const continuation = page?.continuation;
    if (!page || !continuation || loadingMore === key) return;
    setLoadingMore(key);
    void Music.searchPage(query, params, continuation).then((next) => {
      if (!next) throw new Error("invalid continuation search response");
      if (currentKey.current === key) setLoaded({ key, page: appendSearchPage(page, next), error: "" });
    }).catch(() => {
      if (currentKey.current === key) setLoaded({ key, page, error: "couldn't load more results. try again" });
    }).finally(() => setLoadingMore((pending) => pending === key ? "" : pending));
  };

  const openEntry = (entry: SearchEntry) => {
    if (entry.track) onPlay(entry.track, tracks);
    else if (entry.kind === "artist") onArtist({ artist: entry.title, artist_id: entry.id });
    else if (entry.kind === "album") onAlbum(entry.id);
    else if (entry.kind === "playlist") onPlaylist(entry.id);
    else if (entry.url) window.open(entry.url, "_blank", "noopener,noreferrer");
  };
  const activateEntry = (event: KeyboardEvent<HTMLElement>, entry: SearchEntry) => {
    if (event.target !== event.currentTarget || (event.key !== "Enter" && event.key !== " ")) return;
    event.preventDefault();
    openEntry(entry);
  };
  const renderEntry = (entry: SearchEntry, best: boolean) => {
    const track = entry.track;
    const subtitle = track && entry.kind !== "episode"
      ? <ArtistLinks track={track} onOpen={onArtist} />
      : searchSubtitle(entry.subtitle, entry.kind);
    const playable = Boolean(track);
    const active = Boolean(track && current?.id === track.id);
    const action = playable ? `Play ${entry.title}` : `Open ${entry.title}`;
    if (best) {
      return (
        <div className="search-best-match" role="button" tabIndex={0} aria-label={action} onClick={() => openEntry(entry)} onKeyDown={(event) => activateEntry(event, entry)} onContextMenu={track ? (event) => openSongMenu(event, track) : undefined}>
          <div className="search-best-match-cover">
            <Artwork src={entry.artwork_url} size={80} />
            {track && <><PlayingSpectrum active={active} playing={playing} size={32} /><span className="search-best-match-play"><Play size={24} fill="currentColor" /></span></>}
          </div>
          <div className="search-best-match-info">
            <span className="search-best-match-title"><span className="explicit-title"><ExplicitBadge explicit={track?.is_explicit} /><MarqueeText>{entry.title}</MarqueeText></span></span>
            <span className="search-best-match-artist">{subtitle}</span>
          </div>
        </div>
      );
    }
    if (track) {
      return (
        <div className={`search-track-row${active ? " playing" : ""}`}>
          <div role="button" tabIndex={0} aria-label={action} className="search-track-play-btn" onClick={() => onPlay(track, tracks)} onKeyDown={(event) => activateEntry(event, entry)}>
            <div className="search-track-artwork">
              <Artwork src={entry.artwork_url} size={48} lazy />
              <PlayingSpectrum active={active} playing={playing} size={28} />
              <span className="search-track-play-icon"><Play size={18} fill="currentColor" /></span>
            </div>
            <div className="search-track-details">
              <span className="search-track-title song-menu-title" onContextMenu={(event) => openSongMenu(event, track)}><span className="explicit-title"><ExplicitBadge explicit={track.is_explicit} /><MarqueeText>{entry.title}</MarqueeText></span></span>
              <span className="search-track-artist"><MarqueeText>{subtitle}</MarqueeText></span>
            </div>
            <span className="search-track-duration">{trackDurationLabel(track, "")}</span>
          </div>
        </div>
      );
    }
    const clickable = Boolean(entry.url) || ["artist", "album", "playlist"].includes(entry.kind);
    const artworkClass = ["artist", "album", "playlist"].includes(entry.kind) ? ` ${entry.kind}-artwork` : "";
    return (
      <div className="search-catalog-row" role={clickable ? "button" : undefined} tabIndex={clickable ? 0 : undefined} aria-label={clickable ? action : undefined} onClick={clickable ? () => openEntry(entry) : undefined} onKeyDown={clickable ? (event) => activateEntry(event, entry) : undefined}>
        <div className={`search-catalog-artwork${artworkClass}`}>
          {entry.artwork_url || entry.kind !== "playlist" ? <Artwork src={entry.artwork_url} size={56} lazy allowNonSquare={entry.kind === "artist"} /> : <div className="search-catalog-placeholder"><ListMusic size={26} /></div>}
        </div>
        <div className="search-catalog-details">
          <span className="search-catalog-title"><MarqueeText>{entry.title}</MarqueeText></span>
          {subtitle && <span className="search-catalog-subtitle">{subtitle}</span>}
        </div>
      </div>
    );
  };

  return (
    <div className="search-results-page">
      <div className="search-results-header">
        <h3 className="search-section-title">{page?.top ? "Best match" : "Search results"}</h3>
        <div className="search-filter" ref={filterRef}>
          <button ref={filterButtonRef} type="button" className="search-filter-trigger" aria-label="Search category" aria-expanded={filtersOpen} aria-controls="search-filter-options" onClick={() => setFiltersOpen((open) => !open)}>
            <span>{filters.find((filter) => (filter.params || "") === params)?.label || "All"}</span><ChevronDown size={15} className={filtersOpen ? "open" : ""} />
          </button>
          {filtersOpen && <div id="search-filter-options" className="search-filter-menu dropdown-surface player-scroll" role="group" aria-label="Search category">
            {filters.map((filter) => {
              const filterParams = filter.params || "";
              const selected = params === filterParams;
              return <button key={filterParams} type="button" className="search-filter-option" aria-pressed={selected} onClick={() => { onCategory(filterParams); setFiltersOpen(false); filterButtonRef.current?.focus(); }}><span>{filter.label}</span>{selected && <Check size={15} aria-hidden="true" />}</button>;
            })}
          </div>}
        </div>
      </div>
      <PlayerAlert reportSource="search" message={error} onDismiss={() => {}} />
      {!page && !error ? <SearchSkeleton /> : null}
      {page && !top && groups.length === 0 && !error ? <div className="search-results-empty"><h3>no matches</h3><p>Try a different track, artist, album or playlist.</p></div> : null}
      {page && (
        <div className="search-results-content">
          {top && <div className="search-section">{renderEntry(top, true)}</div>}
          {groups.map((group) => (
            <section className="search-section" key={group.id} aria-labelledby={`search-section-${group.id}`}>
              <h3 className="search-section-title" id={`search-section-${group.id}`}>{group.title}</h3>
              <div className="search-catalog-list">
                {group.items.map((entry) => <div key={searchEntryKey(entry)}>{renderEntry(entry, false)}</div>)}
              </div>
            </section>
          ))}
          {page.continuation && (
            <button type="button" className="surface-btn search-load-more" disabled={loadingMore === key} aria-busy={loadingMore === key} onClick={loadMore}>
              {loadingMore === key ? "loading…" : "Load more"}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
