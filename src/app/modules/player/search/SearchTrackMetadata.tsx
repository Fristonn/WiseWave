import type { Track } from "../../../mygo";
import { ArtistLinks } from "../shared/ArtistLinks";

function subtitleParts(subtitle?: string) {
  return (subtitle || "").split(/\s*\u0007\s*|\s+[\u00b7\u2022\u2219]\s+/).map((part) => part.trim()).filter(Boolean);
}

function artistCreditKey(credit: string) {
  return credit.toLowerCase().replace(/\s*,\s*|\s+(?:&|and|feat\.?|ft\.?)\s+/g, ",").trim();
}

export function searchSubtitle(subtitle: string | undefined, kind: string) {
  const parts = subtitleParts(subtitle);
  if (parts[0]?.toLowerCase() === kind) parts.shift();
  return parts.join(", ");
}

export function SearchTrackMetadata({ track, subtitle, onArtist, hideCounts = false }: {
  track: Track;
  subtitle?: string;
  onArtist: (artist: { artist: string; artist_id?: string }) => void;
  hideCounts?: boolean;
}) {
  const artist = track.artist.trim();
  const parts = subtitleParts(subtitle);
  if (/^(?:song|track|video|music video)$/i.test(parts[0] || "") && (parts.length > 1 || parts[0]?.toLowerCase() !== artist.toLowerCase())) {
    parts.shift();
  }
  const shown = parts.filter((part) => !hideCounts || !/^(?:[\d.,\s]+[kmb]?\s+(?:views?|plays?)|\d{1,2}:\d{2}(?::\d{2})?)$/i.test(part));
  const linked = artist ? shown.findIndex((part) => artistCreditKey(part) === artistCreditKey(artist)) : -1;
  if (linked >= 0) {
    const before = shown.slice(0, linked).join(", ");
    const after = shown.slice(linked + 1).join(", ");
    return <>{before && before + ", "}<ArtistLinks track={track} onOpen={onArtist} />{after && ", " + after}</>;
  }
  const text = shown.join(", ");
  if (!text) return <ArtistLinks track={track} onOpen={onArtist} />;
  const index = artist ? text.toLowerCase().indexOf(artist.toLowerCase()) : -1;
  if (index < 0) return artist ? <><ArtistLinks track={track} onOpen={onArtist} />, {text}</> : text;
  return <>{text.slice(0, index)}<ArtistLinks track={track} onOpen={onArtist} />{text.slice(index + artist.length)}</>;
}
