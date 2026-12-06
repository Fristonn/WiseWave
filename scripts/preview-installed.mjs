import { spawnSync } from "node:child_process";

const preview = spawnSync(process.execPath, [process.env.npm_execpath, "run", "dev"], {
  stdio: "inherit",
  env: { ...process.env, WISEWAVE_PREVIEW_INSTALLED: "1", MYGO_DEV_URL: "" },
});

if (preview.error) throw preview.error;
process.exitCode = preview.status ?? 1;
