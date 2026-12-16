import { WindowCaption } from "./shared/WindowCaption";
import { lazy, memo, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ChevronLeft, ChevronRight, LockKeyhole, LockKeyholeOpen, PanelLeft, PanelRight, Play } from "lucide-react";
import { HomeIcon } from "../../shared/ui/icons";
import { IslandWindow, MiniWindow, Music, TrayControl, events, type PlaylistDetail, type Track } from "../../mygo";
import { IconButton } from "../../shared/ui/IconButton";
import { Tooltip } from "../../shared/ui/Tooltip";
import { Connection } from "../connection/Connection";
import { SettingsLottieIcon } from "../settings/SettingsIcon";
import { ResizeHandle } from "./shared/ResizeHandle";
import { MarqueeText } from "../../shared/ui/MarqueeText";
import { Feed } from "./catalog/Feed";
import { loadMix } from "./shared/relatedTracks";
import { NowArtwork } from "./playback/NowArtwork";
import { FullscreenPlayer } from "./playback/FullscreenPlayer";
import { PlayerBar } from "./playback/PlayerBar";
import { SearchBox } from "./search/SearchBox";
import type { MiniState } from "./mini/MiniPlayer";
import { Shortcuts } from "./shared/Shortcuts";
import { Welcome, shouldShowWelcome } from "./shared/Welcome";
import { Library } from "./library/Library";
import { Collection } from "./library/Collection";
import { useLibrary } from "./library/useLibrary";
import { PlaylistMenuProvider } from "./library/PlaylistMenu";
import { Album } from "./catalog/Album";
import { Artist } from "./catalog/Artist";
import { Playlist as CatalogPlaylistView } from "./catalog/Playlist";
import { ArtistLinks } from "./shared/ArtistLinks";
import { ArtistAbout } from "./shared/ArtistAbout";
import { useMusic } from "./playback/useMusic";
import { Lyrics } from "./lyric-view/Lyrics";
import { PlayerAlert } from "./shared/PlayerAlert";
import { ArtworkViewer } from "./shared/ArtworkViewer";
import { SongMenuProvider, SongMenuTarget } from "./shared/SongMenu";
import { Downloads } from "./downloads/Downloads";
import { downloadedTrack, useDownloads } from "./downloads/useDownloads";
import { watchAccountCards } from "../accounts/shared/accountCards";
type Page = { view: "home" | "search" | "mix" | "lyrics" | "artist" | "liked" | "playlist" | "album" | "downloads"; albumId?: string; query?: string; searchParams?: string; mix?: Track; artist?: { artist: string; artist_id?: string }; playlistId?: string };
const LAST_PAGE_KEY = "wisewave-last-page";
const loadSettings = () => import("../settings/Settings");
const Settings = lazy(() => loadSettings().then((module) => ({ default: module.Settings })));
const preloadSettings = () => { void loadSettings().catch((error) => console.warn("Could not preload settings", error)); };
const PlayerSearch = memo(SearchBox);
const PlayerLibrary = memo(Library);
const DownloadsPage = memo(Downloads);
const AlbumPage = memo(Album);
const CollectionPage = memo(Collection);
const CatalogPlaylistPage = memo(CatalogPlaylistView);
const ArtistPage = memo(Artist);
const NowPlayingArtwork = memo(NowArtwork);
const NowPlayingArtist = memo(ArtistAbout);

function readLastPage(): { page: Page; scroll: number } {
  const fallback: { page: Page; scroll: number } = { page: { view: "home" }, scroll: 0 };
  try {
    const saved = JSON.parse(localStorage.getItem(LAST_PAGE_KEY) || "null");
    let page = saved?.page;
    if (!page || !["home", "search", "mix", "lyrics", "artist", "liked", "playlist", "album", "downloads"].includes(page.view)) return fallback;
    if (page.view === "search" && typeof page.query !== "string") return fallback;
    if (page.view === "album" && typeof page.albumId !== "string") return fallback;
    if (page.view === "playlist" && typeof page.playlistId !== "string") return fallback;
    if (page.view === "artist" && typeof page.artist?.artist !== "string") return fallback;
    if (page.view === "mix" && (typeof page.mix?.id !== "string" || typeof page.mix?.artist !== "string" || typeof page.mix?.album_art_url !== "string")) return fallback;
    if (typeof page.searchParams !== "string" || page.searchParams.length > 512) delete page.searchParams;
    return { page, scroll: Number.isFinite(saved.scroll) ? Math.max(0, saved.scroll) : 0 };
  } catch { return fallback; }
}

const PlayerSurface = memo(function PlayerSurface({ suspended, children }: { suspended: boolean; children: ReactNode }) {
  return <main className={`player${suspended ? " player-suspended" : ""}`} tabIndex={-1}>{children}</main>;
}, (previous, next) => previous.suspended && next.suspended);

