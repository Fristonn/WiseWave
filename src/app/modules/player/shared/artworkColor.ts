import { useEffect, useState } from "react";
import type { Track } from "../../../mygo";
import { preferredArtworkURL } from "../../../shared/ui/Artwork";

export interface LyricsTheme {
  background: string;
  activeText: string;
  inactiveText: string;
  flipbookFill: string;
  gradient: string;
}

export const DEFAULT_LYRICS_THEME: LyricsTheme = {
  background: "#58001b",
  activeText: "#ffffff",
  inactiveText: "#c99093",
  flipbookFill: "#d8a5b2",
  gradient: "linear-gradient(to bottom, #58001b 0%, #2c222a 60%, #0c0c0c 100%)",
};

export const DEFAULT_PLAYLIST_THEME: LyricsTheme = {
  background: "#343343",
  activeText: "#ffffff",
  inactiveText: "#a4a4a4",
  flipbookFill: "#d8d8dc",
  gradient: "linear-gradient(to bottom, #343343 0%, #202028 60%, #0c0c0c 100%)",
};

const themeCache = new Map<string, { theme: LyricsTheme; expiresAt: number }>();
const pendingThemes = new Map<string, Promise<LyricsTheme>>();
const MAX_CACHE_SIZE = 250;
const FAILED_THEME_TTL = 30_000;

function cacheTheme(url: string, theme: LyricsTheme, expiresAt = Infinity): LyricsTheme {
  themeCache.delete(url);
  if (themeCache.size >= MAX_CACHE_SIZE) {
    const oldest = themeCache.keys().next().value;
    if (oldest !== undefined) themeCache.delete(oldest);
  }
  themeCache.set(url, { theme, expiresAt });
  return theme;
}

function cachedTheme(url: string): LyricsTheme | undefined {
  const entry = themeCache.get(url);
  return entry && entry.expiresAt > Date.now() ? entry.theme : undefined;
}

function rgbToHsl(r: number, g: number, b: number): [number, number, number] {
  r /= 255;
  g /= 255;
  b /= 255;
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  let h = 0;
  let s = 0;
  const l = (max + min) / 2;

  if (max !== min) {
    const d = max - min;
    s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
    switch (max) {
      case r:
        h = (g - b) / d + (g < b ? 6 : 0);
        break;
      case g:
        h = (b - r) / d + 2;
        break;
      case b:
        h = (r - g) / d + 4;
        break;
    }
    h /= 6;
  }
  return [Math.round(h * 360), s, l];
}

function hslToHex(h: number, s: number, l: number): string {
  const a = s * Math.min(l, 1 - l);
  const f = (n: number) => {
    const k = (n + h / 30) % 12;
    const color = l - a * Math.max(Math.min(k - 3, 9 - k, 1), -1);
    return Math.round(255 * color).toString(16).padStart(2, "0");
  };
  return `#${f(0)}${f(8)}${f(4)}`;
}

interface ColorBucket {
  rSum: number;
  gSum: number;
  bSum: number;
  count: number;
}

interface Swatch {
  r: number;
  g: number;
  b: number;
  h: number;
  s: number;
  l: number;
  population: number;
}

export function extractArtworkTheme(imageUrl: string): Promise<LyricsTheme> {
  if (!imageUrl) return Promise.resolve(DEFAULT_LYRICS_THEME);
  const cached = cachedTheme(imageUrl);
  if (cached) return Promise.resolve(cached);
  const pending = pendingThemes.get(imageUrl);
  if (pending) return pending;
  const request = loadArtworkTheme(imageUrl).finally(() => pendingThemes.delete(imageUrl));
  pendingThemes.set(imageUrl, request);
  return request;
}

