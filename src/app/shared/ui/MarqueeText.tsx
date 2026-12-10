import type { CSSProperties, ReactNode } from "react";
import { useEffect, useRef, useState } from "react";
import { Tooltip } from "./Tooltip";

type Marquee = {
  viewport: HTMLElement;
  content: HTMLElement;
  setOverflow: (value: number) => void;
  observed: Element[];
  mutations?: MutationObserver;
};

const marquees = new WeakMap<Element, Marquee>();
const targets = new Map<Element, Set<Marquee>>();
const pending = new Set<Marquee>();
let frame = 0;

function measure(marquee: Marquee) {
  marquee.setOverflow(Math.max(0, Math.ceil(marquee.content.scrollWidth - marquee.viewport.clientWidth)));
}

function queueMeasure(marquee: Marquee) {
  pending.add(marquee);
  if (frame) return;
  frame = requestAnimationFrame(() => {
    frame = 0;
    for (const item of pending) measure(item);
    pending.clear();
  });
}

const resizeObserver = new ResizeObserver(entries => {
  for (const entry of entries) targets.get(entry.target)?.forEach(queueMeasure);
});

function observeSize(marquee: Marquee, element: Element) {
  let group = targets.get(element);
  if (!group) {
    group = new Set();
    targets.set(element, group);
    resizeObserver.observe(element);
  }
  group.add(marquee);
  marquee.observed.push(element);
}

function stopMeasuring(marquee: Marquee) {
  marquee.mutations?.disconnect();
  marquee.mutations = undefined;
  for (const element of marquee.observed) {
    const group = targets.get(element);
    if (!group) continue;
    group.delete(marquee);
    if (group.size === 0) {
      resizeObserver.unobserve(element);
      targets.delete(element);
    }
  }
  marquee.observed.length = 0;
  pending.delete(marquee);
  if (!pending.size && frame) {
    cancelAnimationFrame(frame);
    frame = 0;
  }
}

const visibilityObserver = new IntersectionObserver(entries => {
  for (const entry of entries) {
    const marquee = marquees.get(entry.target);
    if (!marquee) continue;
    marquee.viewport.style.setProperty("--marquee-play-state", entry.isIntersecting ? "running" : "paused");
    if (!entry.isIntersecting) {
      stopMeasuring(marquee);
      continue;
    }
    if (marquee.mutations) continue;
    observeSize(marquee, marquee.viewport);
    observeSize(marquee, marquee.content);
    if (marquee.viewport.parentElement) observeSize(marquee, marquee.viewport.parentElement);
    marquee.mutations = new MutationObserver(() => queueMeasure(marquee));
    marquee.mutations.observe(marquee.content, { childList: true, characterData: true, subtree: true });
    measure(marquee);
  }
}, { rootMargin: "100px" });

export interface MarqueeTextProps {
  children?: ReactNode;
  className?: string;
  title?: string;
  speed?: number;
  tooltip?: boolean;
}

export function MarqueeText({ children, className = "", title, speed, tooltip = true }: MarqueeTextProps) {
  const viewportRef = useRef<HTMLSpanElement>(null);
  const contentRef = useRef<HTMLSpanElement>(null);
  const [overflow, setOverflow] = useState(0);

  useEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    if (!viewport || !content) return;
    const marquee = { viewport, content, setOverflow, observed: [] };
    marquees.set(viewport, marquee);
    visibilityObserver.observe(viewport);
    return () => {
      visibilityObserver.unobserve(viewport);
      marquees.delete(viewport);
      stopMeasuring(marquee);
    };
  }, []);

  const duration = speed ? Math.max(6, 3 + overflow / speed) : Math.min(36, Math.max(18, 15 + overflow / 12));
  const autoTitle = title ?? (typeof children === "string" ? children : undefined);

  return (
    <Tooltip label={autoTitle || ""} enabled={tooltip && overflow > 1 && Boolean(autoTitle)}>
      <span
        className={`player-marquee ${overflow > 1 ? "player-marquee-active" : ""} ${className}`}
        ref={viewportRef}
        title={!tooltip ? autoTitle : undefined}
      >
        <span
          className="player-marquee-content"
          ref={contentRef}
          style={{
            "--player-marquee-distance": `${-overflow}px`,
            "--player-marquee-duration": `${duration}s`,
          } as CSSProperties}
        >
          {children}
        </span>
      </span>
    </Tooltip>
  );
}
