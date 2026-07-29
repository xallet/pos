import { mkdirSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const appRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const workspaceRoot = resolve(appRoot, '../../..');
const backendRoot = join(workspaceRoot, 'backend');
const outputDir = join(appRoot, 'src-tauri', 'bin');
const output = join(outputDir, process.platform === 'win32' ? 'xalletd.exe' : 'xalletd');
const goCache = join(workspaceRoot, '.gocache', 'desktop-daemon');

mkdirSync(outputDir, { recursive: true });
mkdirSync(goCache, { recursive: true });

const result = spawnSync(
  process.env.GO_BINARY || 'go',
  ['build', '-o', output, './xalletd'],
  {
    cwd: backendRoot,
    env: { ...process.env, GOCACHE: goCache },
    stdio: 'inherit',
  },
);

if (result.error) {
  throw new Error(`Could not start Go to build xalletd: ${result.error.message}`);
}
if (result.status !== 0) {
  process.exit(result.status ?? 1);
}

console.log(`Built desktop daemon: ${output}`);
