import type { Track } from "../../../mygo";
import { ArtistLinks } from "../shared/ArtistLinks";

export function SearchTrackMetadata({ track, subtitle, onArtist }: {
  track: Track;
  subtitle?: string;
  onArtist: (artist: { artist: string; artist_id?: string }) => void;
}) {
  if (!subtitle) return <ArtistLinks track={track} onOpen={onArtist} />;
  const artist = track.artist.trim();
  const index = artist ? subtitle.toLowerCase().indexOf(artist.toLowerCase()) : -1;
  if (index < 0) return subtitle;
  return <>{subtitle.slice(0, index)}<ArtistLinks track={track} onOpen={onArtist} />{subtitle.slice(index + artist.length)}</>;
}
