import { Artwork } from "../../../shared/ui/Artwork";
import { isMyGo } from "mygo-runtime";
import { accountText } from "../shared/accountText";
import { youtubeCard } from "../shared/accountCards";
import { useCallback, useEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import youtubeLikedMusicArt from "../../../../../resources/images/youtube-liked-music.svg";
import { YouTubeAccount, YouTubeLogin, events, type YouTubeAccountStatus, type YouTubeLoginStatus, type YouTubeSyncStatus, type YouTubeImportResult } from "../../../mygo";
import { reportAccountImport } from "../shared/ImportProgress";
import { MarqueeText } from "../../../shared/ui/MarqueeText";
import { PlayerAlert } from "../../player/shared/PlayerAlert";
import type { LibraryAddNotice } from "../../player/library/useLibrary";
import { AccountLibraryDialog } from "../shared/AccountLibraryDialog";
import { feedbackText } from "../../../shared/feedbackText";

export function YouTubeIcon({ size = 20 }: { size?: number }) {
  return <svg width={size} height={size} viewBox="0 0 26 26" fill="none" aria-hidden="true"><path d="M13 26C20.176 26 26 20.176 26 13S20.176 0 13 0 0 5.824 0 13s5.824 13 13 13Z" fill="#f03" /><path d="M20.5 13a7.5 7.5 0 1 1-15 0 7.5 7.5 0 0 1 15 0Z" stroke="#fff" /><path d="m17.75 13-7.5-4.25v8.5z" fill="#fff" /></svg>;
}

export function YouTubeConnection({ onImport }: { onImport?: (result: YouTubeImportResult) => LibraryAddNotice | undefined }) {
  const [account, setAccount] = useState<YouTubeAccountStatus | null>(youtubeCard.getAccount);
  const [login, setLogin] = useState<YouTubeLoginStatus>({ busy: false, error: "" });
  const [sync, setSync] = useState<YouTubeSyncStatus | null>(youtubeCard.getSync);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [note, setNote] = useState("");
  const [modal, setModal] = useState(false);
  const [closing, setClosing] = useState(false);
  const [importing, setImporting] = useState<string | null>(null);
  const lastLinked = useRef(account?.linked ?? null);
  const timer = useRef<number | null>(null);
  const mounted = useRef(true);
  const refreshCurrent = useRef(() => {});

  useEffect(() => {
    mounted.current = true;
    let active = true;
    let reading = false;
    let version = 0;
    const refresh = async (invalidate = false) => {
      if (invalidate) version++;
      if (reading || !active) return;
      reading = true;
      const request = version;
      try {
        const [nextAccount, nextLogin, nextSync] = await Promise.all([YouTubeAccount.status(), YouTubeLogin.status(), YouTubeAccount.syncStatus()]);
        if (!active || request !== version) return;
        if (lastLinked.current === false && nextAccount.linked) { setModal(true); setClosing(false); }
        lastLinked.current = nextAccount.linked;
        setAccount(nextAccount); setLogin(nextLogin);
        setSync(nextAccount.linked ? nextSync : null);
        if (!nextAccount.linked) { setModal(false); setImporting(null); }
      } catch {
        if (mounted.current) setError("youtube music sign-in works in the desktop app");
      } finally {
        reading = false;
        if (active && request !== version) void refresh();
      }
    };
    refreshCurrent.current = () => { void refresh(true); };
    void refresh();
    void YouTubeAccount.importStatus().then((status) => { if (mounted.current && status.phase === "importing") setImporting(status.source_id); }).catch(() => {});
    const offImport = events.youtubeImportChanged.on((status) => { if (mounted.current) setImporting(status.phase === "importing" ? status.source_id : null); });
    const poll = window.setInterval(() => { void refresh(); }, 1000);
    const offAccount = events.youtubeAccountChanged.on((linked) => {
      if (!linked) { setSync(null); setModal(false); }
      void refresh(true);
    });
    const offSync = events.youtubeLibrarySyncChanged.on(() => { void refresh(true); });
    return () => { active = false; mounted.current = false; refreshCurrent.current = () => {}; window.clearInterval(poll); offAccount(); offSync(); offImport(); if (timer.current !== null) window.clearTimeout(timer.current); };
  }, []);

  const closeModal = useCallback(() => {
    if (importing) return;
    if (sync?.phase === "syncing") void YouTubeAccount.cancelSync().catch(() => {});
    setClosing(true);
    if (timer.current !== null) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => { setModal(false); setClosing(false); timer.current = null; }, 150);
  }, [importing, sync?.phase]);

  const act = async (action: "start" | "cancel" | "logout" | "sync") => {
    if (pending) return;
    setPending(true); setError("");
    try {
      if (action === "start") await YouTubeLogin.start();
      else if (action === "cancel") await YouTubeLogin.cancel();
      else if (action === "logout") await YouTubeLogin.logout();
      else await YouTubeAccount.syncLibrary();
      refreshCurrent.current();
      if (mounted.current && action === "logout") {
        setModal(false); setSync(null); setNote("logged out of youtube music");
      }
    } catch (cause) {
      if (mounted.current) setError(cause instanceof Error ? cause.message : "couldn't finish that youtube music action");
    } finally { if (mounted.current) setPending(false); }
  };

  const importCollection = async (source: string) => {
    if (importing || !onImport) return;
    reportAccountImport({provider:"youtube",phase:"start",source});
    setImporting(source); setError("");
    try {
      const result = await YouTubeAccount.import(source);
      const notice = onImport(result);
      reportAccountImport({provider:"youtube",phase:"complete",matched:result.matched,total:result.total,notice});
      if (mounted.current) {
        setImporting(null);
        setClosing(true);
        if (timer.current !== null) window.clearTimeout(timer.current);
        timer.current = window.setTimeout(() => { setModal(false); setClosing(false); timer.current = null; }, 150);
      }
    } catch (cause) {
      reportAccountImport({provider:"youtube",phase:"error",message:cause instanceof Error ? cause.message : "couldn't import your youtube music"});
      if (mounted.current) { setImporting(null); }
    }
  };

  const openLibrary = () => {
    if (timer.current !== null) { window.clearTimeout(timer.current); timer.current = null; }
    setModal(true); setClosing(false);
    if (!sync?.library && sync?.phase !== "syncing") void act("sync");
  };

  const busy = pending || login.busy || Boolean(account?.restoring);
  const message = error || login.error || account?.error;
  const library = sync?.library;
  const username = (library?.username || account?.username || "").replace(/^@+/, "");
  const loading = sync?.phase === "syncing" || (!library && sync?.phase !== "error");

  return <>
    <section className="settings-account" aria-label="YouTube Music account">
      {account?.linked ? <div className="settings-account-card is-linked">
        <div className="settings-account-identity"><div className="settings-account-avatar-wrap">{account.image_url ? <Artwork className="settings-account-avatar" src={account.image_url} size={72} /> : <span className="settings-account-avatar is-fallback">{account.display_name.slice(0, 1)}</span>}</div>
          <div className="settings-account-copy"><strong>{account.display_name}</strong>{username && <small>@{username}</small>}</div>
          <small className="settings-account-status youtube-status">{importing ? accountText.importing : sync?.phase === "syncing" || busy ? accountText.syncing : <><span className="settings-nav-icon is-youtube"><YouTubeIcon size={18} /></span>{accountText.connected}</>}</small>
        </div>
        <div className="settings-account-stats" aria-label="Library totals"><div><b>{library?.liked_songs ?? accountText.unknownCount}</b><span>Liked music</span></div><div><b>{library?.playlist_count ?? accountText.unknownCount}</b><span>Playlists</span></div></div>
        <div className="settings-action-buttons"><button className="settings-btn" type="button" onClick={openLibrary}>View library</button><button className="settings-btn" type="button" disabled={busy || Boolean(importing)} onClick={() => { void act("logout"); }}>Log out</button></div>
      </div> : (!isMyGo() || (account && !account.restoring)) && <div className="settings-account-card">
        <div className="settings-account-mark settings-nav-icon is-youtube"><YouTubeIcon size={56} /></div><div className="settings-account-copy"><strong>{busy ? accountText.waitingForYou : accountText.notLinked}</strong><small>{busy ? accountText.finishSignIn("YouTube Music") : accountText.invitation("YouTube Music")}</small></div>
        <div className="settings-action-buttons"><button className="settings-btn" type="button" disabled={busy || account === null} onClick={() => { void act("start"); }}>{busy ? accountText.waiting : "Link YouTube Music"}</button>{login.busy && <button className="settings-btn" type="button" disabled={pending} onClick={() => { void act("cancel"); }}>Cancel</button>}</div>
      </div>}
      <PlayerAlert reportSource="accounts" message={message || ""} onDismiss={() => setError("")} />
    </section>
    <AccountLibraryDialog open={modal} closing={closing} title="YouTube Music library" provider="youtube" onClose={closeModal}>
      {loading ? <div className="account-sync-loading" role="status" aria-live="polite"><button className="account-sync-close" type="button" aria-label="Cancel loading" onClick={closeModal}><X size={18} /></button><div className="account-sync-spinner" aria-hidden="true"><i /><i /><i /></div><div className="account-sync-shimmer">{accountText.loading}</div><small>{accountText.reading}</small></div> : sync?.phase === "error" ? <div className="account-sync-error"><button className="account-sync-close" type="button" aria-label="Close library" onClick={closeModal}><X size={18} /></button><PlayerAlert reportSource="accounts" message={feedbackText(sync.error)} onDismiss={() => {}} /><button className="settings-btn" type="button" disabled={pending} onClick={() => { void act("sync"); }}>try again</button></div> : library ? <>

        <div className="account-sync-body"><div className="account-sync-profile">{account?.image_url ? <Artwork className="account-sync-avatar" src={account.image_url} size={68} /> : <span className="account-sync-avatar-fallback"><YouTubeIcon size={40} /></span>}<div><strong>{library.display_name}</strong>{username && <small>@{username}</small>}</div><button className="account-sync-close" type="button" disabled={Boolean(importing)} aria-label="Close library" onClick={closeModal}><X size={18} /></button></div>
        <div className="account-sync-stats"><div><b>{library.liked_songs < 0 ? "—" : library.liked_songs}</b><span>Liked music</span></div><div><b>{library.playlist_count}</b><span>Playlists</span></div></div>
        <div className="account-sync-list player-scroll" aria-label="YouTube Music collections">
          <div className="account-sync-row is-liked"><img className="account-sync-cover" src={youtubeLikedMusicArt} alt="" width={48} height={48} /><div className="account-sync-row-copy"><MarqueeText className="account-sync-row-title">Liked music</MarqueeText><span className="account-sync-row-meta">{library.liked_songs < 0 ? "count unavailable" : library.liked_songs + " tracks"}</span></div><button className="account-sync-import" type="button" disabled={!onImport || Boolean(importing) || !library.liked_songs} aria-busy={importing === "liked"} onClick={() => { void importCollection("liked"); }}>{importing === "liked" ? accountText.importing : "Import"}</button></div>
          {library.playlists.map((playlist) => <div className="account-sync-row" key={playlist.id}>{playlist.image_url ? <img className="account-sync-cover" src={playlist.image_url} alt="" width={48} height={48} referrerPolicy="no-referrer" /> : <span className="account-sync-cover empty" />}<div className="account-sync-row-copy"><MarqueeText className="account-sync-row-title">{playlist.name}</MarqueeText><MarqueeText className="account-sync-row-meta">{playlist.track_count ? `${playlist.track_count} tracks` : "Playlist"}{playlist.owner ? ` | Playlist by ${playlist.owner}` : ""}</MarqueeText></div><button className="account-sync-import" type="button" disabled={!onImport || Boolean(importing)} aria-busy={importing === playlist.id} onClick={() => { void importCollection(playlist.id); }}>{importing === playlist.id ? accountText.importing : "Import"}</button></div>)}
          {library.playlists.length === 0 && <p className="youtube-library-empty">no playlists in this youtube music account yet</p>}
        </div></div>
      </> : null}
    </AccountLibraryDialog>
    <PlayerAlert message={note} onDismiss={() => setNote("")} />
  </>;
}
