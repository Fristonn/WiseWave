export const EQ_BANDS = [60, 150, 400, 1000, 2400, 15000] as const;
export const EQ_PRESETS: Record<string, number[]> = {
  Flat: [0, 0, 0, 0, 0, 0],
  "Bass boost": [4, 3, 1, 0, 0, 0],
  Vocal: [-1, -1, 0, 2, 3, 1],
  "Treble boost": [0, 0, 0, 0, 2, 4],
  Acoustic: [2, 1, 0, 0, 1, 2],
  "Bass cut": [-5, -3, -1, 0, 0, 0],
  "Treble cut": [0, 0, 0, 0, -2, -4],
  "Hip hop": [5, 3, 0, -1, 1, 2],
  Electronic: [4, 2, -2, -1, 2, 4],
  Rock: [3, 1, -1, 0, 3, 2],
  Pop: [-1, 1, 2, 2, 1, 0],
  Jazz: [2, 1, -1, 1, 2, 3],
  Classical: [1, 0, -1, 0, 1, 3],
  "Spoken word": [-4, -2, 0, 2, 3, -1],
  "Late night": [1, 0, 0, 1, 0, -3],
};

export type EqualizerSettings = { enabled: boolean; gains: number[] };
const KEY = "wisewave-equalizer";

export function readEqualizer(): EqualizerSettings {
  try {
    const value = JSON.parse(localStorage.getItem(KEY) || "null");
    if (typeof value?.enabled === "boolean" && Array.isArray(value.gains) && value.gains.length === EQ_BANDS.length && value.gains.every((gain: unknown) => typeof gain === "number" && Number.isFinite(gain) && gain >= -12 && gain <= 12)) return value;
  } catch {}
  return { enabled: false, gains: [...EQ_PRESETS.Flat] };
}

export function saveEqualizer(value: EqualizerSettings): boolean {
  try { localStorage.setItem(KEY, JSON.stringify(value)); } catch { return false; }
  window.dispatchEvent(new CustomEvent("wisewave-equalizer-changed", { detail: value }));
  return true;
}
