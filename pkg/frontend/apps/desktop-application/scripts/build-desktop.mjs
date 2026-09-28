import { copyFileSync, cpSync, existsSync, mkdirSync, readdirSync, rmSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const appRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const workspaceRoot = resolve(appRoot, '../../../..');
const targetDir = join(workspaceRoot, 'dist', 'desktop', 'target');
const tauri = join(
  workspaceRoot,
  'node_modules',
  '.bin',
  process.platform === 'win32' ? 'tauri.cmd' : 'tauri',
);

mkdirSync(targetDir, { recursive: true });
const result = spawnSync(tauri, ['build', '--config', 'tauri.conf.json'], {
  cwd: appRoot,
  env: { ...process.env, CARGO_TARGET_DIR: targetDir },
  stdio: 'inherit',
});

if (result.error) {
  throw new Error(`Could not start the Tauri build: ${result.error.message}`);
}
if (result.status !== 0) process.exit(result.status ?? 1);

// Cargo/Tauri owns dist/desktop/target as its build cache. Stage only the
// distributable macOS artifacts into a stable, human-facing output directory.
if (process.platform === 'darwin') {
  const bundleRoot = join(targetDir, 'release', 'bundle');
  const sourceApp = join(bundleRoot, 'macos', 'Xallet.app');
  const releaseRoot = join(workspaceRoot, 'dist', 'desktop', 'macos');
  const stagedApp = join(releaseRoot, 'Xallet.app');
  if (!existsSync(sourceApp)) throw new Error(`Tauri did not produce ${sourceApp}`);
  mkdirSync(releaseRoot, { recursive: true });
  rmSync(stagedApp, { recursive: true, force: true });
  cpSync(sourceApp, stagedApp, { recursive: true });

  const dmgRoot = join(bundleRoot, 'dmg');
  if (existsSync(dmgRoot)) {
    for (const entry of readdirSync(dmgRoot)) {
      if (entry.endsWith('.dmg')) copyFileSync(join(dmgRoot, entry), join(releaseRoot, entry));
    }
  }
  console.log(`Staged macOS release artifacts: ${releaseRoot}`);
}
