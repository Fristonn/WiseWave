import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Music2, User } from "lucide-react";

const failedUrls = new Map<string, number>();
const failedSources = new Map<string, number>();
const FAILURE_TTL = 30_000;
const MAX_QUEUED = 64;
const PRELOAD_TIMEOUT = 10_000;

function keyFor(url: string, wide: boolean) {
  return wide ? "wide:" + url : url;
}

function failureExpiry(cache: Map<string, number>, key: string) {
  const expiry = cache.get(key) ?? 0;
  return expiry > Date.now() ? expiry : 0;
}

function recordFailure(cache: Map<string, number>, key: string) {
  cache.delete(key);
  if (cache.size >= 1000) cache.delete(cache.keys().next().value!);
  cache.set(key, Date.now() + FAILURE_TTL);
}

export function resetArtworkFailures() {
  failedUrls.clear();
  failedSources.clear();
}

export function artworkRetryAt(src: string, wide = false) {
  return Math.max(failureExpiry(failedSources, keyFor(src, wide)), failureExpiry(failedUrls, keyFor(artworkURL(src), wide)));
}

function acceptsWide(src: string) {
  try { return isYtimg(new URL(src).hostname); } catch { return false; }
}

type LoadedArtwork = { url: string; width: number; height: number; requestedSize: number };
const loadedSources = new Map<string, LoadedArtwork[]>();
const MAX_ATTEMPTS = 2;

export function rememberLoadedArtwork(src: string, url: string, width: number, height: number, requestedSize: number) {
  if (!src || !url) return;
  const key = artworkURL(src, 1) || src;
  const previous = loadedSources.get(key) || [];
  const variants = [...previous.filter((item) => item.url !== url), { url, width, height, requestedSize }];
  variants.sort((a, b) => Math.min(a.width, a.height) - Math.min(b.width, b.height));
  if (variants.length > 4) variants.splice(1, variants.length - 4);
  if (loadedSources.size >= 1000 && !loadedSources.has(key)) loadedSources.delete(loadedSources.keys().next().value!);
  loadedSources.set(key, variants);
}

export function loadedArtworkSource(src: string, size?: number): string {
  return loadedVariant(artworkURL(src, 1) || src, size, acceptsWide(src));
}

function loadedVariant(key: string, size?: number, wide = false): string {
  const variants = loadedSources.get(key)?.filter((v) => isAcceptableCover(v.width, v.height, wide, size));
  if (!variants?.length) return "";
  return (size ? variants.find((item) => Math.min(item.width, item.height) >= size) || variants.at(-1) : variants.at(-1))?.url || "";
}

export function preferredArtworkURL(src: string, size: number, wide = acceptsWide(src)): string {
  const requested = artworkURL(src, size);
  const variants = loadedSources.get(artworkURL(src, 1) || src) || [];
  const cached = variants.find((item) => isAcceptableCover(item.width, item.height, wide, size) && (item.url === requested || (Math.min(item.width, item.height) >= size && Math.min(item.width, item.height) <= size * 1.5)));
  if (cached) return cached.url;
  return requested;
}

function markLoaded(url: string, src: string, width: number, height: number, requestedSize: number) {
  for (const wide of [true, false]) {
    if (!isAcceptableCover(width, height, wide, requestedSize)) continue;
    failedUrls.delete(keyFor(url, wide));
    failedSources.delete(keyFor(src, wide));
  }
  rememberLoadedArtwork(src, url, width, height, requestedSize);
}

function markFailed(url: string, src: string, wide: boolean) {
  recordFailure(failedUrls, keyFor(url, wide));
  const key = artworkURL(src, 1) || src;
  const variants = loadedSources.get(key);
  if (variants) loadedSources.set(key, variants.filter((item) => item.url !== url || !isAcceptableCover(item.width, item.height, wide)));
  if (loadedVariant(key, undefined, wide)) return;
  recordFailure(failedSources, keyFor(src, wide));
  if (!wide) window.dispatchEvent(new CustomEvent("wisewave-artwork-failed", { detail: { url, src } }));
}

function isYtimg(hostname: string) {
  return /(^|\.)ytimg\.com$/i.test(hostname);
}

function isAcceptableCover(width: number, height: number, allowWide = false, requestedSize = 48) {
  const minimum = Math.min(48, requestedSize);
  if (width < minimum || height < minimum) return false;
  if (allowWide) return true;
  const ratio = width / height;
  return ratio >= 0.88 && ratio <= 1.14;
}