async function loadArtworkTheme(imageUrl: string): Promise<LyricsTheme> {
  try {
    const img = new Image();
    if (/^https?:/i.test(imageUrl)) {
      img.crossOrigin = "anonymous";
      img.referrerPolicy = "no-referrer";
    }

    await new Promise<void>((resolve, reject) => {
      const cleanup = () => {
        clearTimeout(timeoutId);
        img.onload = null;
        img.onerror = null;
      };
      const done = () => {
        cleanup();
        resolve();
      };
      const fail = () => {
        cleanup();
        reject(new Error("Image failed to load"));
      };
      const timeoutId = setTimeout(() => {
        fail();
        img.removeAttribute("src");
      }, 4000);
      img.onload = done;
      img.onerror = fail;
      img.src = imageUrl;
      if (img.complete && img.naturalWidth > 0) done();
    });

    const canvas = document.createElement("canvas");
    const sampleSize = 48;
    canvas.width = sampleSize;
    canvas.height = sampleSize;
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    if (!ctx) return cacheTheme(imageUrl, DEFAULT_LYRICS_THEME, Date.now() + FAILED_THEME_TTL);

    ctx.drawImage(img, 0, 0, sampleSize, sampleSize);
    const imageData = ctx.getImageData(0, 0, sampleSize, sampleSize);
    const pixels = imageData.data;

    const quantizedBuckets = new Map<number, ColorBucket>();
    let totalSamples = 0;

    for (let i = 0; i < pixels.length; i += 4) {
      const a = pixels[i + 3];
      if (a < 128) continue;

      const r = pixels[i];
      const g = pixels[i + 1];
      const b = pixels[i + 2];

      const [, , l] = rgbToHsl(r, g, b);
      if (l < 0.06 || l > 0.94) continue;

      const key = ((r >> 3) << 10) | ((g >> 3) << 5) | (b >> 3);
      let bucket = quantizedBuckets.get(key);
      if (!bucket) {
        bucket = { rSum: 0, gSum: 0, bSum: 0, count: 0 };
        quantizedBuckets.set(key, bucket);
      }
      bucket.rSum += r;
      bucket.gSum += g;
      bucket.bSum += b;
      bucket.count += 1;
      totalSamples += 1;
    }

    if (totalSamples === 0 || quantizedBuckets.size === 0) {
      return cacheTheme(imageUrl, DEFAULT_LYRICS_THEME);
    }

    const sortedBuckets = Array.from(quantizedBuckets.values()).sort((a, b) => b.count - a.count);

    const swatches: Swatch[] = [];
    for (const b of sortedBuckets.slice(0, 32)) {
      const r = Math.round(b.rSum / b.count);
      const g = Math.round(b.gSum / b.count);
      const blue = Math.round(b.bSum / b.count);
      const [h, s, l] = rgbToHsl(r, g, blue);

      const existing = swatches.find(
        (sw) => {
          const hueDifference = Math.abs(sw.h - h);
          const hueDistance = Math.min(hueDifference, 360 - hueDifference);
          return Math.hypot(sw.r - r, sw.g - g, sw.b - blue) < 32 || (hueDistance < 18 && Math.abs(sw.s - s) < 0.22);
        }
      );
      if (existing) {
        existing.population += b.count;
      } else {
        swatches.push({ r, g, b: blue, h, s, l, population: b.count });
      }
    }

    const chromaticSwatches = swatches.filter((sw) => sw.s >= 0.18);
    const candidatePool = chromaticSwatches.length > 0 ? chromaticSwatches : swatches;

    const maxPop = Math.max(...candidatePool.map((s) => s.population), 1);

    let bestSwatch = candidatePool[0];
    let bestScore = -1;

    for (const sw of candidatePool) {
      const saturationScore = sw.s * 0.55;
      const populationScore = Math.sqrt(sw.population / maxPop) * 0.25;
      const midtoneScore = Math.max(0, 1 - Math.abs(sw.l - 0.45) * 1.5) * 0.20;
      const score = saturationScore + populationScore + midtoneScore;
      if (score > bestScore) {
        bestScore = score;
        bestSwatch = sw;
      }
    }

    const h = bestSwatch.h;
    const rawSat = bestSwatch.s;
    let background: string;
    let midColor: string;
    let activeText: string;
    let inactiveText: string;
    let flipbookFill: string;

    if (rawSat < 0.15) {
      background = "#242428";
      midColor = "#161619";
      activeText = "#ffffff";
      inactiveText = "rgba(255, 255, 255, 0.48)";
      flipbookFill = "#d8d8dc";
    } else {
      const bgSat = Math.min(Math.max(rawSat * 0.75, 0.26), 0.38);
      const bgLight = 0.23;
      const midSat = bgSat * 0.46;
      const midLight = 0.15;
      background = hslToHex(h, bgSat, bgLight);
      midColor = hslToHex(h, midSat, midLight);
      activeText = "#ffffff";
      inactiveText = hslToHex(h, Math.min(bgSat * 0.5, 0.35), 0.75);
      flipbookFill = hslToHex(h, Math.min(bgSat, 0.65), 0.82);
    }

    const gradient = `linear-gradient(to bottom, ${background} 0%, ${midColor} 60%, #0c0c0c 100%)`;

    const theme: LyricsTheme = {
      background,
      activeText,
      inactiveText,
      flipbookFill,
      gradient,
    };

    return cacheTheme(imageUrl, theme);
  } catch {
    return cacheTheme(imageUrl, DEFAULT_LYRICS_THEME, Date.now() + FAILED_THEME_TTL);
  }
}

export function useImageTheme(imageUrl: string | null | undefined, fallback: LyricsTheme = DEFAULT_LYRICS_THEME): LyricsTheme {
  const artworkUrl = imageUrl || "";
  const [result, setResult] = useState<{ url: string; theme: LyricsTheme }>({ url: "", theme: fallback });

  useEffect(() => {
    if (!artworkUrl) return;
    let cancelled = false;
    let timer: number | undefined;
    let remaining = 2;
    const load = async () => {
      const theme = await extractArtworkTheme(artworkUrl);
      if (cancelled) return;
      setResult({ url: artworkUrl, theme });
      if (theme === DEFAULT_LYRICS_THEME && remaining-- > 0) {
        const retryAt = themeCache.get(artworkUrl)?.expiresAt ?? Date.now() + FAILED_THEME_TTL;
        timer = window.setTimeout(load, Math.max(1, retryAt - Date.now() + 1));
      }
    };
    void load();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [artworkUrl]);

  const cached = cachedTheme(artworkUrl);
  if (cached) return cached === DEFAULT_LYRICS_THEME ? fallback : cached;
  return result.url === artworkUrl && result.theme !== DEFAULT_LYRICS_THEME ? result.theme : fallback;
}

export function useArtworkTheme(track: Track | null | undefined): LyricsTheme {
  const rawUrl = track?.album_art_url || "";
  return useImageTheme(preferredArtworkURL(rawUrl, 256) || rawUrl || null, DEFAULT_LYRICS_THEME);
}
