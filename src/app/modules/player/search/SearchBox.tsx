import { ExplicitBadge } from "../shared/ExplicitBadge";
import { useEffect, useRef, useState } from "react";
import { History, Play, Search, X } from "lucide-react";
import { Music, type CatalogAlbum, type CatalogArtist, type CatalogPlaylist, type PlaylistDetail, type Track } from "../../../mygo";
import { Artwork } from "../../../shared/ui/Artwork";
import { MarqueeText } from "../../../shared/ui/MarqueeText";
import { useSongMenu } from "../shared/SongMenu";
import { SearchTrackMetadata } from "./SearchTrackMetadata";
import { PlayerAlert } from "../shared/PlayerAlert";
import { loadSearchSuggest, peekSearchSuggest } from "./searchCache";
import { SearchSkeleton } from "./SearchSkeleton";

const storageKey = "wisewave-search-history";
const historyCleared = "wisewave-search-history-cleared";

export function clearSearchHistory() {
  try {
    localStorage.removeItem(storageKey);
  } catch {
    return false;
  }
  window.dispatchEvent(new Event(historyCleared));
  return true;
}

function parseMusicLink(value: string): URL | null {
  try {
    const url = new URL(value.replaceAll("\\&", "&"));
    const host = url.hostname.toLowerCase().replace(/^www\./, "");
    if (url.protocol !== "https:" || url.username || url.password || url.port) return null;
    switch (host) {
      case "music.youtube.com": {
        const isTrack = /^\/watch\/?$/.test(url.pathname) && /^[A-Za-z0-9_-]{11}$/.test(url.searchParams.get("v") || "");
        return isTrack || youtubePlaylistID(url) ? url : null;
      }
      case "open.spotify.com": return /^(?:\/intl-[a-z-]+)?\/track\/[A-Za-z0-9]{22}\/?$/i.test(url.pathname) ? url : null;
      case "gaana.com": return /^\/song\/[^/]+\/?$/.test(url.pathname) ? url : null;
      case "jiosaavn.com": return /^\/song\/[^/]+\/[^/]+\/?$/.test(url.pathname) ? url : null;
      default: return null;
    }
  } catch { return null; }
}

function youtubePlaylistID(url: URL): string | undefined {
  if (url.hostname.replace(/^www\./, "") !== "music.youtube.com" || !/^\/playlist\/?$/.test(url.pathname)) return;
  const id = url.searchParams.get("list") || "";
  if (id.length <= 160 && /^(?:PL|VL|RD|OLAK5uy_)[A-Za-z0-9_-]+$/.test(id)) return id;
}

function linkStartPosition(link: URL): number | undefined {
  if (link.hostname.replace(/^www\./, "") !== "music.youtube.com") return;
  const match = /^(\d+)s?$/.exec(link.searchParams.get("t") || "");
  if (!match) return;
  const seconds = Number(match[1]);
  if (seconds > 0 && seconds <= 86400) return seconds;
}

type LinkLookup = { href: string; track?: Track; playlist?: PlaylistDetail; pending?: boolean; failed?: boolean };

function loadHistory(): string[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(storageKey) || "[]");
    return Array.isArray(saved)
      ? saved.filter((item): item is string => typeof item === "string").slice(0, 15)
      : [];
  } catch {
    return [];
  }
}

function DeleteHistoryIcon() {
  return (
    <svg aria-hidden="true" width="17" height="17" fill="currentColor" viewBox="0 0 18 18">
      <path d="M14.25 2.25h-3V1.5a.75.75 0 00-.75-.75h-3a.75.75 0 00-.75.75v.75h-3a1.5 1.5 0 00-1.5 1.5h13.5a1.5 1.5 0 00-1.5-1.5Zm-9.75 12v-9H3v9a3 3 0 003 3h6a3 3 0 003-3v-9h-1.5v9a1.5 1.5 0 01-1.5 1.5H6a1.5 1.5 0 01-1.5-1.5ZM7.5 6a.75.75 0 00-.75.75v6a.75.75 0 101.5 0v-6A.75.75 0 007.5 6Zm3 0a.75.75 0 00-.75.75v6a.75.75 0 101.5 0v-6A.75.75 0 0010.5 6Z" />
    </svg>
  );
}

