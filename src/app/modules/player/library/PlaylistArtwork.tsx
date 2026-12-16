import { ListMusic } from "lucide-react";
import { Artwork } from "../../../shared/ui/Artwork";

export function PlaylistArtworkPlaceholder({ className = "" }: { className?: string }) {
  return <span className={`playlist-artwork-placeholder ${className}`} aria-hidden="true"><ListMusic /></span>;
}

export function PlaylistArtwork({ src, size, className = "", viewportOnly = false }: { src: string; size: number; className?: string; viewportOnly?: boolean }) {
  if (/^(data:|blob:)/i.test(src)) {
    return <span className={`artwork ${className}`}><img src={src} alt="" loading={viewportOnly ? "lazy" : undefined} /></span>;
  }
  return <Artwork src={src} size={size} className={className} viewportOnly={viewportOnly} />;
}
