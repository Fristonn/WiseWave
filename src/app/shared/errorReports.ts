import { isMyGo } from "mygo-runtime";
import { ErrorReports } from "../mygo";
import { feedbackText } from "./feedbackText";

export type ErrorSource = "player" | "library" | "downloads" | "search" | "catalog" | "lyrics" | "accounts" | "mini_player" | "settings" | "main_window";

const nativePlaybackMessages = new Set([
  "saved audio couldn't be decoded; download this song again",
  "audio output is unavailable",
  "audio is unavailable for this track",
  "audio couldn't be loaded",
  "audio format couldn't be decoded",
  "audio stream ended unexpectedly",
]);

function sendError(source: ErrorSource, code: string) {
  if (isMyGo()) void ErrorReports.record(source, code).catch(() => {});
}

export function reportUIError(source: ErrorSource, message: string) {
  if (source === "player" && nativePlaybackMessages.has(feedbackText(message))) return;
  sendError(source, "operation_failed");
}

export function setPrivateErrorReports(enabled: boolean) {
  if (isMyGo()) void ErrorReports.setPrivateListening(enabled).catch(() => {});
}

export function installRuntimeErrorReports(source: "main_window" | "mini_player") {
  if (!isMyGo()) return;
  window.addEventListener("error", (event) => { if (event instanceof ErrorEvent) sendError(source, "script_error"); });
  window.addEventListener("unhandledrejection", () => sendError(source, "unhandled_rejection"));
}
