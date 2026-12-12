import { useEffect, useState } from "react";
import { ChevronRight, FolderOpen } from "lucide-react";
import { isMyGo } from "mygo-runtime";
import { ErrorReports, type Report } from "../../mygo";
import { reportUIError } from "../../shared/errorReports";
import { useSnackbar } from "../../shared/ui/Snackbar";

const reportDate = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "medium" });
const reportLabel = (value: string) => value.replaceAll("_", " ");

function playbackTime(seconds: number) {
  const whole = Math.floor(seconds);
  return `${Math.floor(whole / 60)}:${String(whole % 60).padStart(2, "0")}`;
}

function ErrorLogEntry({ report }: { report: Report }) {
  const { error, pc } = report;
  const song = error.song;
  const playback = error.playback;
  const date = new Date(report.occurred_at);
  const songText = [song?.title, song?.artist].filter(Boolean).join(" · ") || song?.id;
  const playbackText = playback && [
    playback.duration_seconds ? `${playbackTime(playback.position_seconds)} / ${playbackTime(playback.duration_seconds)}` : playbackTime(playback.position_seconds),
    playback.codec,
    playback.bitrate_bps ? `${Math.round(playback.bitrate_bps / 1000)} kbps` : "",
  ].filter(Boolean).join(" · ");
  const platform = [pc.os === "windows" ? "Windows" : pc.os, pc.os_version, pc.arch].filter(Boolean).join(" ");

  return (
    <details>
      <summary>
        <span>
          <strong>{error.message || reportLabel(error.code)}</strong>
          <small><time dateTime={report.occurred_at}>{reportDate.format(date)}</time></small>
        </span>
        <ChevronRight size={18} aria-hidden="true" />
      </summary>
      <dl className="settings-error-details">
        {error.source && <div><dt>Source</dt><dd>{reportLabel(error.source)}</dd></div>}
        <div><dt>Error code</dt><dd>{reportLabel(error.code)}</dd></div>
        {error.cause && <div><dt>Cause</dt><dd>{reportLabel(error.cause)}</dd></div>}
        {songText && <div><dt>Track</dt><dd>{songText}</dd></div>}
        {playbackText && <div><dt>Playback</dt><dd>{playbackText}</dd></div>}
        {platform && <div><dt>Device</dt><dd>{platform}</dd></div>}
        {report.app_version && <div><dt>App version</dt><dd>{report.app_version}{report.development ? " · development" : ""}</dd></div>}
      </dl>
    </details>
  );
}

export function ErrorLogs() {
  const desktop = isMyGo();
  const [reports, setReports] = useState<Report[] | "error" | null>(null);
  const [openingFolder, setOpeningFolder] = useState(false);
  const showSnackbar = useSnackbar();

  useEffect(() => {
    if (!desktop) return;
    let active = true;
    void ErrorReports.list().then((result) => {
      if (active) setReports(result || []);
    }).catch(() => {
      if (active) setReports("error");
    });
    return () => { active = false; };
  }, [desktop]);

  const openFolder = async () => {
    setOpeningFolder(true);
    try {
      await ErrorReports.openFolder();
    } catch {
      reportUIError("settings", "couldn't open the error logs folder");
      showSnackbar({ text: "couldn't open the error logs folder" });
    } finally {
      setOpeningFolder(false);
    }
  };

  const status = !desktop ? "available in the desktop app"
    : reports === "error" ? "couldn't load error logs"
    : reports === null ? "loading error logs…"
    : reports.length === 0 ? "no error logs yet" : "";

  return (
    <>
      <div className="settings-licenses-heading settings-error-heading">
        <h1>Error logs</h1>
        <button className="settings-btn" type="button" disabled={!desktop || openingFolder} aria-busy={openingFolder} onClick={() => void openFolder()}>
          <FolderOpen size={16} aria-hidden="true" />Open logs folder
        </button>
      </div>
      {status && <p className="settings-error-status" role="status">{status}</p>}
      {Array.isArray(reports) && reports.length > 0 && (
        <div className="settings-license-list">
          {reports.map((report) => <ErrorLogEntry key={report.id} report={report} />)}
        </div>
      )}
    </>
  );
}
