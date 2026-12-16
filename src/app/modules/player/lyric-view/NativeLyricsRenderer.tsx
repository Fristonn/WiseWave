"use client";

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { LyricCredit } from "./LyricCredit";
import { PlayerAlert } from "../shared/PlayerAlert";
import type { Record as LyricsRecord } from "../../../mygo";
import { AudioLines } from "lucide-react";
import type { LyricLine, LyricsType, Track } from "../../../types/lyricRenderer";
import type { PlaybackClock } from "./playbackClock";
import { createLyricWords, findActiveLyricIndex } from "./lyricAnimation";

interface RendererSyllable {
  text: string;
  timestamp: number;
  endtime: number;
  part: boolean;
  lineSynced: boolean;
}

interface RendererLine {
  text: RendererSyllable[];
  background: boolean;
  backgroundText: RendererSyllable[];
  oppositeTurn: boolean;
  timestamp: number;
  endtime: number;
  isWordSynced: boolean;
  followedBySectionCue?: boolean;
}

interface RendererState {
  currentTime: number;
  reducedMotion: boolean;
  noAutoAlternates: boolean;
  noBlur: boolean;
  autoScroll: boolean;
  interpolate: boolean;
  isLoading: boolean;
  lyrics: RendererLine[];
}

interface LyricsElement extends HTMLElement, RendererState {
  focusPosition?: number;
  updateComplete: Promise<boolean>;
  resumeFollowing: () => void;
  syncWordWipes: (time: number) => void;
  findInstrumentalGapAt: (time: number) => { insertBeforeIndex: number } | null;
}

let rendererPromise: Promise<void> | undefined;

function loadRenderer() {
  if (customElements.get("wisewave-lyrics")) return Promise.resolve();
  if (rendererPromise) return rendererPromise;
  rendererPromise = import("./lyricsWebComponent")
    .then(() => {
      if (customElements.get("wisewave-lyrics")) return;
      const Renderer = customElements.get("am-lyrics");
      if (!Renderer) throw new Error("Lyrics renderer unavailable");
      class LocalLyrics extends Renderer {
        fetchLyrics() {
          return Promise.resolve();
        }
      }
      customElements.define("wisewave-lyrics", LocalLyrics);
    })
    .catch((error) => {
      rendererPromise = undefined;
      throw error;
    });
  return rendererPromise;
}

function buildSyllables(line: LyricLine, end: number, wordSynced: boolean): RendererSyllable[] {
  const text = line.text.trim();
  if (wordSynced && line.syllables?.length && text && text !== "♪") {
    const units = createLyricWords(line).flatMap((word) => word.units);
    const unitText = units.map((unit) => unit.text).join("");
    const comparable = /[\p{P}\s]/gu;
    if (units.length && (line.accompanimentLines?.length || unitText.replace(comparable, "") === text.replace(comparable, ""))) {
      return units.map((unit) => ({
        text: unit.text,
        timestamp: unit.start,
        endtime: unit.end,
        part: !/\s$/u.test(unit.text),
        lineSynced: false,
      }));
    }
  }
  return [{
    text: text ? line.text : "♪",
    timestamp: line.startTimeMs ?? 0,
    endtime: end,
    part: false,
    lineSynced: true,
  }];
}

function normalizeRendererLines(lines: LyricLine[], duration: number): LyricLine[] {
  const normalized: LyricLine[] = [];
  for (const [index, line] of lines.entries()) {
    if (line.text.trim()) {
      normalized.push(line);
      continue;
    }
    const nextStart = lines[index + 1]?.startTimeMs;
    const endTimeMs = nextStart != null && nextStart > (line.startTimeMs ?? 0) ? nextStart : line.endTimeMs || duration;
    const empty = { ...line, endTimeMs };
    const previous = normalized[normalized.length - 1];
    if (previous && !previous.text.trim()) {
      previous.endTimeMs = empty.endTimeMs;
      previous.accompanimentLines = [
        ...(previous.accompanimentLines ?? []),
        ...(empty.accompanimentLines ?? []),
      ];
    } else normalized.push(empty);
  }
  return normalized;
}