export function artworkURL(src: string, size = 512) {
  try {
    const url = new URL(src);
    if (url.protocol !== "https:" && url.protocol !== "http:") return "";
    if (url.protocol === "http:") url.protocol = "https:";
    if (url.hostname === "c.saavncdn.com") {
      const pixels = size <= 50 ? 50 : size <= 150 ? 150 : 500;
      url.pathname = url.pathname.replace(/(?:50|150|500)x(?:50|150|500)/g, `${pixels}x${pixels}`);
      return url.href;
    }
    if (url.hostname.endsWith("mzstatic.com")) {
      url.pathname = url.pathname.replace(/\/(?:\{w\}x\{h\}|\d+x\d+)(?:bb|cw)(?:-\d+)?\.(?:jpe?g|png|webp)$/i, `/${size}x${size}bb.jpg`);
      return url.href;
    }
    if (url.hostname.endsWith(".googleusercontent.com") || url.hostname.endsWith(".ggpht.com")) {
      const sized = `=w${size}-h${size}-l90-rj`;
      if (/=(?:w\d+-h\d+|s\d+)/.test(url.pathname)) {
        url.pathname = url.pathname.replace(/=(?:w\d+-h\d+|s\d+).*$/, sized);
      } else if (/=(?:w\d+-h\d+|s\d+)/.test(url.search)) {
        url.search = url.search.replace(/=(?:w\d+-h\d+|s\d+).*$/, sized);
      } else if (url.pathname.includes("=")) {
        url.pathname = `${url.pathname.replace(/=.*$/, "")}${sized}`;
      } else {
        url.pathname = `${url.pathname}${sized}`;
      }
      return url.href;
    }
    if (isYtimg(url.hostname)) {
      url.pathname = url.pathname.replace(/(?:maxresdefault|sddefault|hq720|hqdefault|mqdefault|default)\.jpg$/i, "hqdefault.jpg");
      return url.href;
    }
    return url.href;
  } catch {
    return "";
  }
}

export function hasArtworkURL(src?: string): boolean {
  if (!src || (artworkRetryAt(src) && !loadedArtworkSource(src))) return false;
  try {
    const host = new URL(src).hostname;
    if (isYtimg(host)) return false;
  } catch {
    return false;
  }
  const url = artworkURL(src);
  return Boolean(url);
}

const preloadQueue: Array<{ url: string; src: string; size: number }> = [];
const pendingUrls = new Set<string>();
let preloading = 0;

const artworkObservers = new Map<string, { observer: IntersectionObserver; targets: Map<Element, () => void> }>();

function observeArtwork(element: Element, rootMargin: string, onVisible: () => void, scrollMargin = "300px 400px") {
  const key = `${rootMargin}|${scrollMargin}`;
  let group = artworkObservers.get(key);
  if (!group) {
    const targets = new Map<Element, () => void>();
    const options = { rootMargin, scrollMargin };
    const observer = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        if (entry.isIntersecting) targets.get(entry.target)?.();
      }
    }, options);
    group = { observer, targets };
    artworkObservers.set(key, group);
  }
  const { observer, targets } = group;
  const stop = () => {
    if (targets.get(element) !== reveal) return;
    targets.delete(element);
    observer.unobserve(element);
    if (targets.size === 0) {
      observer.disconnect();
      artworkObservers.delete(key);
    }
  };
  const reveal = () => { stop(); onVisible(); };
  targets.set(element, reveal);
  observer.observe(element);
  return stop;
}

function preloadArtwork(url: string, src: string, size: number) {
  const wide = acceptsWide(src);
  if (!url || pendingUrls.has(url) || failureExpiry(failedUrls, keyFor(url, wide)) || loadedArtworkSource(src, size) === url) return;
  if (preloadQueue.length >= MAX_QUEUED) pendingUrls.delete(preloadQueue.shift()!.url);
  pendingUrls.add(url);
  preloadQueue.push({ url, src, size });
  warmArtwork();
}

export function preloadArtworkSource(src: string, size: number) {
  preloadArtwork(preferredArtworkURL(src, size * 2), src, size * 2);
}

function warmArtwork() {
  while (preloading < 4 && preloadQueue.length) {
    const item = preloadQueue.shift()!;
    const image = new Image();
    preloading++;
    image.referrerPolicy = "no-referrer";
    image.fetchPriority = "low";
    let settled = false;
    const timeout = window.setTimeout(() => finish(false), PRELOAD_TIMEOUT);
    const finish = (loaded: boolean) => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timeout);
      image.onload = null;
      image.onerror = null;
      if (!loaded) image.removeAttribute("src");
      let allowWide = false;
      try { allowWide = isYtimg(new URL(item.url).hostname); } catch {}
      if (loaded && isAcceptableCover(image.naturalWidth, image.naturalHeight, allowWide, item.size)) markLoaded(item.url, item.src, image.naturalWidth, image.naturalHeight, item.size);
      pendingUrls.delete(item.url);
      preloading--;
      warmArtwork();
    };
    image.onload = () => finish(true);
    image.onerror = () => finish(false);
    image.src = item.url;
  }
}

