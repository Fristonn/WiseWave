import type { PlaybackState, Track } from "../../../mygo";
import { trackDurationSeconds } from "../shared/trackDuration";
import { recordListening } from "./taste";

type Sample = { at: number; position: number; playing: boolean };

export class PlaybackHistory {
  private track?: Track;
  private previous?: Sample;
  private total = 0;
  private committed = 0;
  private duration = 0;

  interrupt(): void {
    this.previous = undefined;
  }

  discard(): void {
    this.interrupt();
    this.track = undefined;
    this.total = 0;
    this.committed = 0;
    this.duration = 0;
  }

  sample(track: Track, state: PlaybackState): number {
    if (!Number.isFinite(state.position) || state.position < 0) { this.interrupt(); return 0; }
    if (this.track && track.id !== this.track.id) this.finish("partial");
    this.track = track;
    this.duration = state.duration > 0 ? state.duration : trackDurationSeconds(track);
    const previous = this.previous;
    const at = performance.now();
    const playing = state.playing && !state.buffering && !state.error;
    this.previous = { at, position: state.position, playing };
    if (!previous?.playing || state.error || (!playing && !state.ended)) return 0;
    const elapsed = (at - previous.at) / 1000;
    const advanced = state.position - previous.position;
    if (elapsed <= 0 || advanced <= 0 || advanced > elapsed + 0.16) return 0;
    const listened = Math.min(advanced, elapsed);
    this.total += listened;
    if (this.total >= 30 && this.total - this.committed >= (this.committed ? 20 : 30)) {
      recordListening(track, this.total - this.committed, "partial", true);
      this.committed = this.total;
    }
    return listened;
  }

  finish(reason: "end" | "next" | "partial"): void {
    const track = this.track;
    const listened = this.total;
    const uncommitted = listened - this.committed;
    const complete = this.duration > 0 && listened / this.duration >= 0.85;
    this.discard();
    if (!track || (listened <= 0 && reason !== "next")) return;
    if ((reason === "end" || reason === "next") && complete) recordListening(track, uncommitted, "complete");
    else if (reason === "next") recordListening(track, listened >= 30 ? uncommitted : 0, "skip");
    else if (listened >= 30) recordListening(track, uncommitted, "partial");
  }
}
