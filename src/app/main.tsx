import { createRoot } from "react-dom/client";
import { lazy, Suspense, useEffect, useState } from "react";
import splashLogo from "../../resources/splash.svg";
import staticLogo from "../../resources/images/icon.png";
import { applyZoom, readZoom, setZoom, stepZoom, syncZoom } from "./shared/zoom";
import { installRuntimeErrorReports } from "./shared/errorReports";
import { SnackbarProvider } from "./shared/ui/Snackbar";
import { AccountImportNotifications } from "./modules/accounts/shared/ImportProgress";
import { events, TrayControl } from "./mygo";
import "./ui/index.css";

const Player = lazy(() => import("./modules/player/Player").then((module) => ({ default: module.Player })));
const MiniPlayer = lazy(() => import("./modules/player/mini/MiniPlayer").then((module) => ({ default: module.MiniPlayer })));
const surface = new URLSearchParams(window.location.search).get("view");
document.documentElement.dataset.surface = surface || "main";
installRuntimeErrorReports(surface === "mini" ? "mini_player" : "main_window");

let performanceMode = false;
let mainWindowVisible: boolean | undefined;
const syncVisualVisibility = () => {
  const hidden = String(mainWindowVisible === undefined ? document.hidden : !mainWindowVisible);
  const background = performanceMode && hidden === "true";
  const changed = document.documentElement.dataset.visualsHidden !== hidden;
  const backgroundChanged = document.documentElement.dataset.performanceBackground !== String(background);
  document.documentElement.dataset.visualsHidden = hidden;
  document.documentElement.dataset.performanceBackground = String(background);
  if (backgroundChanged) document.dispatchEvent(new Event("wisewave-performance-background-changed"));
  if (changed) document.dispatchEvent(new Event("wisewave-visual-visibility-changed"));
};
document.addEventListener("visibilitychange", syncVisualVisibility);
if (!surface) {
  let receivedVisibility = false;
  const stopVisibility = events.mainWindowVisibilityChanged.on((visible) => {
    receivedVisibility = true;
    mainWindowVisible = visible;
    syncVisualVisibility();
  });
  void TrayControl.mainWindowVisible().then((visible) => {
    if (!receivedVisibility) {
      mainWindowVisible = visible;
      syncVisualVisibility();
    }
  }).catch(() => {});
  window.addEventListener("pagehide", stopVisibility, { once: true });
}
window.addEventListener("wisewave-settings-changed", (event) => {
  performanceMode = Boolean((event as CustomEvent).detail?.performance);
  syncVisualVisibility();
});

try {
  const stored = localStorage.getItem("wisewave-settings");
  if (stored) {
    const parsed = JSON.parse(stored);
    performanceMode = Boolean(parsed.performance);
    if (parsed.ui) document.documentElement.dataset.ui = String(parsed.ui).toLowerCase();
    document.documentElement.dataset.motion = parsed.motion ? "reduce" : "";
    if (Object.hasOwn(parsed, "vol")) {
      delete parsed.vol;
      localStorage.setItem("wisewave-settings", JSON.stringify(parsed));
    }
  }
} catch {}
syncVisualVisibility();

applyZoom(readZoom());

document.addEventListener("keydown", (event) => {
  if (!event.ctrlKey || event.metaKey || event.altKey) return;
  const key = event.key.toLowerCase();
  const increase = key === "+" || key === "=" || event.code === "NumpadAdd";
  const decrease = key === "-" || key === "_" || event.code === "NumpadSubtract";
  const reset = key === "0" || event.code === "Numpad0";
  if (!increase && !decrease && !reset) return;

  event.preventDefault();
  if (reset) setZoom(1);
  else stepZoom(increase ? 1 : -1);
}, true);

let wheelZoomDelta = 0;
let wheelZoomTimer = 0;
window.addEventListener("wheel", (event) => {
  if (!event.ctrlKey || event.metaKey || event.altKey) return;
  if (!event.cancelable) return;
  event.preventDefault();
  window.clearTimeout(wheelZoomTimer);
  wheelZoomTimer = window.setTimeout(() => { wheelZoomDelta = 0; }, 250);
  const mode = event.deltaMode;
  if (Math.sign(wheelZoomDelta) !== Math.sign(event.deltaY)) wheelZoomDelta = 0;
  wheelZoomDelta += event.deltaY * (mode === WheelEvent.DOM_DELTA_LINE ? 16 : mode === WheelEvent.DOM_DELTA_PAGE ? window.innerHeight : 1);
  if (Math.abs(wheelZoomDelta) >= 80) {
    stepZoom(wheelZoomDelta < 0 ? 1 : -1);
    wheelZoomDelta = 0;
  }
}, { passive: false, capture: true });
window.addEventListener("storage", (event) => { if (event.key === "wisewave-zoom") syncZoom(event.newValue); });

function App() {
  const [splash, setSplash] = useState<"visible" | "exiting" | "done">("visible");
  const [fontsReady, setFontsReady] = useState(false);
  const reducedMotion = document.documentElement.dataset.motion === "reduce" || window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  useEffect(() => {
    let active = true;
    void Promise.all([document.fonts.load("800 31px Manrope"), document.fonts.load("800 40px Figtree"), document.fonts.load("800 40px Figtree", "Ā"), document.fonts.load("600 14px Manrope", "Ā"), document.fonts.load('800 40px "Figtree Fallback"', "♪")]).then(() => { if (active) setFontsReady(true); }).catch((error: unknown) => { console.error("Bundled fonts could not be loaded", error); if (active) setFontsReady(true); });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (!fontsReady) return;
    if (reducedMotion) { setSplash("done"); return; }
    const exit = window.setTimeout(() => setSplash("exiting"), 1800);
    const done = window.setTimeout(() => setSplash("done"), 2250);
    return () => { window.clearTimeout(exit); window.clearTimeout(done); };
  }, [reducedMotion, fontsReady]);

  return <><div className={`app-content ${splash !== "visible" ? "app-content-visible" : ""}`} inert={splash !== "done"}><Suspense fallback={null}><Player /></Suspense></div>{splash !== "done" && <div className={`splash ${splash === "exiting" ? "splash-exiting" : ""}`} role="status" aria-label="Opening WiseWave"><img src={reducedMotion ? staticLogo : splashLogo} alt="" /></div>}</>;
}

window.addEventListener("contextmenu", (event) => {
  event.preventDefault();
});

createRoot(document.getElementById("root")!).render(<SnackbarProvider>{surface === "mini" ? <Suspense fallback={null}><MiniPlayer /></Suspense> : <><AccountImportNotifications /><App /></>}</SnackbarProvider>);
