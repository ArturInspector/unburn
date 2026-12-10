#!/usr/bin/env node
/**
 * Unburn Zero-Friction Installer & Launcher (`npx github:ArturInspector/unburn`)
 *
 * 1. Downloads prebuilt binary from GitHub Releases (or builds locally if Go is available)
 * 2. Copies Chrome/Edge/Brave extension permanently to ~/.unburn/extension
 * 3. Runs `unburn install` (background daemon + GNOME / macOS / Windows top-bar setup)
 */

import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const REPO = "ArturInspector/unburn";
const __dirname = path.dirname(fileURLToPath(import.meta.url));
const pkgRoot = path.resolve(__dirname, "..");
const home = os.homedir();
const isWin = process.platform === "win32";
const isMac = process.platform === "darwin";

const goos = isWin ? "windows" : isMac ? "darwin" : "linux";
const goarch = process.arch === "arm64" ? "arm64" : "amd64";
const binName = isWin ? "unburn.exe" : "unburn";
const binDir = isWin
  ? path.join(process.env.LOCALAPPDATA || path.join(home, "AppData", "Local"), "Unburn")
  : path.join(home, ".local", "bin");
const binPath = path.join(binDir, binName);
const extDest = path.join(home, ".unburn", "extension");

function findGoBinary() {
  const candidates = [
    "go",
    path.join(home, ".local", "go", "bin", "go"),
    "/usr/local/go/bin/go",
    "/opt/homebrew/bin/go",
  ];
  for (const c of candidates) {
    const res = spawnSync(c, ["version"], { stdio: "ignore" });
    if (res.status === 0) return c;
  }
  return null;
}

async function downloadReleaseBinary(dest) {
  const asset = `unburn-${goos}-${goarch}${isWin ? ".exe" : ""}`;
  const url = `https://github.com/${REPO}/releases/latest/download/${asset}`;
  try {
    const res = await fetch(url, { redirect: "follow" });
    if (!res.ok) return false;
    const buf = Buffer.from(await res.arrayBuffer());
    if (buf.length < 1_000_000) return false;
    fs.mkdirSync(path.dirname(dest), { recursive: true });
    fs.writeFileSync(dest, buf, { mode: 0o755 });
    return true;
  } catch {
    return false;
  }
}

function buildFromSource(dest) {
  const goBin = findGoBinary();
  if (!goBin) return false;
  if (!fs.existsSync(path.join(pkgRoot, "go.mod"))) return false;

  fs.mkdirSync(path.dirname(dest), { recursive: true });
  console.log(`Building unburn from source (${goos}/${goarch})...`);
  execFileSync(goBin, ["build", "-ldflags=-s -w", "-o", dest, "./cmd/unburn"], {
    cwd: pkgRoot,
    stdio: "inherit",
    env: { ...process.env, CGO_ENABLED: "0" },
  });
  if (!isWin) fs.chmodSync(dest, 0o755);
  return true;
}

function copyExtension() {
  const src = path.join(pkgRoot, "extension");
  if (!fs.existsSync(src)) return;
  fs.mkdirSync(extDest, { recursive: true });
  fs.cpSync(src, extDest, { recursive: true, force: true });
}

async function main() {
  const args = process.argv.slice(2);
  console.log("\n🔥 UNBURN — Local AI Subscription & Limit Optimizer\n");

  copyExtension();

  if (!fs.existsSync(binPath) || args.includes("--update")) {
    const downloaded = await downloadReleaseBinary(binPath);
    if (!downloaded) {
      const built = buildFromSource(binPath);
      if (!built) {
        console.error("Could not download a prebuilt binary and Go is not installed.");
        console.error("Install Go 1.23+ (https://go.dev/dl/) or download a release from:");
        console.error(`https://github.com/${REPO}/releases`);
        process.exit(1);
      }
    }
  }

  // Forward explicit subcommands (e.g. `npx unburn audit`, `npx unburn uninstall`)
  const sub = args.filter((a) => a !== "--update");
  if (sub.length > 0) {
    const r = spawnSync(binPath, sub, { stdio: "inherit" });
    process.exit(r.status ?? 0);
  }

  // Default 2-click experience: install daemon + top-bar popover, then run audit
  spawnSync(binPath, ["install"], { stdio: "inherit" });
  spawnSync(binPath, ["audit"], { stdio: "inherit" });

  console.log("\nNext steps:");
  console.log("  • Dashboard:  http://127.0.0.1:4242");
  console.log(`  • Extension:  Load unpacked in chrome://extensions -> ${extDest}`);
  console.log("");
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