function buildLines(lines: LyricLine[], wordSynced: boolean, duration: number): RendererLine[] {
  return lines.map((line, index) => {
    const end =
      line.endTimeMs ??
      line.syllables?.[line.syllables.length - 1]?.endTimeMs ??
      lines[index + 1]?.startTimeMs ??
      duration;
    const backgroundText: RendererSyllable[] = [];
    const phrases = [...(line.accompanimentLines ?? [])].sort((a, b) => (a.startTimeMs ?? 0) - (b.startTimeMs ?? 0));
    for (const background of phrases) {
      const syllables = buildSyllables(
        background,
        background.endTimeMs ??
          background.syllables?.[background.syllables.length - 1]?.endTimeMs ??
          end,
        wordSynced
      );
      const previous = backgroundText.at(-1);
      const first = syllables[0];
      if (previous && first && !/\s$/u.test(previous.text) && !/^\s/u.test(first.text)) {
        previous.text += " ";
        previous.part = false;
      }
      backgroundText.push(...syllables);
    }
    const text = buildSyllables(line, end, wordSynced);
    return {
      text,
      background: backgroundText.length > 0,
      backgroundText,
      oppositeTurn: false,
      timestamp: line.startTimeMs ?? 0,
      endtime: end,
      isWordSynced: !text[0].lineSynced,
      followedBySectionCue: line.followedBySectionCue,
    };
  });
}