export function Player() {
  useEffect(watchAccountCards, []);
  useEffect(() => {
    let idle = 0;
    const timer = window.setTimeout(() => {
      if (document.hidden) return;
      if ("requestIdleCallback" in window) idle = window.requestIdleCallback(preloadSettings, { timeout: 3000 });
      else preloadSettings();
    }, 2000);
    return () => { window.clearTimeout(timer); if (idle) window.cancelIdleCallback(idle); };
  }, []);
  const [fullscreen, setFullscreen] = useState(false);
  const closingFullscreen = useRef(false);
  const fullscreenTransition = useRef<Promise<void>>(Promise.resolve());
  const openFullscreen = useCallback(() => { if (!closingFullscreen.current) setFullscreen(true); }, []);
  const closeFullscreen = useCallback(() => { closingFullscreen.current = true; setFullscreen(false); }, []);
  const [mediaViewer, setMediaViewer] = useState(false);
  const [libraryWidth, setLibraryWidth] = useState(335);
  const [nowPlayingWidth, setNowPlayingWidth] = useState(320);
  const [librarySnapCollapsed, setLibrarySnapCollapsed] = useState(false);
  const [nowPlayingSnapCollapsed, setNowPlayingSnapCollapsed] = useState(false);
  const [libraryResizing, setLibraryResizing] = useState(false);
  const [nowPlayingResizing, setNowPlayingResizing] = useState(false);
  const workspaceRef = useRef<HTMLDivElement>(null);
  const libraryToggle = useRef<HTMLButtonElement>(null);
  const nowPlayingToggle = useRef<HTMLButtonElement>(null);
  const [drawer, setDrawer] = useState<"library" | "now-playing" | null>(null);
  const closeDrawer = useCallback(() => {
    if (!drawer) return;
    setDrawer(null);
    (drawer === "library" ? libraryToggle : nowPlayingToggle).current?.focus({ preventScroll: true });
  }, [drawer]);
  useLayoutEffect(() => {
    const workspace = workspaceRef.current;
    if (!workspace) return;
    const observer = new ResizeObserver(([entry]) => {
      if (entry.contentRect.width > 1000) setDrawer(null);
    });
    observer.observe(workspace);
    return () => observer.disconnect();
  }, []);
  useLayoutEffect(() => {
    if (!drawer) return;
    workspaceRef.current?.querySelector<HTMLElement>(drawer === "library"
      ? ".library [data-drawer-close]"
      : ".now-playing button[aria-label='Close now playing view']")?.focus({ preventScroll: true });
  }, [drawer]);
  const library = useLibrary();
  const downloads = useDownloads();
  const savedForTaste = useMemo(() => [
    ...downloads.saved.map(downloadedTrack), ...library.playlists.flatMap((playlist) => playlist.tracks),
  ], [downloads.saved, library.playlists]);
  const music = useMusic(library.liked, savedForTaste);
  const currentTrackRef = useRef(music.track);
  currentTrackRef.current = music.track;
  const mixRequestRef = useRef(0);
  useEffect(() => {
    let active = true;
    fullscreenTransition.current = fullscreenTransition.current.then(async () => {
      await TrayControl.setPlayerFullscreen(fullscreen);
      if (!fullscreen) closingFullscreen.current = false;
    }).catch(() => {
      if (active) {
        music.setError(fullscreen ? "couldn't open full screen" : "couldn't restore the player window");
        if (fullscreen) closeFullscreen();
      }
      if (!fullscreen) closingFullscreen.current = false;
    });
    return () => { active = false; };
  }, [fullscreen, closeFullscreen, music.setError]);
  useEffect(() => () => {
    fullscreenTransition.current = fullscreenTransition.current.then(() => TrayControl.setPlayerFullscreen(false))
      .catch((error: unknown) => console.warn("Could not restore the player window.", error));
  }, []);
  const downloadingCount = useMemo(() => downloads.jobs.filter((job) => job.status !== "failed").length, [downloads.jobs]);
  const savedTrackIds = useMemo(() => {
    const ids = new Set<string>();
    for (const track of library.liked) ids.add(track.id);
    for (const playlist of library.playlists) for (const track of playlist.tracks) ids.add(track.id);
    for (const track of downloads.saved) ids.add(track.id);
    return ids;
  }, [downloads.saved, library.liked, library.playlists]);
  useEffect(() => {
    if (music.track?.id && music.duration > 0) library.ensureDuration(music.track.id, music.duration);
  }, [music.track?.id, music.duration]);
  const [lastPage] = useState(readLastPage);
  const [pages, setPages] = useState<Page[]>(() => lastPage.page.view === "home" ? [lastPage.page] : [{ view: "home" }, lastPage.page]);
  const [pageIndex, setPageIndex] = useState(() => lastPage.page.view === "home" ? 0 : 1);
  const page = pages[pageIndex];
  const query = page.view === "search" ? page.query || "" : "";
  const homeRef = useRef<HTMLElement>(null);
  const scrollPositions = useRef<number[]>(lastPage.page.view === "home" ? [lastPage.scroll] : [0, lastPage.scroll]);
  const restoringScroll = useRef(false);
  useLayoutEffect(() => {
    const viewport = homeRef.current;
    if (!viewport) return;
    const target = scrollPositions.current[pageIndex] ?? 0;
    let alive = true;
    restoringScroll.current = target > 0;
    let observer: ResizeObserver | null = null;
    let mutations: MutationObserver | null = null;
    let timer = 0;
    const stop = () => {
      restoringScroll.current = false;
      observer?.disconnect();
      mutations?.disconnect();
      window.clearTimeout(timer);
    };
    const restore = () => {
      if (!alive) return;
      viewport.scrollTop = target;
      if (Math.abs(viewport.scrollTop - target) <= 1) stop();
    };
    if (target > 0) {
      observer = new ResizeObserver(restore);
      mutations = new MutationObserver(() => {
        if (viewport.firstElementChild) observer?.observe(viewport.firstElementChild);
        restore();
      });
      observer.observe(viewport);
      if (viewport.firstElementChild) observer.observe(viewport.firstElementChild);
      mutations.observe(viewport, { childList: true, subtree: true });
      timer = window.setTimeout(stop, 10000);
      viewport.addEventListener("wheel", stop, { passive: true });
      viewport.addEventListener("pointerdown", stop, { passive: true });
      viewport.addEventListener("keydown", stop);
    }
    restore();
    return () => { alive = false; stop(); viewport.removeEventListener("wheel", stop); viewport.removeEventListener("pointerdown", stop); viewport.removeEventListener("keydown", stop); };
  }, [pageIndex]);
  useEffect(() => {
    const viewport = homeRef.current;
    if (!viewport) return;
    let timer = 0;
    const save = () => {
      const scroll = restoringScroll.current ? scrollPositions.current[pageIndex] ?? 0 : viewport.scrollTop;
      scrollPositions.current[pageIndex] = scroll;
      try { localStorage.setItem(LAST_PAGE_KEY, JSON.stringify({ page, scroll })); } catch {}
    };
    const onScroll = () => { window.clearTimeout(timer); timer = window.setTimeout(save, 200); };
    save();
    viewport.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("pagehide", save);
    return () => { window.clearTimeout(timer); viewport.removeEventListener("scroll", onScroll); window.removeEventListener("pagehide", save); };
  }, [page, pageIndex]);
  const goHistory = useCallback((index: number) => {
    if (index < 0 || index >= pages.length || index === pageIndex) return;
    setDrawer(null);
    scrollPositions.current[pageIndex] = homeRef.current?.scrollTop ?? 0;
    setPageIndex(index);
  }, [pageIndex, pages.length]);
  const navigate = useCallback((next: Page) => {
    setDrawer(null);
    if (page.view === next.view && page.query === next.query && page.mix?.id === next.mix?.id && page.artist?.artist_id === next.artist?.artist_id && page.artist?.artist === next.artist?.artist && page.playlistId === next.playlistId && page.albumId === next.albumId) return;
    scrollPositions.current[pageIndex] = homeRef.current?.scrollTop ?? 0;
    scrollPositions.current = [...scrollPositions.current.slice(0, pageIndex + 1), 0];
    setPages((previous) => [...previous.slice(0, pageIndex + 1), next]);
    setPageIndex(pageIndex + 1);
  }, [page, pageIndex]);
  const search = useCallback((value: string) => {
    const next = value ? { view: "search" as const, query: value } : { view: "home" as const };
    navigate(next);
  }, [navigate]);
  const setSearchCategory = (searchParams: string) => {
    setPages((previous) => previous.map((entry, index) => index === pageIndex ? { ...entry, searchParams } : entry));
  };
  const saveSearch = useRef<(query: string) => void>(() => {});
  const bindSearchCommit = useCallback((save: (query: string) => void) => { saveSearch.current = save; }, []);
  const openArtist = useCallback((artist: NonNullable<Page["artist"]>) => navigate({ view: "artist", artist }), [navigate]);
  const openAlbum = useCallback((albumId: string) => navigate({ view: "album", albumId }), [navigate]);
  const [playlistPreview, setPlaylistPreview] = useState<PlaylistDetail>();
  const openCatalogPlaylist = useCallback((playlistId: string, preview?: PlaylistDetail) => {
    setPlaylistPreview(preview);
    navigate({ view: "playlist", playlistId });
  }, [navigate]);
  const openLibrary = useCallback((id: string) => {
    if (id === "liked") navigate({ view: "liked" });
    else if (id === "downloads") navigate({ view: "downloads" });
    else navigate({ view: "playlist", playlistId: id });
  }, [navigate]);
  const createLibraryPlaylist = useCallback((name: string, description: string, cover?: string) => {
    const playlist = library.create(name, description, cover);
    if (!playlist) return false;
    navigate({ view: "playlist", playlistId: playlist.id });
    return true;
  }, [library.create, navigate]);
  const goBack = useCallback(() => pageIndex > 0 ? goHistory(pageIndex - 1) : navigate({ view: "home" }), [pageIndex, goHistory, navigate]);
  const openMediaViewer = useCallback(() => setMediaViewer(true), []);
  const selectedPlaylist = useMemo(() => library.playlists.find((item) => item.id === page.playlistId), [library.playlists, page.playlistId]);
  const lyricsOpen = page.view === "lyrics";
  const toggleLyrics = () => {
    if (lyricsOpen) {
      if (pageIndex > 0) goHistory(pageIndex - 1);
      else navigate({ view: "home" });
    } else {
      navigate({ view: "lyrics" });
    }
  };
  const [queueOpen, setQueueOpen] = useState(false);
  const [settingsClicks, setSettingsClicks] = useState(0);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [welcomeOpen, setWelcomeOpen] = useState(() => shouldShowWelcome());
  useEffect(() => events.trayAction.on((action) => {
    if (action === "acknowledgement") setWelcomeOpen(true);
  }), []);
  useEffect(() => {
    const syncPerformance = (enabled: boolean) => {
      void TrayControl.action(enabled ? "performance-on" : "performance-off").catch(() => music.setError("couldn't update the tray"));
    };
    const readSettings = () => {
      try { return JSON.parse(localStorage.getItem("wisewave-settings") || "{}"); }
      catch { return {}; }
    };
    const onSettings = (event: Event) => syncPerformance(Boolean((event as CustomEvent).detail?.performance));
    const stopTray = events.trayAction.on((action) => {
      if (action !== "performance") return;
      try {
        const settings = JSON.parse(localStorage.getItem("wisewave-settings") || "{}");
        const next = { ...settings, performance: !settings.performance };
        localStorage.setItem("wisewave-settings", JSON.stringify(next));
        window.dispatchEvent(new CustomEvent("wisewave-settings-changed", { detail: next }));
        window.dispatchEvent(new Event("wisewave-settings-updated"));
      } catch { music.setError("couldn't save performance mode"); }
    });
    window.addEventListener("wisewave-settings-changed", onSettings);
    syncPerformance(Boolean(readSettings().performance));
    return () => { stopTray(); window.removeEventListener("wisewave-settings-changed", onSettings); };
  }, []);
  const [miniOpen, setMiniOpen] = useState(false);
  const [islandOpen, setIslandOpen] = useState(false);
  const lastIslandActivity = useRef("");
  const miniChannel = useRef<BroadcastChannel | null>(null);
  const miniArtist = useRef<(track: Track) => void>(() => {});
  miniArtist.current = (artist) => { navigate({ view: "artist", artist }); void TrayControl.action("open").catch(() => music.setError("couldn't open the player")); };
  const miniActions = useRef({ previous: () => {}, next: () => {}, toggle: () => {}, shuffle: () => {}, repeat: () => {}, mute: () => {}, seek: (_value: number) => {}, volume: (_value: number) => {}, like: () => {} });
  miniActions.current = { previous: music.previous, next: music.next, toggle: music.toggle, shuffle: music.shuffle, repeat: music.cycleRepeat, mute: music.toggleMute, seek: music.seek, volume: music.changeVolume, like: () => {
    if (music.track) library.toggleLike(music.track, (notice) => miniChannel.current?.postMessage({ type: "library-added", notice }));
  } };
  const currentTrackID = music.track?.id;
  const isLiked = useMemo(() => currentTrackID !== undefined && library.liked.some((item) => item.id === currentTrackID), [currentTrackID, library.liked]);
  const miniState: MiniState = { track: music.track, playing: music.playing, position: music.position, duration: music.duration, volume: music.volume, muted: music.muted, hasPrevious: Boolean(music.track), hasNext: Boolean(music.track && (music.queue.length || music.upNext.length || music.repeatMode === "queue" || music.autoplay)), canShuffle: !music.trackLoading && (music.queue.length > 1 || music.upNext.length > 1), liked: isLiked };
  const stateRef = useRef(miniState);
  stateRef.current = miniState;
  const islandReducedMotion = document.documentElement.dataset.motion === "reduce";
  const islandPlaying = music.playing && !music.trackLoading && !music.buffering && Boolean(music.track && music.playbackState?.track_id === music.track.id && music.playbackState.playing);
  useEffect(() => {
    let active = true;
    const bus = new BroadcastChannel("wisewave-mini");
    miniChannel.current = bus;
    const playbackAction = (message: { action: string; trackId?: string; value?: number }) => {
      if (message.trackId !== stateRef.current.track?.id) return;
      const actions = miniActions.current;
      if (message.action === "previous") actions.previous();
      else if (message.action === "next") actions.next();
      else if (message.action === "toggle") actions.toggle();
      else if (message.action === "shuffle" && stateRef.current.canShuffle) actions.shuffle();
      else if (message.action === "repeat") actions.repeat();
      else if (message.action === "mute") actions.mute();
      else if (message.action === "like") actions.like();
      else if (message.action === "seek" && typeof message.value === "number" && Number.isFinite(message.value)) actions.seek(Math.max(0, Math.min(message.value, stateRef.current.duration)));
      else if (message.action === "volume" && typeof message.value === "number" && Number.isFinite(message.value)) actions.volume(Math.max(0, Math.min(message.value, 100)));
    };
    let receivedMiniVisibility = false;
    const stopMiniVisibility = events.miniVisibilityChanged.on((open) => { receivedMiniVisibility = true; setMiniOpen(open); });
    void MiniWindow.isOpen().then((open) => { if (active && !receivedMiniVisibility) setMiniOpen(open); }).catch(() => {});
    const stopIslandVisibility = events.islandVisibilityChanged.on(setIslandOpen);
    const stopIslandActions = events.islandAction.on(playbackAction);
    void IslandWindow.isOpen().then((open) => { if (active) setIslandOpen(open); }).catch(() => {});
    bus.onmessage = (event) => {
      const message = event.data;
      if (message?.type === "request") bus.postMessage({ type: "state", state: stateRef.current });
      else if (message?.type === "artist" && message.track?.id === stateRef.current.track?.id && typeof message.track.artist === "string") miniArtist.current(message.track);
      else if (message?.type === "action") playbackAction(message);
    };
    return () => { active = false; stopMiniVisibility(); stopIslandVisibility(); stopIslandActions(); bus.close(); miniChannel.current = null; };
  }, []);
  useEffect(() => {
    if (miniOpen) miniChannel.current?.postMessage({ type: "state", state: miniState });
    const activity = JSON.stringify([currentTrackID, islandPlaying]);
    if (islandOpen || activity !== lastIslandActivity.current) {
      lastIslandActivity.current = activity;
      void IslandWindow.update({ ...miniState, playing: islandPlaying, repeatMode: music.repeatMode, loading: music.trackLoading, buffering: music.buffering, reducedMotion: islandReducedMotion }).catch(() => {
        if (lastIslandActivity.current === activity) lastIslandActivity.current = "";
        if (islandOpen) music.setError("couldn't update the island");
      });
    }
  }, [miniOpen, islandOpen, islandPlaying, currentTrackID, music.track, music.trackLoading, music.buffering, music.playing, music.position, music.duration, music.volume, music.muted, music.queue.length, music.upNext.length, music.repeatMode, music.autoplay, isLiked, islandReducedMotion]);
  const toggleMini = () => { void MiniWindow.toggle().catch(() => music.setError("couldn't toggle the mini player")); };
  const warmMini = () => { if (!miniOpen) void MiniWindow.warm().catch(() => {}); };
  useEffect(() => {
    const releasePointerFocus = () => {
      const focused = document.activeElement;
      if (focused instanceof HTMLElement && !focused.matches(":focus-visible") &&
          focused.closest('a, button, [role="button"], [role="menuitem"], [role="slider"]')) focused.blur();
    };
    window.addEventListener("blur", releasePointerFocus);
    return () => window.removeEventListener("blur", releasePointerFocus);
  }, []);

  useEffect(() => {
    const keydown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.isComposing) return;
      if (fullscreen) return;
      const key = event.key.toLowerCase();
      const primary = event.ctrlKey || event.metaKey;
      const playPauseKey = key === " " && !primary && !event.altKey && !event.shiftKey;
      if (event.repeat && !playPauseKey) return;
      if (primary && (key === "/" || event.code === "Slash")) { event.preventDefault(); setShortcutsOpen((open) => !open); return; }
      if (event.key === "Escape" && welcomeOpen) return;
      if (event.key === "Escape" && shortcutsOpen) { event.preventDefault(); setShortcutsOpen(false); return; }
      if (shortcutsOpen || settingsOpen || welcomeOpen || mediaViewer) return;
      if (event.key === "Escape" && drawer && !(event.target instanceof Element && event.target.closest('[role="dialog"], [role="menu"]'))) {
        closeDrawer();
        return;
      }
      if (primary && key === "k" && !event.altKey && !event.shiftKey) { event.preventDefault(); const input = document.querySelector<HTMLInputElement>('.search input'); input?.focus(); input?.click(); return; }
      if (!primary && event.altKey && !event.shiftKey && (key === "arrowleft" || key === "arrowright")) {
        event.preventDefault();
        goHistory(pageIndex + (key === "arrowleft" ? -1 : 1));
        return;
      }
      if (!music.track || (event.target instanceof Element && event.target.closest('input, textarea, select, [contenteditable]:not([contenteditable="false"]), [role="textbox"]'))) return;
      if (playPauseKey) { event.preventDefault(); if (!event.repeat) void music.toggle(); return; }
      if (primary && !event.altKey && !event.shiftKey && key === "arrowleft" && music.track) { event.preventDefault(); music.previous(); }
      else if (primary && !event.altKey && !event.shiftKey && key === "arrowright" && music.track && (music.queue.length > 0 || music.upNext.length > 0 || music.repeatMode === "queue" || music.autoplay)) { event.preventDefault(); music.next(); }
      else if (!primary && event.shiftKey && !event.altKey && (key === "arrowleft" || key === "arrowright")) { event.preventDefault(); music.seek(Math.max(0, Math.min(music.duration || Infinity, music.position + (key === "arrowleft" ? -10 : 10)))); }
      else if (!primary && event.altKey && !event.shiftKey && key === "l") { event.preventDefault(); toggleLyrics(); }
      else if (!primary && event.altKey && !event.shiftKey && key === "m") { event.preventDefault(); toggleMini(); }
      else if (!primary && event.altKey && !event.shiftKey && key === "r") { event.preventDefault(); music.cycleRepeat(); }
      else if (!primary && event.altKey && !event.shiftKey && (key === "arrowup" || key === "arrowdown")) { event.preventDefault(); music.changeVolume(Math.max(0, Math.min(100, music.volume + (key === "arrowup" ? 10 : -10)))); }
      else if (event.ctrlKey && !event.metaKey && !event.altKey && !event.shiftKey && key === "m") { event.preventDefault(); music.toggleMute(); }
    };
    window.addEventListener("keydown", keydown);
    return () => window.removeEventListener("keydown", keydown);
  });
  return <PlaylistMenuProvider playlists={library.playlists} onEdit={library.edit} onDelete={(playlist) => { library.removePlaylist(playlist.id); if (page.view === "playlist" && page.playlistId === playlist.id) navigate({ view: "home" }); }} onPlay={(playlist) => { if (playlist.tracks.length) music.play(playlist.tracks[0], playlist.tracks, { collection: true }); }} onQueue={(playlist) => music.setQueue((items) => [...items, ...playlist.tracks.filter((track, index, tracks) => !items.some((item) => item.id === track.id) && tracks.findIndex((item) => item.id === track.id) === index)])}><SongMenuProvider currentLyrics={music.track ? { trackID: music.track.id, record: music.lyricsCredit, loading: music.lyricsLoading } : undefined} onDownload={downloads.download} onDeleteDownload={async (track) => { if (!await downloads.remove(track)) music.setError("couldn’t delete this download. try again"); }} downloadState={downloads.state} liked={library.liked} playlists={library.playlists} onLike={library.toggleLike} onAdd={library.add} onCreateAndAdd={(name, description, track, cover) => Boolean(library.create(name, description, cover, track))} onRemove={library.remove} onRemoveRecent={(track) => music.removeFromHistory(track.id)} onRemoveQueue={(index, track) => music.setQueue((items) => items[index]?.id === track.id ? items.filter((_, itemIndex) => itemIndex !== index) : items)} onQueue={(track) => music.setQueue((items) => items.some((item) => item.id === track.id) ? items : [...items, track])} onArtist={(track) => navigate({ view: "artist", artist: { artist: track.artist, artist_id: track.artist_id } })} onAlbum={(id) => navigate({ view: "album", albumId: id })} hasMixFallback={music.forYou.length > 0} onRadio={(track) => { const request = ++mixRequestRef.current; const current = currentTrackRef.current; void loadMix(track, library.liked, music.forYou, false).then((tracks) => { if (request === mixRequestRef.current && currentTrackRef.current === current && tracks.length) music.play(tracks[0], tracks, { collection: true }); }).catch(() => { if (request === mixRequestRef.current) music.setError("couldn’t load this mix"); }); }} onError={music.setError}><>
    {fullscreen && <FullscreenPlayer music={music} onClose={closeFullscreen} liked={isLiked} onLike={() => { if (music.track) library.toggleLike(music.track); }} />}
    <PlayerSurface suspended={fullscreen}>
    <header className="topbar">
      <div className="history-controls"><IconButton label="Go back" disabled={pageIndex === 0} onClick={() => goHistory(pageIndex - 1)}><ChevronLeft /></IconButton><IconButton label="Go forward" disabled={pageIndex >= pages.length - 1} onClick={() => goHistory(pageIndex + 1)}><ChevronRight /></IconButton></div>
      <div className="search-area"><Tooltip label="Home"><button className="home-button" type="button" aria-label="Home" onClick={() => navigate({ view: "home" })}><HomeIcon className="home-icon" /></button></Tooltip><PlayerSearch onArtist={openArtist} onAlbum={openAlbum} onPlaylist={openCatalogPlaylist} onSelect={music.play} query={query} onChange={search} onCommit={bindSearchCommit} /></div>
      <div className="top-spacer">
        <button ref={libraryToggle} type="button" className="responsive-panel-toggle" aria-label="Your Library" aria-controls="player-library" aria-expanded={drawer === "library"} onClick={() => drawer === "library" ? closeDrawer() : setDrawer("library")}><PanelLeft size={19} /></button>
        <button ref={nowPlayingToggle} type="button" className="responsive-panel-toggle" aria-label="Now playing view" aria-controls="player-now-playing" aria-expanded={drawer === "now-playing"} onClick={() => drawer === "now-playing" ? closeDrawer() : setDrawer("now-playing")}><PanelRight size={19} /></button><Connection music={music} /><Tooltip label={music.privateListening ? "Private listening on" : "Private listening off"}><button className="privacy-trigger" type="button" aria-label="Private listening: pause Recents and hide Discord activity" aria-pressed={music.privateListening} onClick={music.togglePrivateListening}>{music.privateListening ? <LockKeyhole size={20} /> : <LockKeyholeOpen size={20} />}</button></Tooltip><Tooltip label="Settings"><button className="settings-trigger" type="button" aria-label="Settings" aria-pressed={settingsOpen} onPointerEnter={preloadSettings} onFocus={preloadSettings} onClick={() => { setSettingsClicks((value) => value + 1); setSettingsOpen(true); }}><SettingsLottieIcon clicks={settingsClicks} /></button></Tooltip></div>
      <WindowCaption blocked={fullscreen || settingsOpen || mediaViewer || shortcutsOpen || welcomeOpen} />
    </header>
    <div ref={workspaceRef} className="workspace" data-drawer={drawer || undefined}>
      {drawer && <button className="responsive-drawer-backdrop" type="button" tabIndex={-1} aria-label="Close sidebar" onClick={closeDrawer} />}
      <><PlayerLibrary downloadCount={downloads.saved.length} downloadingCount={downloadingCount} width={libraryWidth} snapCollapsed={librarySnapCollapsed && drawer !== "library"} onCloseDrawer={drawer === "library" ? closeDrawer : undefined} resizing={libraryResizing} liked={library.liked} playlists={library.playlists} active={page.playlistId || page.view} onOpen={openLibrary} onCreate={createLibraryPlaylist} /><ResizeHandle label="library sidebar" min={280} max={420} value={libraryWidth} onChange={setLibraryWidth} onDraggingChange={setLibraryResizing} snapCollapsed={librarySnapCollapsed} onSnapChange={setLibrarySnapCollapsed} /></>
      <section ref={homeRef} className="home-view player-scroll" inert={Boolean(drawer)}>
        {page.view === "downloads" ? <DownloadsPage saved={downloads.saved} jobs={downloads.jobs} loading={downloads.loading} error={downloads.error} onReload={downloads.reload} onRetry={downloads.download} onPlay={music.play} onArtist={openArtist} current={music.track} playing={music.playing} /> : page.view === "album" && page.albumId ? <AlbumPage id={page.albumId} onBack={goBack} onPlay={music.play} onArtist={openArtist} current={music.track} playing={music.playing} /> : page.view === "liked" || (page.view === "playlist" && selectedPlaylist) ? <CollectionPage onBack={goBack} key={page.playlistId || page.view} kind={page.view === "liked" ? "liked" : "playlist"} playlist={selectedPlaylist} onArtist={openArtist} onAlbum={openAlbum} onAddTrack={library.add} savedTrackIds={savedTrackIds} tracks={page.view === "liked" ? library.liked : selectedPlaylist?.tracks || []} onPlay={music.play} current={music.track} playing={music.playing} /> : page.view === "playlist" && page.playlistId ? <CatalogPlaylistPage id={page.playlistId} initialData={playlistPreview?.id === page.playlistId ? playlistPreview : undefined} onBack={goBack} onPlay={music.play} onArtist={openArtist} current={music.track} playing={music.playing} /> : page.view === "artist" && page.artist ? <ArtistPage key={page.artist.artist_id || page.artist.artist} id={page.artist.artist_id || ""} name={page.artist.artist} onBack={goBack} onPlay={music.play} onArtist={openArtist} onAlbum={openAlbum} current={music.track} playing={music.playing} /> : lyricsOpen && music.track ? <Lyrics credit={music.lyricsCredit} seekVersion={music.seekVersion} lines={music.lyrics} plain={music.plainLyrics} loading={music.lyricsLoading} position={music.position} duration={music.duration} playing={music.lyricsPlaying && !fullscreen} track={music.track} onSeek={music.seek} /> : <Feed history={music.history} popular={music.popular} forYou={music.forYou} recommendations={music.recommendations} searchQuery={query.trim()} searchParams={page.searchParams || ""} onSearchCategory={setSearchCategory} onPlay={(track, tracks, options) => { if (query.trim()) saveSearch.current(query); music.play(track, tracks, options); }} mix={page.view === "mix" ? page.mix || null : null} onMix={(mix) => navigate(mix ? { view: "mix", mix } : { view: "home" })} onBack={goBack} onArtist={(artist) => { if (query.trim()) saveSearch.current(query); navigate({ view: "artist", artist }); }} onAlbum={(albumId) => { if (query.trim()) saveSearch.current(query); navigate({ view: "album", albumId }); }} onPlaylist={(playlistId) => { if (query.trim()) saveSearch.current(query); navigate({ view: "playlist", playlistId }); }} liked={library.liked} playlists={library.playlists} onLike={library.toggleLike} onAdd={library.add} current={music.track} playing={music.playing} queue={music.queue} onQueue={(track) => { if (query.trim()) saveSearch.current(query); music.setQueue((items) => items.some((item) => item.id === track.id) ? items : [...items, track]); }} />}
      </section>
      <ResizeHandle invert label="now playing sidebar" min={240} max={480} value={nowPlayingWidth} onChange={setNowPlayingWidth} onDraggingChange={setNowPlayingResizing} snapCollapsed={nowPlayingSnapCollapsed} onSnapChange={setNowPlayingSnapCollapsed} />
      <aside id="player-now-playing" aria-label="Now playing" className={`now-playing${nowPlayingResizing ? " resizing" : ""}`} style={{ width: nowPlayingSnapCollapsed && drawer !== "now-playing" ? 0 : nowPlayingWidth }} inert={nowPlayingSnapCollapsed && drawer !== "now-playing"}>
        <div className="now-playing-content player-scroll">
          {music.track ? <div className="now-track">
            <div className="now-hero">
              <NowPlayingArtwork track={music.track} playing={music.playing && !fullscreen} onOpen={openMediaViewer} />
              <div className="now-heading now-heading-overlay">
                <IconButton label="Close now playing view" onClick={() => drawer === "now-playing" ? closeDrawer() : setNowPlayingSnapCollapsed(true)}><PanelRight size={16} /></IconButton>
                <strong>Now playing</strong>
              </div>
            </div>
            <SongMenuTarget className="song-menu-title" track={music.track}>
              <MarqueeText className="now-title">{music.track.title}</MarqueeText>
            </SongMenuTarget>
            <MarqueeText className="track-artist">
              <ArtistLinks track={music.track} onOpen={(artist) => navigate({ view: "artist", artist })} />
            </MarqueeText>
            <div className="now-track-rest">
              <NowPlayingArtist track={music.track} onArtist={openArtist} />
            </div>
          </div> : <div className="now-heading"><IconButton label="Close now playing view" onClick={() => drawer === "now-playing" ? closeDrawer() : setNowPlayingSnapCollapsed(true)}><PanelRight size={16} /></IconButton><strong>Now playing</strong></div>}
        </div>
      </aside>
    </div>
    {mediaViewer && music.track && <ArtworkViewer track={music.track} onClose={() => setMediaViewer(false)} />}
    {settingsOpen && <Suspense fallback={null}><Settings onClose={() => setSettingsOpen(false)} onClearHistory={music.clearHistory} autoplay={music.autoplay} onAutoplay={music.setAutoplay} repeat={music.repeat} onRepeat={music.setRepeat} discordEnabled={music.discordEnabled} discordAlbumName={music.discordAlbumName} onDiscordEnabled={music.toggleDiscord} privateListening={music.privateListening} track={music.track} position={music.position} duration={music.duration} onImportSpotify={(result) => library.importCollection({ liked: Boolean(result?.liked), sourceId: result?.source_id || "", title: result?.title || "", cover: result?.cover_url || "", tracks: result?.tracks || [] })} onImportYouTube={(result) => library.importCollection({ provider: "youtube", liked: Boolean(result?.liked), sourceId: result?.source_id || "", title: result?.title || "", cover: result?.cover_url || "", tracks: result?.tracks || [] })} /></Suspense>}
    {shortcutsOpen && <Shortcuts close={() => setShortcutsOpen(false)} />}
    {welcomeOpen && <Welcome close={() => setWelcomeOpen(false)} />}
    <PlayerAlert reportSource="downloads" message={downloads.error} onDismiss={downloads.clearError} />
    <PlayerAlert reportSource={music.error ? "player" : "library"} message={music.error || library.error} onDismiss={() => { music.setError(""); library.clearError(); }} />
    <PlayerBar onFullscreen={openFullscreen} music={music} lyricsOpen={lyricsOpen} queueOpen={queueOpen} miniOpen={miniOpen} onLyrics={toggleLyrics} onQueue={() => setQueueOpen(!queueOpen)} onCloseQueue={() => setQueueOpen(false)} onMini={toggleMini} onMiniIntent={warmMini} onArtist={openArtist} onArtwork={() => setMediaViewer(true)} liked={isLiked} onLike={() => { if (music.track) library.toggleLike(music.track); }} />
  </PlayerSurface></></SongMenuProvider></PlaylistMenuProvider>;
}

