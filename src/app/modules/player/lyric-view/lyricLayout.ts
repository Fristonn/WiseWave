import type { Line } from "../../../mygo";
import type { LyricLine, LyricSyllable } from "../../../types/lyricRenderer";

type VocalUnits = NonNullable<Line["syllables"]>;
const timingToleranceMs = 2000;

export function isLyricSectionLabel(text: string): boolean {
  const label = text.trim().match(/^(?:\(([^()]+)\)|\[([^\[\]]+)\])$/u);
  if (!label) return false;
  const section = /^(?:intro(?:duction|dução)?|verse|pre[- ]?chorus|chorus|post[- ]?chorus|refrain|hook|bridge|interlude|instrumental(?: break)?|beat break|breakdown|drop|outro|verso|pré[- ]?refrão|refrão|ponte)\s*(?:\d+|[ivx]+)?$/iu;
  return (label[1] ?? label[2]).split(":", 1)[0].split("/").every((part) => section.test(part.trim()));
}

function validVocalUnits(units: VocalUnits, minStart: number, maxEnd: number): VocalUnits {
  return units.every((unit, index) => Number.isFinite(unit.start_time_ms) && unit.start_time_ms >= minStart &&
    unit.start_time_ms < maxEnd && (index === 0 || unit.start_time_ms >= units[index - 1].start_time_ms)) ? units : [];
}

function splitInlineVocals(text: string, units: VocalUnits, durationMs: number) {
  const phrases = [...text.matchAll(/\([^()]+\)/gu)].filter(match => !isLyricSectionLabel(match[0]));
  if (!phrases.length) return null;
  const withoutSpace = (value: string) => value.replace(/\s/gu, "");
  if (withoutSpace(text) !== units.map(unit => withoutSpace(unit.text)).join("")) return null;
  const lead: VocalUnits = [];
  const background = phrases.map((): VocalUnits => []);
  let cursor = 0;
  for (const unit of units) {
    let remaining = withoutSpace(unit.text).length;
    if (!remaining) continue;
    while (/\s/u.test(text[cursor] ?? "")) cursor++;
    const start = cursor;
    while (remaining > 0 && cursor < text.length) {
      if (!/\s/u.test(text[cursor])) remaining--;
      cursor++;
    }
    const end = cursor;
    while (/\s/u.test(text[cursor] ?? "")) cursor++;
    const phrase = phrases.findIndex(match => start < match.index + match[0].length && end > match.index);
    const fullText = text.slice(start, cursor);
    if (phrase < 0) {
      lead.push({ ...unit, text: fullText });
      continue;
    }
    const phraseEnd = phrases[phrase].index + phrases[phrase][0].length;
    const suffix = end > phraseEnd ? text.slice(phraseEnd, end) : "";
    if (start < phrases[phrase].index || !/^[\p{P}\s]*$/u.test(suffix) || /[()]/.test(suffix)) return null;
    background[phrase].push({ ...unit, text: fullText, is_background: true });
  }
  if (!lead.length || background.some(group => !validVocalUnits(group, 0, durationMs).length)) return null;
  return { lead, background, text: lead.map(unit => unit.text).join("").trim() };
}

function vocalEnd(units: VocalUnits, maxEnd: number): number {
  return units.reduce((end, unit) => {
    const supplied = unit.end_time_ms;
    const unitEnd = Number.isFinite(supplied) && supplied > unit.start_time_ms && supplied <= maxEnd
      ? supplied : unit.start_time_ms + 150;
    return Math.min(maxEnd, Math.max(end, unitEnd));
  }, 0);
}

function normalizeVocalUnits(units: VocalUnits, end: number): LyricSyllable[] {
  return units.map((unit, index) => {
    const next = units[index + 1]?.start_time_ms ?? end;
    const start = unit.start_time_ms;
    const supplied = unit.end_time_ms;
    const unitEnd = Number.isFinite(supplied) && supplied > start ? supplied : next > start ? next : start + 150;
    return {
      startTimeMs: start,
      endTimeMs: Math.min(end, next > start ? next : end, Math.max(start + 50, unitEnd)),
      text: unit.text,
      isBackground: unit.is_background,
      appendToPrevious: unit.append_to_previous,
    };
  });
}