export function SearchBox({
  query,
  onChange,
  onCommit,
  onSelect,
  onArtist,
  onAlbum,
  onPlaylist,
}: {
  query: string;
  onChange: (query: string) => void;
  onCommit: (save: (query: string) => void) => void;
  onSelect: (track: Track, tracks: Track[], options?: { startPosition?: number }) => void;
  onArtist?: (artist: { artist: string; artist_id?: string }) => void;
  onAlbum?: (id: string) => void;
  onPlaylist?: (id: string, preview?: PlaylistDetail) => void;
}) {
  const openSongMenu = useSongMenu();
  const [history, setHistory] = useState(loadHistory);
  const [draft, setDraft] = useState(query);
  const [suggestions, setSuggestions] = useState<string[]>([]);
  const [preview, setPreview] = useState<Track[]>([]);
  const [subtitles, setSubtitles] = useState<Record<string, string>>({});
  const [artists, setArtists] = useState<CatalogArtist[]>([]);
  const [albums, setAlbums] = useState<CatalogAlbum[]>([]);
  const [playlists, setPlaylists] = useState<CatalogPlaylist[]>([]);
  const [searching, setSearching] = useState(false);
  const [failed, setFailed] = useState(false);
  const [open, setOpen] = useState(false);
  const [selected, setSelected] = useState(-1);
  const [linkLookup, setLinkLookup] = useState<LinkLookup | null>(null);
  const [linkRetry, setLinkRetry] = useState(0);
  const container = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const spotifyPlaybackRequest = useRef<AbortController | null>(null);
  const musicLink = parseMusicLink(draft.trim());
  const linkHref = musicLink?.href;
  const playlistID = musicLink ? youtubePlaylistID(musicLink) : undefined;
  const isLink = Boolean(musicLink);
  const currentLink = linkLookup?.href === linkHref ? linkLookup : null;
  const linkedTrack = currentLink?.track;
  const linkedPlaylist = currentLink?.playlist;
  const isSearching = isLink ? !currentLink || currentLink.pending === true : searching;
  const hasFailed = isLink ? currentLink?.failed === true : failed;

  useEffect(() => { setDraft(query); }, [query]);
  useEffect(() => () => spotifyPlaybackRequest.current?.abort(), [draft]);
  useEffect(() => {
    if (open || !spotifyPlaybackRequest.current) return;
    spotifyPlaybackRequest.current.abort();
    setLinkLookup((current) => current?.track ? { href: current.href, track: current.track } : null);
  }, [open]);
  useEffect(() => {
    if (!open || !linkHref || linkedTrack || linkedPlaylist) return;
    let active = true;
    const timer = window.setTimeout(() => {
      setLinkLookup(null);
      const lookup = playlistID
        ? Music.playlist(playlistID).then((playlist) => playlist && { href: linkHref, playlist })
        : Music.lookupLink(linkHref).then((track) => track && { href: linkHref, track });
      void lookup.then((result) => {
        if (!active) return;
        if (!result) throw new Error("Music link returned no result");
        setLinkLookup(result);
        setSelected(0);
      }).catch(() => {
        if (active) setLinkLookup({ href: linkHref, failed: true });
      });
    }, 180);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [open, draft, linkHref, playlistID, linkedTrack, linkedPlaylist, linkRetry]);
  useEffect(() => {
    const clear = () => { setHistory([]); setSelected(-1); };
    window.addEventListener(historyCleared, clear);
    return () => window.removeEventListener(historyCleared, clear);
  }, []);

  const update = (items: string[]) => {
    setHistory(items);
    try {
      localStorage.setItem(storageKey, JSON.stringify(items));
    } catch {}
  };

  const save = (value: string) => {
    const term = value.trim().replace(/\s+/g, " ");
    if (term.length < 2 || /^(https?:\/\/|www\.)/i.test(term)) return;
    update([term, ...history.filter((item) => item.toLowerCase() !== term.toLowerCase())].slice(0, 15));
  };

  useEffect(() => {
    onCommit(save);
  });

  useEffect(() => {
    const close = (event: PointerEvent) => {
      if (!container.current?.contains(event.target as Node)) {
        setOpen(false);
        setSelected(-1);
      }
    };
    const escape = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setOpen(false);
        setSelected(-1);
      }
    };
    const blur = () => {
      setOpen(false);
      setSelected(-1);
      if (document.activeElement === input.current) input.current?.blur();
    };
    window.addEventListener("pointerdown", close, true);
    window.addEventListener("keydown", escape);
    window.addEventListener("blur", blur);
    return () => {
      window.removeEventListener("pointerdown", close, true);
      window.removeEventListener("keydown", escape);
      window.removeEventListener("blur", blur);
    };
  }, []);

  useEffect(() => {
    const trimmed = draft.trim();
    const cached = open && trimmed && !isLink ? peekSearchSuggest(trimmed) : null;
    setSuggestions((cached?.suggestions || []).slice(0, 6));
    setPreview(cached?.tracks || []);
    setSubtitles(Object.fromEntries((cached?.trackSubtitles || []).map(({ trackId, subtitle }) => [trackId, subtitle])));
    setArtists(cached?.artists || []);
    setAlbums(cached?.albums || []);
    setPlaylists(cached?.playlists || []);
    setSelected(-1);
    setFailed(false);
    setSearching(Boolean(open && trimmed && !isLink && !cached));
    if (!open || !trimmed || isLink || cached) return;
    let active = true;
    const timer = window.setTimeout(() => {
      void loadSearchSuggest(trimmed).then((entry) => {
        if (!active) return;
        setSuggestions((entry.suggestions || []).slice(0, 6));
        setPreview(entry.tracks || []);
        setSubtitles(Object.fromEntries((entry.trackSubtitles || []).map(({ trackId, subtitle }) => [trackId, subtitle])));
        setArtists(entry.artists || []);
        setAlbums(entry.albums || []);
        setPlaylists(entry.playlists || []);
        setSelected(-1);
      }).catch(() => {
        if (active) setFailed(true);
      }).finally(() => {
        if (active) setSearching(false);
      });
    }, 180);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [draft, open, isLink]);

  const showHistory = open && !draft.trim();
  const showSuggestions = open && Boolean(draft.trim()) && (!isLink || isSearching || hasFailed || Boolean(linkedTrack || linkedPlaylist));
  const showPanel = open && (showSuggestions || (!draft.trim() && history.length > 0));

  const suggestionItems = isLink ? [] : suggestions;
  const previewItems = isLink ? (linkedTrack ? [linkedTrack] : []) : preview.slice(0, 15);
  const artistItems = isLink ? [] : artists;
  const playlistItems = isLink ? (linkedPlaylist ? [linkedPlaylist] : []) : playlists;
  const albumItems = isLink ? [] : albums;

  const count = showHistory ? history.length : suggestionItems.length + previewItems.length + artistItems.length + playlistItems.length + albumItems.length;
  const activeIndex = selected >= 0 && selected < count ? selected : -1;

  useEffect(() => {
    if (showPanel && activeIndex >= 0) {
      list.current?.querySelector<HTMLElement>(`[data-search-index="${activeIndex}"]`)?.scrollIntoView({ block: "nearest" });
    }
  }, [activeIndex, showPanel]);

  const commitQuery = (term: string) => {
    const trimmed = term.trim();
    if (!trimmed) return;
    save(trimmed);
    setDraft(trimmed);
    onChange(trimmed);
    setOpen(false);
    setSelected(-1);
    input.current?.blur();
  };

  const selectTrack = (track: Track, link?: URL) => {
    if (!link) save(draft);
    onSelect(track, link ? [track] : preview, link ? { startPosition: linkStartPosition(link) } : undefined);
    setOpen(false);
    setSelected(-1);
    if (link) input.current?.blur();
  };

  const playSpotifyLink = (link: URL, spotifyTrack: Track) => {
    spotifyPlaybackRequest.current?.abort();
    const request = new AbortController();
    spotifyPlaybackRequest.current = request;
    setLinkLookup({ href: link.href, track: spotifyTrack, pending: true });
    void Music.resolveLink(link.href).then((track) => {
      if (request.signal.aborted) return;
      if (!track) throw new Error("Song link returned no track");
      setLinkLookup({ href: link.href, track: spotifyTrack });
      selectTrack(track, link);
    }).catch(() => {
      if (!request.signal.aborted) setLinkLookup({ href: link.href, track: spotifyTrack, failed: true });
    }).finally(() => {
      if (spotifyPlaybackRequest.current === request) spotifyPlaybackRequest.current = null;
    });
  };

  const selectPreview = (track: Track) => {
    if (isSearching && musicLink) return;
    if (musicLink && track.id.startsWith("spotify:")) playSpotifyLink(musicLink, track);
    else selectTrack(track, musicLink || undefined);
  };

  const selectPlaylist = (playlist: CatalogPlaylist) => {
    onPlaylist?.(playlist.id, linkedPlaylist?.id === playlist.id ? linkedPlaylist : undefined);
    setOpen(false);
    setSelected(-1);
    if (linkedPlaylist) input.current?.blur();
  };

  return (
    <div
      className="search-box"
      ref={container}
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) {
          setOpen(false);
          setSelected(-1);
        }
      }}
    >
      <form
        className={`search ${showPanel ? "search-expanded" : ""}`}
        onClick={(event) => {
          if (event.target instanceof Element && event.target.closest("button")) return;
          input.current?.focus();
          setOpen(true);
        }}
        onSubmit={(event) => {
          event.preventDefault();
          if (musicLink) {
            if (!open) setOpen(true);
            else if (linkedTrack) selectPreview(linkedTrack);
            else if (linkedPlaylist) selectPlaylist(linkedPlaylist);
            else if (hasFailed) {
              setLinkLookup(null);
              setLinkRetry((value) => value + 1);
            }
          } else if (showHistory && activeIndex >= 0 && activeIndex < history.length) {
            commitQuery(history[activeIndex]);
          } else if (showSuggestions && activeIndex >= 0 && activeIndex < suggestionItems.length) {
            commitQuery(suggestionItems[activeIndex]);
          } else if (showSuggestions && activeIndex >= suggestionItems.length && activeIndex < suggestionItems.length + previewItems.length) {
            selectPreview(previewItems[activeIndex - suggestionItems.length]);
          } else if (showSuggestions && activeIndex >= suggestionItems.length + previewItems.length && activeIndex < suggestionItems.length + previewItems.length + artistItems.length) {
            const artist = artistItems[activeIndex - suggestionItems.length - previewItems.length];
            if (artist) onArtist?.({ artist: artist.name, artist_id: artist.id });
            setOpen(false);
            setSelected(-1);
          } else if (showSuggestions && activeIndex >= suggestionItems.length + previewItems.length + artistItems.length && activeIndex < suggestionItems.length + previewItems.length + artistItems.length + playlistItems.length) {
            selectPlaylist(playlistItems[activeIndex - suggestionItems.length - previewItems.length - artistItems.length]);
          } else if (showSuggestions && activeIndex >= 0 && albumItems[activeIndex - suggestionItems.length - previewItems.length - artistItems.length - playlistItems.length]) {
            onAlbum?.(albumItems[activeIndex - suggestionItems.length - previewItems.length - artistItems.length - playlistItems.length].id);
            setOpen(false);
            setSelected(-1);
          } else if (draft.trim()) {
            commitQuery(draft);
          }
        }}
      >
        <Search size={19} />
        <input
          ref={input}
          aria-label="Search songs, artists, albums"
          aria-expanded={showPanel}
          aria-controls={showPanel ? "search-history" : undefined}
          aria-haspopup="listbox"
          aria-activedescendant={showPanel && activeIndex >= 0 ? `search-option-${activeIndex}` : undefined}
          role="combobox"
          type="search"
          autoComplete="off"
          placeholder="Search songs, artists, albums"
          value={draft}
          onFocus={(event) => { if (event.relatedTarget) setOpen(true); }}
          onChange={(event) => {
            spotifyPlaybackRequest.current?.abort();
            setLinkLookup(null);
            setSelected(-1);
            setOpen(true);
            setDraft(event.target.value);
          }}
          onKeyDown={(event) => {
            if (event.key === "Escape") {
              event.preventDefault();
              setOpen(false);
              setSelected(-1);
              input.current?.blur();
            } else if (count > 0 && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
              event.preventDefault();
              setOpen(true);
              setSelected((index) =>
                event.key === "ArrowDown"
                  ? (index + 1) % count
                  : (index <= 0 ? count - 1 : index - 1)
              );
            }
          }}
        />
        {!draft && (
          <span className="search-shortcut" aria-hidden="true">
            <kbd>Ctrl</kbd>
            <kbd>K</kbd>
          </span>
        )}
        {draft && (
          <button
            className="search-clear"
            type="button"
            aria-label="Clear search"
            onPointerDown={(event) => event.preventDefault()}
            onClick={() => {
              input.current?.focus();
              setLinkLookup(null);
              setDraft("");
              if (query) onChange("");
              setOpen(true);
              setSelected(-1);
            }}
          >
            <X size={16} />
          </button>
        )}
      </form>
      {showPanel && (
        <div className="search-history dropdown-surface">
          <div
            ref={list}
            id="search-history"
            role="listbox"
            aria-label={showHistory ? "Recent searches" : playlistID ? "Playlist link result" : isLink ? "Song link result" : "Search suggestions"}
            aria-busy={isSearching || undefined}
          >
            {showHistory ? (
              <div className="search-dropdown-section">
                <div className="search-dropdown-header">
                  <span>Recent searches</span>
                  <button
                    type="button"
                    className="search-dropdown-clear"
                    onPointerDown={(e) => e.preventDefault()}
                    onClick={() => {
                      update([]);
                      setSelected(-1);
                      setOpen(false);
                    }}
                  >
                    Clear all
                  </button>
                </div>
                {history.map((item, index) => (
                  <div
                    className={`search-history-row ${activeIndex === index ? "selected" : ""}`}
                    key={`${item}-${index}`}
                    id={`search-option-${index}`}
                    data-search-index={index}
                    role="option"
                    aria-selected={activeIndex === index}
                    onPointerMove={() => setSelected(index)}
                  >
                    <button
                      type="button"
                      className="search-history-select"
                      onPointerDown={(event) => event.preventDefault()}
                      onClick={() => commitQuery(item)}
                    >
                      <span className="search-history-icon">
                        <History size={17} />
                      </span>
                      <MarqueeText>{item}</MarqueeText>
                    </button>
                    <button
                      type="button"
                      className="search-history-delete"
                      aria-label={`Delete ${item} from recent searches`}
                      onPointerDown={(event) => event.preventDefault()}
                      onClick={() => {
                        update(history.filter((entry) => entry !== item));
                        setSelected(-1);
                        input.current?.focus();
                      }}
                    >
                      <DeleteHistoryIcon />
                    </button>
                  </div>
                ))}
              </div>
            ) : (
              <div className="search-dropdown-section">
                {isSearching && !suggestionItems.length && !artistItems.length && !previewItems.length && !playlistItems.length && !albumItems.length && (
                  <SearchSkeleton />
                )}
                {suggestionItems.length > 0 && <div className="search-dropdown-header">Suggestions</div>}
                {suggestionItems.map((item, index) => (
                  <div
                    className={`search-history-row ${activeIndex === index ? "selected" : ""}`}
                    key={`${item}-${index}`}
                    id={`search-option-${index}`}
                    data-search-index={index}
                    role="option"
                    aria-selected={activeIndex === index}
                    onPointerMove={() => setSelected(index)}
                  >
                    <button
                      type="button"
                      className="search-history-select"
                      onPointerDown={(event) => event.preventDefault()}
                      onClick={() => commitQuery(item)}
                    >
                      <span className="search-history-icon">
                        <Search size={17} />
                      </span>
                      <MarqueeText>{item}</MarqueeText>
                    </button>
                  </div>
                ))}
                {previewItems.length > 0 && <div className="search-dropdown-header">Tracks</div>}
                {previewItems.map((track, index) => {
                  const optionIndex = suggestionItems.length + index;
                  return (
                    <div
                      className={`search-result ${activeIndex === optionIndex ? "selected" : ""}`}
                      key={track.id}
                      id={`search-option-${optionIndex}`}
                      data-search-index={optionIndex}
                      role="option"
                      aria-selected={activeIndex === optionIndex}
                      onPointerMove={() => setSelected(optionIndex)}
                    >
                      <div role="button" tabIndex={0} aria-label={`Play ${track.title}`} aria-disabled={(isLink && isSearching) || undefined} className="search-result-select" onPointerDown={(event) => event.preventDefault()} onClick={() => selectPreview(track)} onKeyDown={(event) => { if (event.target === event.currentTarget && (event.key === "Enter" || event.key === " ")) { event.preventDefault(); selectPreview(track); } }}>
                        <span className="search-result-cover"><Artwork src={track.album_art_url} size={48} /><span className="quick-pick-play-overlay" aria-hidden="true"><Play size={16} fill="currentColor" /></span></span>
                        <span className="search-result-info">
                          <strong className="song-menu-title" onContextMenu={(event) => openSongMenu(event, track)}><span className="explicit-title"><ExplicitBadge explicit={track.is_explicit} /><MarqueeText>{track.title}</MarqueeText></span></strong>
                          <span className="search-result-artist"><MarqueeText><SearchTrackMetadata track={track} subtitle={subtitles[track.id]} onArtist={(artist) => { onArtist?.(artist); setOpen(false); setSelected(-1); }} /></MarqueeText></span>
                        </span>
                      </div>
                    </div>
                  );
                })}
                {artistItems.length > 0 && <div className="search-dropdown-header">Artists</div>}
                {artistItems.map((artist, index) => {
                  const optionIndex = suggestionItems.length + previewItems.length + index;
                  return <div className={`search-result search-artist ${activeIndex === optionIndex ? "selected" : ""}`} key={artist.id} id={`search-option-${optionIndex}`} data-search-index={optionIndex} role="option" aria-selected={activeIndex === optionIndex} onPointerMove={() => setSelected(optionIndex)}>
                    <button type="button" className="search-result-select" onPointerDown={(event) => event.preventDefault()} onClick={() => { onArtist?.({ artist: artist.name, artist_id: artist.id }); setOpen(false); setSelected(-1); }}>
                      <span className="search-artist-cover"><Artwork src={artist.artwork_url} size={48} placeholder="user" allowNonSquare /></span>
                      <span className="search-result-info"><strong><MarqueeText>{artist.name}</MarqueeText></strong><small>Artist</small></span>
                    </button>
                  </div>;
                })}
                {playlistItems.length > 0 && <div className="search-dropdown-header">Playlists</div>}
                {playlistItems.map((item, index) => {
                  const optionIndex = suggestionItems.length + previewItems.length + artistItems.length + index;
                  return <div className={`search-result ${activeIndex === optionIndex ? "selected" : ""}`} key={item.id} id={`search-option-${optionIndex}`} data-search-index={optionIndex} role="option" aria-selected={activeIndex === optionIndex} onPointerMove={() => setSelected(optionIndex)}>
                    <button type="button" className="search-result-select" onPointerDown={(event) => event.preventDefault()} onClick={() => selectPlaylist(item)}>
                      <span className="search-result-cover"><Artwork src={item.artwork_url} size={48} /></span><span className="search-result-info"><strong><MarqueeText>{item.title}</MarqueeText></strong><small><MarqueeText>{item.author || "Playlist"}</MarqueeText></small></span>
                    </button>
                  </div>;
                })}
                {albumItems.length > 0 && <div className="search-dropdown-header">Albums</div>}
                {albumItems.map((item, index) => {
                  const optionIndex = suggestionItems.length + previewItems.length + artistItems.length + playlistItems.length + index;
                  return <div className={`search-result ${activeIndex === optionIndex ? "selected" : ""}`} key={item.id} id={`search-option-${optionIndex}`} data-search-index={optionIndex} role="option" aria-selected={activeIndex === optionIndex} onPointerMove={() => setSelected(optionIndex)}>
                    <button type="button" className="search-result-select" onPointerDown={(event) => event.preventDefault()} onClick={() => { onAlbum?.(item.id); setOpen(false); setSelected(-1); }}>
                      <span className="search-result-cover"><Artwork src={item.artwork_url} size={48} /></span><span className="search-result-info"><strong><MarqueeText>{item.title}</MarqueeText></strong><small><MarqueeText>{item.artist || "Album"}</MarqueeText></small></span>
                    </button>
                  </div>;
                })}
                <PlayerAlert reportSource="search" message={!isSearching && hasFailed ? (linkedTrack ? "couldn't play this song" : playlistID ? "couldn't load this playlist" : isLink ? "couldn't open this song link" : "couldn't search right now. try again") : ""} onDismiss={() => {}} />
                {!isSearching && !suggestionItems.length && !artistItems.length && !previewItems.length && !playlistItems.length && !albumItems.length && (
                  !hasFailed && <p className="search-dropdown-message">no results found</p>
                )}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
