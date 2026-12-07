import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import { setImmediate as flush } from "node:timers/promises";
import { test } from "node:test";

const mockKey = Symbol.for("wisewave.runtime.tests");
const mocks = globalThis[mockKey] = {};
const moduleFor = (source) => ({
  url: "data:text/javascript," + encodeURIComponent("const mocks = globalThis[Symbol.for('wisewave.runtime.tests')];\n" + source),
  shortCircuit: true,
});
const hooks = registerHooks({
  resolve(specifier, context, resolve) {
    const parent = context.parentURL ?? "";
    if (parent.endsWith("/useDownloads.ts")) {
      if (specifier === "react") {
        return moduleFor("export const { useState, useRef, useEffect, useCallback } = mocks.react;");
      }
      if (specifier === "mygo-runtime") return moduleFor("export const isMyGo = () => false;");
      if (specifier.endsWith("/Snackbar")) return moduleFor("export const useSnackbar = () => mocks.notify;");
    }
    if (specifier.endsWith("/mygo")) return moduleFor("export const Music = mocks.music; export const events = {};");
    if (specifier.endsWith("/personalization/taste")) {
      return moduleFor(`
        export const loadTaste = () => mocks.loadTaste();
        export const cachedRelations = (id) => mocks.relations.get(id);
        export const uniqueRecommendations = (items) => items;
        export const rankTaste = (items) => items;
        export const diversifyTracks = (items) => items;
      `);
    }
    if (specifier.endsWith("/Artwork")) return moduleFor("export const preferredArtworkURL = (url) => url;");
    if (parent.endsWith("/useDownloads.ts") && specifier.endsWith("/trackDuration")) {
      return resolve(specifier + ".ts", context);
    }
    return resolve(specifier, context);
  },
});