export default function NativeLyricsRenderer({
  credit,
  clock,
  lines,
  onSelect,
  track,
  translationLines,
  type,
  focus = false,
}: {
  credit: LyricsRecord | null;
  clock: PlaybackClock;
  lines: LyricLine[];
  onSelect: (positionMs: number) => void;
  track: Track;
  translationLines: LyricLine[] | null;
  type: LyricsType;
  focus?: boolean;
}) {
  const hostRef = useRef<HTMLDivElement>(null);
  const rendererRef = useRef<LyricsElement | null>(null);
  const selectRef = useRef(onSelect);
  const [translation, setTranslation] = useState(false);
  const [failed, setFailed] = useState(false);
  const [retry, setRetry] = useState(0);
  const [following, setFollowing] = useState(true);
  const [footer, setFooter] = useState<HTMLElement | null>(null);

  useEffect(() => {
    selectRef.current = onSelect;
  }, [onSelect]);

  const displayedLines = translation && translationLines ? translationLines : lines;
  const wordSynced = type === "SYLLABLE_SYNCED" && !translation && !focus;

  useEffect(() => {
    let disposed = false;
    let frame = 0;
    let lastTick = 0;
    let wasAdvancing: boolean | undefined;
    let element: LyricsElement | undefined;
    let focusIndex = "";
    const rendererLines = normalizeRendererLines(displayedLines, track.duration);

    const updateFocus = (time: number) => {
      if (!focus || !element?.shadowRoot) return;
      const gap = element.findInstrumentalGapAt(time);
      const index = findActiveLyricIndex(rendererLines, time, undefined, false);
      const position = gap ? `gap:${gap.insertBeforeIndex}` : `line:${index}`;
      if (position === focusIndex) return;
      const rows = element.shadowRoot.querySelectorAll<HTMLElement>(".lyrics-line:not(.lyrics-gap):not(.lyrics-footer)");
      if (!rows.length) return;
      focusIndex = position;
      rows.forEach((row, lineIndex) => {
        const distance = gap
          ? lineIndex < gap.insertBeforeIndex ? gap.insertBeforeIndex - lineIndex : lineIndex - gap.insertBeforeIndex + 1
          : Math.abs(lineIndex - index);
        row.classList.toggle("focus-current", distance === 0);
        row.style.setProperty("--focus-opacity", String(distance === 0 ? 1 : Math.max(0.4 - 0.12 * (distance - 1), 0.08)));
      });
    };

    const updateWordPlayback = (advancing: boolean) => {
      for (const child of Array.from(element?.shadowRoot?.children ?? [])) {
        for (const animation of (child as Element).getAnimations({ subtree: true })) {
          const target = animation.effect instanceof KeyframeEffect ? animation.effect.target : null;
          if (!(target instanceof Element) || !target.closest(".lyrics-word, .lyrics-syllable")) continue;
          if (target.classList.contains("shared-word-wipe")) continue;
          if (advancing && animation.playState === "paused") animation.play();
          else if (!advancing && animation.playState === "running") animation.pause();
        }
      }
    };

    const tick = () => {
      frame = 0;
      if (disposed || !element || document.documentElement.dataset.visualsHidden === "true") return;
      lastTick = performance.now();
      if (clock.isReady()) {
        const time = clock.read();
        element.currentTime = time;
        element.syncWordWipes(time);
        updateFocus(time);
      }
      const advancing = clock.isAdvancing();
      if (advancing !== wasAdvancing) updateWordPlayback(advancing);
      wasAdvancing = advancing;
      if (advancing) frame = requestAnimationFrame(tick);
    };

    const wake = () => {
      if (disposed || !element || document.documentElement.dataset.visualsHidden === "true") return;
      if (frame && wasAdvancing && clock.isAdvancing() && performance.now() - lastTick < 100) return;
      cancelAnimationFrame(frame);
      tick();
    };

    const onMotionChange = (event: Event) => {
      if (element) element.reducedMotion = Boolean((event as CustomEvent<{ motion?: boolean }>).detail?.motion);
    };

    const onVisibility = () => {
      cancelAnimationFrame(frame);
      frame = 0;
      if (document.documentElement.dataset.visualsHidden === "true") {
        updateWordPlayback(false);
        wasAdvancing = false;
      } else wake();
    };

    const onLineClick = (event: Event) => {
      const timestamp = (event as CustomEvent<{ timestamp?: unknown }>).detail?.timestamp;
      if (typeof timestamp === "number" && Number.isFinite(timestamp) && timestamp >= 0) {
        selectRef.current(timestamp);
      }
    };

    const onFollowingChange = (event: Event) => {
      const enabled = (event as CustomEvent<{ following?: unknown }>).detail?.following;
      if (typeof enabled === "boolean") setFollowing(enabled);
    };

    const unsubscribe = clock.subscribe(wake);
    document.addEventListener("wisewave-visual-visibility-changed", onVisibility);
    window.addEventListener("wisewave-settings-changed", onMotionChange);

    void loadRenderer()
      .then(async () => {
        if (disposed || !hostRef.current) return;
        setFailed(false);
        setFollowing(true);

        const renderer = document.createElement("wisewave-lyrics") as LyricsElement;
        element = renderer;
        rendererRef.current = renderer;
        const focusPosition = Number.parseFloat(getComputedStyle(hostRef.current).getPropertyValue("--lyrics-focus-y"));
        if (Number.isFinite(focusPosition)) renderer.focusPosition = focusPosition;

        Object.assign(renderer, {
          reducedMotion: document.documentElement.dataset.motion === "reduce",
          noAutoAlternates: true,
          noBlur: true,
          autoScroll: true,
          interpolate: true,
          isLoading: false,
          lyrics: buildLines(rendererLines, wordSynced, track.duration),
          currentTime: clock.isReady() ? clock.read() : 0,
        } satisfies RendererState);

        renderer.setAttribute("highlight-color", "#fff");
        renderer.setAttribute("data-lenis-prevent", "");
        renderer.toggleAttribute("data-lyrics-focus", focus);
        renderer.addEventListener("line-click", onLineClick);
        renderer.addEventListener("lyric-following-change", onFollowingChange);

        hostRef.current.append(renderer);
        await renderer.updateComplete;
        if (disposed) return;

        setFooter(renderer.shadowRoot?.querySelector<HTMLElement>(".lyrics-footer") || null);

        if (clock.isReady()) renderer.currentTime = clock.read();
        renderer.resumeFollowing();
        wake();
      })
      .catch(() => {
        if (!disposed) setFailed(true);
      });

    return () => {
      disposed = true;
      setFooter(null);
      cancelAnimationFrame(frame);
      unsubscribe();
      document.removeEventListener("wisewave-visual-visibility-changed", onVisibility);
      window.removeEventListener("wisewave-settings-changed", onMotionChange);
      element?.removeEventListener("line-click", onLineClick);
      element?.removeEventListener("lyric-following-change", onFollowingChange);
      element?.remove();
      if (rendererRef.current === element) rendererRef.current = null;
    };
  }, [clock, displayedLines, focus, retry, track.duration, track.trackId, wordSynced]);

  return (
    <section className="native-lyrics">
      {footer && credit && createPortal(<LyricCredit credit={credit} />, footer)}
      <div className="native-lyrics-host" ref={hostRef} />
      {failed && (
        <div className="native-lyrics-error">
          <PlayerAlert reportSource="lyrics" message="couldn't load the lyrics. try again" onDismiss={() => {}} />
          <button type="button" onClick={() => setRetry((value) => value + 1)}>
            try again
          </button>
        </div>
      )}
      {translationLines && (
        <button
          className="native-lyrics-translation"
          type="button"
          onClick={() => setTranslation((value) => !value)}
        >
          {translation ? "View original" : "View translation"}
        </button>
      )}
      {!following && !failed && (
        <button
          aria-label="Center active lyrics and resume sync"
          className="native-lyrics-sync"
          type="button"
          onClick={() => {
            const renderer = rendererRef.current;
            if (!renderer || !clock.isReady()) return;
            renderer.currentTime = clock.read();
            renderer.resumeFollowing();
          }}
        >
          <AudioLines className="size-5" />
          Sync
        </button>
      )}
    </section>
  );
}
