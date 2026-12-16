import { Music, type SearchPage, type SearchPreview } from "../../../mygo";

const TTL_MS = 5 * 60 * 1000;
const MAX_ENTRIES = 64;
type Timed<T> = { value: T; expires: number };

const pageCache = new Map<string, Timed<SearchPage>>();
const pageInflight = new Map<string, Promise<SearchPage>>();
const previewCache = new Map<string, Timed<SearchPreview>>();
const previewInflight = new Map<string, Promise<SearchPreview>>();

let expiryTimer: number | undefined;
let disposed = false;

function scheduleExpiry() {
  if (disposed || expiryTimer !== undefined) return;
  let nextExpiry = Infinity;
  for (const cache of [pageCache, previewCache]) {
    for (const entry of cache.values()) nextExpiry = Math.min(nextExpiry, entry.expires);
  }
  if (Number.isFinite(nextExpiry)) {
    expiryTimer = window.setTimeout(sweepExpired, Math.max(0, nextExpiry - Date.now()));
  }
}

function sweepExpired() {
  expiryTimer = undefined;
  const now = Date.now();
  for (const cache of [pageCache, previewCache]) {
    for (const [key, entry] of cache) if (entry.expires <= now) cache.delete(key);
  }
  scheduleExpiry();
}

if (import.meta.hot) import.meta.hot.dispose(() => {
  disposed = true;
  window.clearTimeout(expiryTimer);
});

export function searchPageKey(query: string, params: string) {
  return JSON.stringify([query.trim().toLowerCase(), params]);
}

function readCache<T>(cache: Map<string, Timed<T>>, key: string): T | null {
  const entry = cache.get(key);
  if (!entry) return null;
  if (entry.expires <= Date.now()) {
    cache.delete(key);
    return null;
  }
  return entry.value;
}

function cachedLoad<T>(cache: Map<string, Timed<T>>, inflight: Map<string, Promise<T>>, key: string, load: () => Promise<T | null>): Promise<T> {
  const hit = readCache(cache, key);
  if (hit) return Promise.resolve(hit);
  const pending = inflight.get(key);
  if (pending) return pending;
  const request = load().then((value) => {
    if (!value) throw new Error("search returned no response");
    if (disposed) return value;
    if (cache.size >= MAX_ENTRIES) {
      const oldest = cache.keys().next().value;
      if (oldest !== undefined) cache.delete(oldest);
    }
    cache.set(key, { value, expires: Date.now() + TTL_MS });
    scheduleExpiry();
    return value;
  }).finally(() => { inflight.delete(key); });
  inflight.set(key, request);
  return request;
}

export function peekSearchPage(query: string, params: string) {
  return readCache(pageCache, searchPageKey(query, params));
}

export function loadSearchPage(query: string, params: string) {
  return cachedLoad(pageCache, pageInflight, searchPageKey(query, params), () => Music.searchPage(query, params, ""));
}

export function peekSearchSuggest(query: string) {
  return readCache(previewCache, searchPageKey(query, ""));
}

export function loadSearchSuggest(query: string) {
  return cachedLoad(previewCache, previewInflight, searchPageKey(query, ""), () => Music.searchPreview(query));
}
