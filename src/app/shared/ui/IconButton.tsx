import type { ReactNode, Ref } from "react";
import { Tooltip } from "./Tooltip";

export function IconButton({ label, children, disabled = false, active, buttonRef, onClick, onIntent }: { label: string; children: ReactNode; disabled?: boolean; active?: boolean; buttonRef?: Ref<HTMLButtonElement>; onClick?: () => void; onIntent?: () => void }) {
  return <Tooltip label={label}><button ref={buttonRef} className={`icon-button ${active ? "active-control" : ""}`} type="button" aria-label={label} aria-pressed={active} disabled={disabled} onClick={onClick} onFocus={onIntent} onPointerEnter={(event) => { if (event.pointerType !== "touch") onIntent?.(); }} onPointerDown={(event) => event.preventDefault()}>{children}</button></Tooltip>;
}