export function normalizeLyricLines(rawLines: Line[], durationMs = Infinity): LyricLine[] {
  const ordered = rawLines.map((raw) => {
    const sectionLabel = isLyricSectionLabel(raw.text || "");
    const units = raw.syllables ?? [];
    const hasBackground = units.some(unit => unit.is_background);
    const backgroundOnly = hasBackground ? units.every(unit => unit.is_background) : Boolean(raw.is_background);
    const wordLimit = raw.end_time_ms > raw.start_time_ms && raw.end_time_ms <= durationMs + timingToleranceMs
      ? Math.min(durationMs, raw.end_time_ms + timingToleranceMs) : durationMs;
    const minStart = Math.max(0, raw.start_time_ms - timingToleranceMs);
    const inline = !sectionLabel && !backgroundOnly && !hasBackground && units.length ? splitInlineVocals(raw.text, units, durationMs) : null;
    const lead = backgroundOnly ? [] : validVocalUnits(inline?.lead ?? units.filter(unit => !unit.is_background), minStart, wordLimit);
    const separated = lead.length ? inline : null;
    const background = validVocalUnits(backgroundOnly ? units : units.filter(unit => unit.is_background), 0, durationMs);
    const firstLeadStart = lead[0]?.start_time_ms;
    const leadStart = firstLeadStart === undefined ? raw.start_time_ms
      : raw.start_time_ms === 0 ? firstLeadStart : Math.min(raw.start_time_ms, firstLeadStart);
    const start = backgroundOnly && background.length ? background[0].start_time_ms : leadStart;
    return { raw, backgroundOnly, lead, background, separated, wordLimit, start, sectionLabel };
  }).filter(({ start }) => Number.isFinite(start) && start >= 0 && start < durationMs)
    .sort((a, b) => a.start - b.start);
  let nextLeadStart: number | undefined;
  const nextStarts = ordered.map(() => 0);
  const nextIsSection = ordered.map(() => false);
  let nextLeadIsSection = false;
  for (let index = ordered.length - 1; index >= 0; index--) {
    nextStarts[index] = nextLeadStart ?? ordered[index].start;
    nextIsSection[index] = nextLeadIsSection;
    const line = ordered[index];
    if (!line.backgroundOnly && (!line.sectionLabel || line.start > 0)) {
      nextLeadStart = line.start;
      nextLeadIsSection = line.sectionLabel;
    }
  }
  const lines = ordered.flatMap(({ raw, backgroundOnly, lead, background, separated, wordLimit, start, sectionLabel }, index) => {
    if (sectionLabel) return [];
    const nextStart = nextStarts[index];
    const instrumental = !raw.text?.trim() || raw.text.trim() === "\u266a";
    const inferredEnd = nextStart > start && (instrumental || nextStart - start <= 6000) ? nextStart : start + 4500;
    const units = backgroundOnly ? background : lead;
    const wordsEnd = vocalEnd(units, backgroundOnly ? durationMs : wordLimit);
    const declaredEnd = raw.end_time_ms > start && raw.end_time_ms <= durationMs + timingToleranceMs ? raw.end_time_ms : 0;
    const suppliedEnd = backgroundOnly && wordsEnd > start ? wordsEnd : Math.max(declaredEnd, wordsEnd);
    const followedBySectionCue = nextIsSection[index] && nextStart > start;
    const cueBoundary = followedBySectionCue && !units.length ? nextStart : Infinity;
    const end = Math.min(durationMs, cueBoundary, Math.max(start + 100, suppliedEnd > start ? suppliedEnd : inferredEnd));
    const backgroundGroups = separated?.background ?? (!backgroundOnly && background.length ? [background] : []);
    const accompanimentLines: LyricLine[] = backgroundGroups.map(group => {
      const backgroundEnd = vocalEnd(group, durationMs);
      return {
        startTimeMs: group[0].start_time_ms,
        endTimeMs: backgroundEnd,
        text: group.map(unit => unit.text).join("").trim(),
        syllables: normalizeVocalUnits(group, backgroundEnd),
        isBackground: true,
      };
    });
    return [{
      startTimeMs: start,
      endTimeMs: end,
      text: instrumental ? "" : separated?.text ?? raw.text,
      followedBySectionCue,
      isBackground: backgroundOnly,
      transliteration: raw.transliteration,
      syllables: instrumental || !units.length ? undefined : normalizeVocalUnits(units, end),
      accompanimentLines,
    }];
  });
  const main = lines.filter(line => !line.isBackground);
  if (!main.length) return lines.map(line => ({ ...line, isBackground: false }));
  for (const line of lines) {
    if (line.isBackground) {
      const owner = main.reduce((best, candidate) => {
        const overlap = Math.max(0, Math.min(candidate.endTimeMs, line.endTimeMs) - Math.max(candidate.startTimeMs, line.startTimeMs));
        const bestOverlap = Math.max(0, Math.min(best.endTimeMs, line.endTimeMs) - Math.max(best.startTimeMs, line.startTimeMs));
        return overlap > bestOverlap || (overlap === bestOverlap && Math.abs(candidate.startTimeMs - line.startTimeMs) < Math.abs(best.startTimeMs - line.startTimeMs)) ? candidate : best;
      });
      owner.accompanimentLines.push(line);
    }
  }
  return main;
}