function deferred() {
  let resolve, reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

const requests = [];
const downloads = [];
mocks.music = {
  listDownloads() {
    const request = deferred();
    requests.push(request);
    return request.promise;
  },
  download(track) {
    downloads.push(track.id);
    return mocks.download(track);
  },
  related(id) {
    return mocks.related(id);
  },
};
mocks.relations = new Map();
mocks.loadTaste = () => Promise.resolve();

let states, refs, mounted, effects, stateIndex, refIndex;
mocks.react = {
  useState(initial) {
    const index = stateIndex++;
    if (!mounted) states[index] = initial;
    return [states[index], (update) => { states[index] = typeof update === "function" ? update(states[index]) : update; }];
  },
  useRef(initial) {
    const index = refIndex++;
    if (!mounted) refs[index] = { current: initial };
    return refs[index];
  },
  useEffect(effect) {
    if (!mounted) effects.push(effect);
  },
  useCallback(callback) {
    return callback;
  },
};

const { useDownloads } = await import("../src/app/modules/player/downloads/useDownloads.ts");
const { extractArtworkTheme, DEFAULT_LYRICS_THEME } = await import("../src/app/modules/player/shared/artworkColor.ts");
const { loadRelatedTracks, loadMix, supportsRelatedTracks } = await import("../src/app/modules/player/shared/relatedTracks.ts");
hooks.deregister();

function renderDownloads() {
  stateIndex = refIndex = 0;
  const view = useDownloads();
  if (!mounted) {
    mounted = true;
    for (const effect of effects) effect();
  }
  return view;
}

function mountDownloads(t) {
  states = [];
  refs = [];
  effects = [];
  mounted = false;
  requests.length = downloads.length = 0;
  mocks.notify = () => {};
  globalThis.window = globalThis.document = { addEventListener() {}, removeEventListener() {} };
  t.after(() => { delete globalThis.window; delete globalThis.document; });
  return renderDownloads();
}

test("only the latest download list request can change loading, errors, or rows", async (t) => {
  const view = mountDownloads(t);
  view.reload();
  requests[0].reject(new Error("old failure"));
  await flush();
  assert.equal(renderDownloads().loading, true);
  assert.equal(renderDownloads().error, "");

  view.reload();
  requests[2].resolve([{ id: "new" }]);
  await flush();
  requests[1].reject(new Error("late failure"));
  await flush();
  assert.deepEqual(renderDownloads().saved, [{ id: "new" }]);
  assert.equal(renderDownloads().loading, false);
  assert.equal(renderDownloads().error, "");
});

const song = (id) => ({ id, title: id, artist: "Artist", album: "Album", duration: "3:00", duration_seconds: 180, album_art_url: "" });
const savedResult = (track) => ({
  track_id: track.id, title: track.title, artist: track.artist, album: track.album,
  audio_file_path: "C:\\music\\song.m4a", file_size_bytes: 1024,
});

test("download success survives a list failure and an unexpected rejection cannot poison the queue", async (t) => {
  mountDownloads(t);
  requests[0].resolve([]);
  mocks.notify = () => { throw new Error("unexpected notification failure"); };
  mocks.download = (track) => track.id === "bad"
    ? Promise.reject(new Error("download failed"))
    : Promise.resolve(savedResult(track));
  await flush();
  const current = renderDownloads();
  current.download(song("bad"));
  current.download(song("good"));
  current.download(song("next"));
  await flush();
  assert.deepEqual(downloads, ["bad", "good"]);
  assert.equal(renderDownloads().state("good"), "saved");
  requests.at(-1).reject(new Error("listing failed"));
  await flush();
  assert.deepEqual(downloads, ["bad", "good", "next"]);
  assert.equal(renderDownloads().state("good"), "saved");
  assert.equal(renderDownloads().state("bad"), "failed");
  assert.equal(renderDownloads().error, "couldn't load your downloads. try again");
  requests.at(-1).resolve([{ id: "good" }, { id: "next" }]);
  await flush();
  assert.equal(renderDownloads().error, "");
});

test("an unexpected error processing a saved download removes the pending row", async (t) => {
  const view = mountDownloads(t);
  requests[0].resolve([]);
  const next = deferred();
  const track = song("saved-without-details");
  mocks.download = (item) => item.id === track.id
    ? Promise.resolve({ ...savedResult(item), audio_file_path: undefined })
    : next.promise;
  await flush();
  view.download(track);
  view.download(song("next"));
  await flush();
  assert.deepEqual(downloads, [track.id, "next"]);
  assert.equal(renderDownloads().jobs.some((job) => job.track.id === track.id), false);
  assert.equal(renderDownloads().state(track.id), "saved");
  requests[1].reject(new Error("list unavailable"));
  await flush();
  assert.equal(renderDownloads().state(track.id), "saved");
  assert.equal(renderDownloads().error, "couldn't load your downloads. try again");
  view.download(track);
  next.resolve(savedResult(song("next")));
  await flush();
  assert.deepEqual(downloads, [track.id, "next"]);
  requests[2].resolve([{ id: track.id }, { id: "next" }]);
  await flush();
  assert.equal(renderDownloads().jobs.length, 0);
});

function installImages(t, pixelData) {
  const images = [];
  globalThis.Image = class {
    constructor() {
      images.push(this);
    }
    set src(value) {
      this.source = value;
      if (value.startsWith("timeout")) return;
      queueMicrotask(() => value.startsWith("bad") ? this.onerror?.() : this.onload?.());
    }
    removeAttribute(name) {
      assert.equal(name, "src");
      delete this.source;
    }
  };
  globalThis.document = {
    createElement: () => ({
      getContext: () => ({
        drawImage: (img) => { mocks.drawn = img.source; },
        getImageData: () => ({ data: pixelData(mocks.drawn) }),
      }),
    }),
  };
  t.after(() => { delete globalThis.Image; delete globalThis.document; });
  return images;
}

test("unsuitable artwork obeys the cache limit and failed extraction can retry after a cooldown", async (t) => {
  const images = installImages(t, () => []);
  for (let index = 0; index <= 250; index++) {
    assert.equal(await extractArtworkTheme("transparent-" + index), DEFAULT_LYRICS_THEME);
  }
  await extractArtworkTheme("transparent-0");
  assert.equal(images.length, 252);

  const clock = t.mock.method(Date, "now", () => 1000);
  await Promise.all([extractArtworkTheme("bad-art"), extractArtworkTheme("bad-art")]);
  await extractArtworkTheme("bad-art");
  assert.equal(images.length, 253);
  clock.mock.mockImplementation(() => 31_001);
  await extractArtworkTheme("bad-art");
  assert.equal(images.length, 254);
});

test("artwork timeout detaches handlers and abandons the image source", async (t) => {
  const images = installImages(t, () => []);
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const pending = extractArtworkTheme("timeout-art");
  t.mock.timers.tick(4000);
  assert.equal(await pending, DEFAULT_LYRICS_THEME);
  assert.equal(images[0].source, undefined);
  assert.equal(images[0].onload, null);
  assert.equal(images[0].onerror, null);
});

test("palette grouping combines red swatches across zero degrees", async (t) => {
  const red = [220, 30, 38, 255];
  const pixels = (color, count) => Array.from({ length: count }, () => color).flat();
  installImages(t, (url) => url === "red-reference"
    ? red
    : [...pixels(red, 42), ...pixels([170, 27, 24, 255], 40), ...pixels([25, 172, 138, 255], 57)]);
  assert.deepEqual(await extractArtworkTheme("red-composite"), await extractArtworkTheme("red-reference"));
});

test("explicit related refresh does new work and coalesces concurrent explicit requests", async () => {
  const id = "refreshTest";
  const taste = deferred();
  mocks.loadTaste = () => taste.promise;
  let lookups = 0;
  mocks.related = () => {
    lookups++;
    return Promise.resolve([song("fresh")]);
  };
  const ordinary = loadRelatedTracks(id);
  const refresh = loadRelatedTracks(id, true);
  assert.equal(loadRelatedTracks(id, true), refresh);
  mocks.relations.set(id, { tracks: [song("cached")], fetchedAt: Date.now() });
  taste.resolve();
  assert.deepEqual(await ordinary, [song("cached")]);
  assert.deepEqual(await refresh, [song("fresh")]);
  assert.equal(lookups, 1);
});

test("automatic recommendations can use stale data while an explicit refresh reports failure", async () => {
  const id = "staleTest01";
  mocks.relations.set(id, { tracks: [song("older")], fetchedAt: 0 });
  mocks.related = () => Promise.reject(new Error("network down"));
  assert.deepEqual(await loadRelatedTracks(id), [song("older")]);
  await assert.rejects(loadRelatedTracks(id, true), /network down/);
  await assert.rejects(loadMix(song(id), [], [song("fallback")], false, true), /network down/);
  assert.equal(supportsRelatedTracks("saavn:song"), false);
  assert.deepEqual(await loadMix(song("saavn:song"), [], [song("fallback")]), [song("saavn:song"), song("fallback")]);
});
