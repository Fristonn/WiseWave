import { useId, useState } from "react";
import { discordCustomNameLimits, validateDiscordCustomName } from "../player/playback/discordActivity";

export function DiscordCustomNameInput({ savedName, onSave }: { savedName: string; onSave: (name: string) => void }) {
  const [draft, setDraft] = useState(savedName);
  const [attempted, setAttempted] = useState(false);
  const id = useId();
  const result = validateDiscordCustomName(draft);
  const error = attempted || draft.length > 0 ? result.error : "";

  return (
    <div className="settings-discord-name-field">
      <input
        className="settings-discord-name-input"
        type="text"
        aria-label="Custom Listening to text"
        aria-describedby={error ? `${id}-limits ${id}-error` : `${id}-limits`}
        aria-invalid={Boolean(error)}
        placeholder="WiseWave"
        value={draft}
        maxLength={256}
        onChange={(event) => setDraft(event.currentTarget.value)}
        onBlur={() => {
          setAttempted(true);
          if (result.error) return;
          setDraft(result.name);
          if (result.name !== savedName) onSave(result.name);
        }}
        onKeyDown={(event) => {
          if (event.nativeEvent.isComposing) return;
          if (event.key === "Enter") {
            event.preventDefault();
            setAttempted(true);
            if (!result.error) event.currentTarget.blur();
          }
          if (event.key === "Escape") {
            event.stopPropagation();
            setDraft(savedName);
            setAttempted(false);
          }
        }}
      />
      <div className="settings-discord-name-limits" id={`${id}-limits`}>
        <span>{result.words}/{discordCustomNameLimits.words} words</span>
        <span>{result.characters}/{discordCustomNameLimits.characters} characters</span>
      </div>
      {error && <p className="settings-discord-name-error" id={`${id}-error`}>{error}</p>}
    </div>
  );
}
