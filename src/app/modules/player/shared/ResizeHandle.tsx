import { useEffect, useRef, useState } from "react";
import { Tooltip } from "../../../shared/ui/Tooltip";

const collapseOvershoot = 100;
const collapseHoldMs = 250;
const openThreshold = 16;

export function ResizeHandle({ invert = false, label, max, min, onChange, onDraggingChange, snapCollapsed, onSnapChange, value }: {
  invert?: boolean;
  label: string;
  max: number;
  min: number;
  onChange: (width: number) => void;
  onDraggingChange?: (dragging: boolean) => void;
  snapCollapsed: boolean;
  onSnapChange: (collapsed: boolean) => void;
  value: number;
}) {
  const [dragging, setDragging] = useState(false);
  const startRef = useRef<{ pointerId: number; width: number; x: number; collapsed: boolean } | null>(null);

  useEffect(() => {
    if (!dragging) return;
    let collapseTimer: number | undefined;
    const cancelCollapse = () => {
      window.clearTimeout(collapseTimer);
      collapseTimer = undefined;
    };
    const stop = () => {
      cancelCollapse();
      startRef.current = null;
      setDragging(false);
      onDraggingChange?.(false);
    };
    const move = (event: PointerEvent) => {
      const start = startRef.current;
      if (!start || event.pointerId !== start.pointerId) return;
      const direction = invert ? -1 : 1;
      const delta = event.clientX - start.x;
      if (start.collapsed) {
        if (delta * direction < openThreshold) return;
        start.collapsed = false;
        start.x += openThreshold * direction;
        onSnapChange(false);
      }
      const width = start.width + (event.clientX - start.x) * direction;
      onChange(Math.min(max, Math.max(min, width)));
      if (width > min - collapseOvershoot) {
        cancelCollapse();
      } else if (collapseTimer === undefined) {
        collapseTimer = window.setTimeout(() => {
          stop();
          onSnapChange(true);
        }, collapseHoldMs);
      }
    };
    const end = (event: PointerEvent) => {
      if (event.pointerId === startRef.current?.pointerId) stop();
    };
    const cursor = document.body.style.cursor;
    const selection = document.body.style.userSelect;
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
    window.addEventListener("blur", stop);
    return () => {
      cancelCollapse();
      startRef.current = null;
      document.body.style.cursor = cursor;
      document.body.style.userSelect = selection;
      onDraggingChange?.(false);
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
      window.removeEventListener("blur", stop);
    };
  }, [dragging, invert, max, min, onChange, onDraggingChange, onSnapChange]);

  return (
    <Tooltip label={`Drag ${invert ? "left" : "right"} to open ${label}`} enabled={snapCollapsed && !dragging} anchorToPointer>
      <div
        aria-label={`${snapCollapsed ? "Open" : "Resize"} ${label}`}
        aria-orientation="vertical"
        aria-valuemax={max}
        aria-valuemin={0}
        aria-valuenow={snapCollapsed ? 0 : Math.round(value)}
        className={`resize-handle${snapCollapsed ? " resize-handle-collapsed" : ""}`}
        data-invert={invert || undefined}
        role="separator"
        tabIndex={0}
        onKeyDown={(event) => {
          if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
          event.preventDefault();
          const direction = event.key === "ArrowRight" ? 1 : -1;
          const delta = invert ? -direction : direction;
          if (snapCollapsed) {
            if (delta > 0) onSnapChange(false);
            return;
          }
          onChange(Math.min(max, Math.max(min, value + delta * (event.shiftKey ? 24 : 8))));
        }}
        onPointerDown={(event) => {
          if (event.button !== 0 || startRef.current) return;
          event.preventDefault();
          startRef.current = { pointerId: event.pointerId, width: value, x: event.clientX, collapsed: snapCollapsed };
          if (!snapCollapsed) onDraggingChange?.(true);
          setDragging(true);
        }}
      />
    </Tooltip>
  );
}
