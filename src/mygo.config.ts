import { defineConfig } from "mygo-cli";
import { appVersion } from "./app/version.ts";

declare const process: { env: Record<string, string | undefined> };

const installedProfile = process.env.WISEWAVE_PREVIEW_INSTALLED === "1";

export default defineConfig({
  name: "WiseWave",
  publisher: "Friston",
  bindings: "src/app/mygo.ts",
  identifier: "com.wisewave.app",
  version: appVersion,
  icon: "resources/images/icon.png",
  devUrl: installedProfile ? "" : "http://127.0.0.1:5173",
  devCommand: installedProfile ? "" : "npm run dev:web",
  buildCommand: "npm run build:web",
  frontendDist: "dist",
  updates: {
    publicKey: "O/7SwqOR9Z8sn8xhp/YTzxtaA5oa2pAfNna+kZbOpAI=",
    github: "Fristonn/WiseWave",
    deltas: 0,
  },
  windows: {
    installerInclude: "resources/installer.nsh",
  },
});
