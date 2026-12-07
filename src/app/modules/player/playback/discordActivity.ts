import { Music, type Track } from "../../../mygo";
import { trackDurationSeconds } from "../shared/trackDuration";

export const discordNames = ["WiseWave", "YouTube Music", "One More Song", "Custom"] as const;
export const discordLayouts = ["Minimal", "Album Details"] as const;

export function discordNamePreset(value: unknown) {
  if (value === "Music") return "YouTube Music";
  return discordNames.find((name) => name === value) ?? discordNames[0];
}

export function discordName(value: unknown, customName: unknown) {
  const preset = discordNamePreset(value);
  if (preset !== "Custom") return preset;
  return typeof customName === "string" ? customName.trim().slice(0, 128) || discordNames[0] : discordNames[0];
}

export function discordLayout(value: unknown) {
  return discordLayouts.find((layout) => layout === value) ?? discordLayouts[0];
}

export function discordAlbum(layout: unknown, album?: string, title?: string) {
  const name = album?.trim();
  return discordLayout(layout) === "Album Details" && name && normalizeAlbumText(name) !== normalizeAlbumText(title) ? name : "";
}

export function discordAlbumID(value: string | undefined) {
  return value && value.length <= 160 && /^(?:MPRE|MPLA)[A-Za-z0-9_-]+$/.test(value) ? value : "";
}

export function normalizeAlbumText(value?: string) {
  return value?.normalize("NFKC").trim().replace(/\s+/g, " ").toLowerCase() ?? "";
}

export async function lookupDiscordAlbum(trackID: string, knownAlbum: string): Promise<Track | null> {
  const track = await Music.lookupLink(`https://music.youtube.com/watch?v=${encodeURIComponent(trackID)}`);
  if (track?.id !== trackID) return null;
  const albumName = knownAlbum || track.album;
  const albumTitle = normalizeAlbumText(albumName);
  if (!albumTitle) return null;
  if (discordAlbumID(track.album_id) && normalizeAlbumText(track.album) === albumTitle) return track;
  const artist = normalizeAlbumText(track.artist);
  const title = normalizeAlbumText(track.title);
  const duration = trackDurationSeconds(track);
  const candidates = (await Music.albums(`${albumName} ${track.artist}`.trim()))
    .filter((album) => discordAlbumID(album.id) && normalizeAlbumText(album.title) === albumTitle)
    .sort((a, b) => Number(normalizeAlbumText(b.artist) === artist) - Number(normalizeAlbumText(a.artist) === artist))
    .slice(0, 3);
  const matchingReleases = new Map<string, Track>();
  for (const candidate of candidates) {
    const album = await Music.album(candidate.id).catch(() => null);
    if (!album || album.id !== candidate.id || normalizeAlbumText(album.title) !== albumTitle) continue;
    const resolved = { ...track, album: album.title, album_id: album.id };
    if (album.tracks.some((song) => song.id === trackID)) return resolved;
    if (!artist || artist === "unknown artist" || normalizeAlbumText(album.artist) !== artist || duration <= 0) continue;
    const recordings = album.tracks.filter((song) => {
      const length = trackDurationSeconds(song);
      return normalizeAlbumText(song.title) === title && normalizeAlbumText(song.artist) === artist && length > 0 && Math.abs(length - duration) <= 3;
    });
    if (recordings.length === 1) matchingReleases.set(album.id, resolved);
  }
  return matchingReleases.size === 1 ? matchingReleases.values().next().value ?? null : null;
}
