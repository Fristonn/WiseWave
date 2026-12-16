import type { Track } from "../../../mygo";

function validSeconds(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) && value >= 1 && value <= 86400 ? Math.floor(value) : 0;
}

export function trackDurationSeconds(track: Pick<Track, "duration" | "duration_seconds"> | null | undefined): number {
  const seconds = validSeconds(track?.duration_seconds);
  if (seconds || typeof track?.duration !== "string") return seconds;
  const duration = track.duration.trim();
  if (!/^\d{1,4}:[0-5]\d(?::[0-5]\d)?$/.test(duration)) return 0;
  return validSeconds(duration.split(":").reduce((total, part) => total * 60 + Number(part), 0));
}

export function formatDurationSeconds(seconds: number): string {
  const total = validSeconds(seconds);
  if (!total) return "";
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const remainder = String(total % 60).padStart(2, "0");
  return hours ? `${hours}:${String(minutes).padStart(2, "0")}:${remainder}` : `${minutes}:${remainder}`;
}

export function trackDurationLabel(track: Pick<Track, "duration" | "duration_seconds"> | null | undefined, empty = "-"): string {
  const formatted = formatDurationSeconds(trackDurationSeconds(track));
  if (formatted) return formatted;
  if (track?.duration && typeof track.duration === "string" && !track.duration.includes(":") && track.duration.trim()) return track.duration.trim();
  return empty;
}

export function withTrackDuration<T extends Pick<Track, "duration" | "duration_seconds">>(track: T, seconds: number): T {
  const total = validSeconds(seconds);
  if (!total) return track;
  return { ...track, duration_seconds: total, duration: formatDurationSeconds(total) };
}
