import { useCallback, useEffect, useRef, useState } from "react";
import { isMyGo } from "mygo-runtime";
import { Music, events, type DownloadResult, type OfflineTrack, type Track } from "../../../mygo";
import { trackDurationSeconds } from "../shared/trackDuration";
import { useSnackbar } from "../../../shared/ui/Snackbar";

export type DownloadJob = { track: Track; status: "queued" | "downloading" | "failed"; error?: string; progress?: number };
export type DownloadState = "saved" | DownloadJob["status"] | undefined;

export function downloadedTrack(item: OfflineTrack): Track {
  return {
    id: item.id, title: item.title, artist: item.artist, album: item.album,
    artist_id: "", album_id: "", album_art_url: item.album_art_url || "",
    duration: item.duration || "", duration_seconds: item.duration_seconds || 0,
    stream_url: "", is_favorite: false, is_explicit: item.is_explicit,
  };
}

function savedDownload(track: Track, result: DownloadResult): OfflineTrack {
  return {
    id: result.track_id, title: result.title, artist: result.artist, album: result.album,
    audio_file_name: result.audio_file_path.split(/[\\/]/).at(-1) || "",
    audio_file_path: result.audio_file_path, file_size_bytes: result.file_size_bytes,
    lyrics_file_path: result.lyrics_file_path, ttml_file_path: result.ttml_file_path,
    has_lyrics: Boolean(result.lyrics_file_path), has_ttml: Boolean(result.ttml_file_path),
    modified_at: Date.now(), duration: track.duration, duration_seconds: track.duration_seconds,
    album_art_url: track.album_art_url, is_explicit: track.is_explicit,
  };
}

export function useDownloads() {
  const show = useSnackbar();
  const [saved, setSaved] = useState<OfflineTrack[]>([]);
  const [jobs, setJobs] = useState<DownloadJob[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const savedIDs = useRef(new Set<string>());
  const pendingIDs = useRef(new Set<string>());
  const chain = useRef<Promise<void>>(Promise.resolve());
  const refreshVersion = useRef(0);
  const refresh = useCallback(async () => {
    const version = ++refreshVersion.current;
    try {
      const tracks = await Music.listDownloads() ?? [];
      if (version !== refreshVersion.current) return;
      savedIDs.current = new Set(tracks.map((track) => track.id));
      setSaved(tracks);
      setError("");
    } catch {
      if (version === refreshVersion.current) setError("couldn't load your downloads. try again");
    } finally {
      if (version === refreshVersion.current) setLoading(false);
    }
  }, []);
  const reload = useCallback(() => {
    setLoading(true);
    void refresh();
  }, [refresh]);
  useEffect(reload, [reload]);
  useEffect(() => {
    if (!isMyGo()) return;
    return events.downloadProgressChanged.on(({ track_id, received, total }) => {
      const progress = total > 0 ? Math.max(0, Math.min(1, received / total)) : undefined;
      setJobs((items) => items.map((item) => item.track.id === track_id && item.status === "downloading" ? { ...item, progress } : item));
    });
  }, []);
  useEffect(() => {
    const onVisible = () => { if (!document.hidden) reload(); };
    window.addEventListener("focus", onVisible);
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      window.removeEventListener("focus", onVisible);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [reload]);

  const download = useCallback((track: Track) => {
    if (savedIDs.current.has(track.id) || pendingIDs.current.has(track.id)) return;
    const source = { ...track, duration_seconds: trackDurationSeconds(track) };
    pendingIDs.current.add(track.id);
    setJobs((items) => [...items.filter((item) => item.track.id !== track.id), { track: source, status: "queued" }]);
    let completed = false;
    chain.current = chain.current.then(async () => {
      setJobs((items) => items.map((item) => item.track.id === track.id ? { ...item, status: "downloading", error: undefined } : item));
      const result = await Music.download(source);
      if (!result) throw new Error("missing download result");
      completed = true;
      savedIDs.current.add(track.id);
      const item = savedDownload(source, result);
      setSaved((items) => [item, ...items.filter((savedTrack) => savedTrack.id !== track.id)]);
      setJobs((items) => items.filter((job) => job.track.id !== track.id));
      try { show({ key: "download-complete", artwork: item.album_art_url, title: item.title, text: "saved for offline listening" }); } catch {}
      await refresh();
    }).catch(() => {
      if (completed) {
        setJobs((items) => items.filter((job) => job.track.id !== track.id));
        reload();
        return;
      }
      setJobs((items) => items.map((item) => item.track.id === track.id ? { ...item, status: "failed", error: "couldn't download this song. try again" } : item));
      show({ text: "couldn't download this song. try again" });
    }).catch(() => {}).finally(() => {
      pendingIDs.current.delete(track.id);
    });
  }, [refresh, reload, show]);

  const state = useCallback((id: string): DownloadState => {
    if (savedIDs.current.has(id) || saved.some((track) => track.id === id)) return "saved";
    return jobs.find((job) => job.track.id === id)?.status;
  }, [saved, jobs]);
  const remove = useCallback(async (track: Track) => {
    if (pendingIDs.current.has(track.id)) return false;
    pendingIDs.current.add(track.id);
    try {
      await Music.deleteDownload(track.id);
      savedIDs.current.delete(track.id);
      setSaved((items) => items.filter((item) => item.id !== track.id));
      setError("");
      void refresh();
      show({ text: "download deleted" });
      return true;
    } catch {
      setError("couldn't delete this download. try again");
      return false;
    } finally {
      pendingIDs.current.delete(track.id);
    }
  }, [refresh, show]);
  return { saved, jobs, loading, error, clearError: () => setError(""), download, reload, state, remove };
}
