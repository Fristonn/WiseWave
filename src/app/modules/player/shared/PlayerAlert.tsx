import { useEffect, useRef } from "react";
import { reportUIError, type ErrorSource } from "../../../shared/errorReports";
import { useSnackbar } from "../../../shared/ui/Snackbar";

export function PlayerAlert({ message, onDismiss, duration, action, reportSource }: { message: string; reportSource?: ErrorSource; onDismiss: () => void; duration?: number; action?: { label: string; onClick: () => void } }) {
  const show = useSnackbar();
  const currentMessage = useRef(message);
  const dismiss = useRef(onDismiss);
  const actionRef = useRef(action);
  currentMessage.current = message;
  dismiss.current = onDismiss;
  actionRef.current = action;
  useEffect(() => {
    if (!message) return;
    if (reportSource) reportUIError(reportSource, message);
    show({ text: message, duration, action: actionRef.current, onDismiss: () => { if (currentMessage.current === message) dismiss.current(); } });
  }, [message, duration, show, reportSource]);
  return null;
}