export function Artwork({ src, size, className = "", lazy = false, viewportOnly = false, rootMargin = "1200px 800px", onFail, placeholder, allowNonSquare = false }: { src: string; size: number; className?: string; lazy?: boolean; viewportOnly?: boolean; rootMargin?: string; onFail?: () => void; placeholder?: "music" | "user" | ReactNode; allowNonSquare?: boolean }) {
  const deferred = lazy || viewportOnly;
  const density = Math.min(2, Math.max(1, window.devicePixelRatio * (Number.parseFloat(document.documentElement.style.zoom) || 1)));
  const requestedSize = Math.ceil(size * density);
  const allowWide = useMemo(() => allowNonSquare || acceptsWide(src), [src, allowNonSquare]);
  const url = useMemo(() => preferredArtworkURL(src, requestedSize, allowWide), [src, requestedSize, allowWide]);
  const sourceKey = useMemo(() => artworkURL(src, 1) || src, [src]);
  const cached = loadedVariant(sourceKey, requestedSize, allowWide);
  const identity = keyFor(url, allowWide);
  const ref = useRef<HTMLSpanElement>(null);
  const visibleSource = useRef(src);
  const retryTimer = useRef<number | null>(null);
  const [visible, setVisible] = useState(!deferred || (!viewportOnly && cached === url));
  const [retry, setRetry] = useState({ url, attempt: 0 });
  const attempt = retry.url === url ? retry.attempt : 0;
  const [, refresh] = useState(0);
  const canLoad = !viewportOnly || (visible && visibleSource.current === src);
  const isLoaded = Boolean(url && cached === url);
  const failedUntil = Math.max(failureExpiry(failedUrls, identity), cached ? 0 : failureExpiry(failedSources, keyFor(src, allowWide)));
  const isFailed = !url || (!isLoaded && failedUntil > 0);
  const preview = cached !== url ? cached : "";
  const loading = Boolean(url && !isLoaded && !isFailed && !preview);
  const imageSrc = attempt > 0 && url ? `${url}${url.includes("?") ? "&" : "?"}retry=${attempt}` : url;

  useEffect(() => {
    if (retryTimer.current !== null) {
      window.clearTimeout(retryTimer.current);
      retryTimer.current = null;
    }
    setRetry({ url, attempt: 0 });
    const sameSource = visibleSource.current === src;
    visibleSource.current = src;
    setVisible((previous) => !deferred || (!viewportOnly && Boolean(url && cached === url)) || (sameSource && previous));
  }, [url, src, deferred, viewportOnly, allowWide]);

  useEffect(() => {
    if (!url || !isFailed) return;
    const retryNow = () => {
      failedUrls.delete(identity);
      failedSources.delete(keyFor(src, allowWide));
      setRetry({ url, attempt: 0 });
    };
    const timeout = window.setTimeout(() => setRetry({ url, attempt: 0 }), Math.max(1, failedUntil - Date.now() + 1));
    window.addEventListener("online", retryNow);
    return () => {
      window.clearTimeout(timeout);
      window.removeEventListener("online", retryNow);
    };
  }, [url, src, allowWide, identity, isFailed, failedUntil]);

  useEffect(() => {
    if (canLoad && isFailed && !cached) onFail?.();
  }, [cached, canLoad, isFailed, onFail]);

  useEffect(() => {
    if (isFailed || !deferred || visible || !ref.current) return;
    return viewportOnly
      ? observeArtwork(ref.current, "120px", () => setVisible(true), "0px")
      : observeArtwork(ref.current, rootMargin, () => setVisible(true));
  }, [deferred, rootMargin, src, viewportOnly, visible, isFailed]);

  useEffect(() => () => {
    if (retryTimer.current !== null) window.clearTimeout(retryTimer.current);
  }, []);

  if ((!url || isFailed) && !cached) {
    const fallback = placeholder === "user" ? <User size="50%" /> : placeholder === "music" ? <Music2 size="50%" /> : placeholder;
    return <span className={`artwork ${className}`} aria-busy={false} aria-hidden="true">{fallback}</span>;
  }

  return <span ref={ref} className={`artwork ${className}`} data-loading={loading || undefined} aria-busy={loading}>
    {canLoad && preview && <img className="artwork-preview loaded" src={preview} alt="" referrerPolicy="no-referrer" decoding="sync" />}
    {canLoad && !isFailed && (visible || isLoaded) && <img
      key={`${identity}:${attempt}`}
      src={imageSrc}
      alt=""
      referrerPolicy="no-referrer"
      decoding={isLoaded ? "sync" : "async"}
      className={isLoaded ? "loaded" : ""}
      onLoad={(event) => {
        const image = event.currentTarget;
        if (isAcceptableCover(image.naturalWidth, image.naturalHeight, allowWide, requestedSize)) {
          markLoaded(url, src, image.naturalWidth, image.naturalHeight, requestedSize);
          refresh((v) => v + 1);
          return;
        }
        markFailed(url, src, allowWide);
        refresh((v) => v + 1);
      }}
      onError={() => {
        if (attempt + 1 >= MAX_ATTEMPTS) {
          markFailed(url, src, allowWide);
          refresh((v) => v + 1);
          return;
        }
        if (retryTimer.current !== null) window.clearTimeout(retryTimer.current);
        retryTimer.current = window.setTimeout(() => {
          retryTimer.current = null;
          setRetry({ url, attempt: attempt + 1 });
        }, 450 * (attempt + 1));
      }}
    />}
  </span>;
}
