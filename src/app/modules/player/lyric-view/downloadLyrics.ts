import { LyricsExport, type Record as LyricsRecord, type Track } from "../../../mygo";

function lyricFilename(track: Track, extension: "lrc" | "txt") {
  const name = [track.title.trim(), track.artist.trim()].filter(Boolean).join(" by ")
    .replace(/[<>:"/\\|?*\u0000-\u001f\u007f]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  const base = Array.from(name).slice(0, 100).join("").replace(/[. ]+$/, "") || "Lyrics";
  const reserved = /^(?:CON|PRN|AUX|NUL|COM[1-9¹²³]|LPT[1-9¹²³])(?:\.|$)/i.test(base);
  return (reserved ? "Lyrics - " : "") + base + "." + extension;
}

export async function downloadTrackLyrics(track: Track, record: LyricsRecord | null) {
  if (!record || record.instrumental) return "unavailable";
  const synced = record.type !== "plain" ? record.synced_lyrics.trim() : "";
  const plain = record.plain_lyrics.trim() || record.lines?.map((line) => line.text).join("\n").trim();
  const content = synced || plain;
  if (!content) return "unavailable";

  return await LyricsExport.save(lyricFilename(track, synced ? "lrc" : "txt"), content + "\n") ? "saved" : "cancelled";
}
