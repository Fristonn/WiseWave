function subtitleParts(subtitle?: string) {
  return (subtitle || "").split(/\s*\u0007\s*|\s+[\u00b7\u2022\u2219]\s+/).map((part) => part.trim()).filter(Boolean);
}

export function searchSubtitle(subtitle: string | undefined, kind: string) {
  const parts = subtitleParts(subtitle);
  if (parts[0]?.toLowerCase() === kind) parts.shift();
  return parts.filter((part) => !/^[\d.,\s]+[kmb]?\s+(?:views?|plays?)$/i.test(part)).join(", ");
}
