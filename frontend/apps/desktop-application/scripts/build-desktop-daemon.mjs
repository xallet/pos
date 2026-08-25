import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { loadDesktopFeatures, featuresSummary } from './desktop-features.mjs';

const appRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const workspaceRoot = resolve(appRoot, '../../..');
const backendRoot = join(workspaceRoot, 'backend');
const tauriDir = join(appRoot);
const binDir = join(workspaceRoot, 'dist', 'desktop', 'daemon');
const output = join(binDir, process.platform === 'win32' ? 'xalletd.exe' : 'xalletd');
const goCache = join(workspaceRoot, '.gocache', 'desktop-daemon');
const entitlements = join(backendRoot, 'vz.entitlements');

const features = loadDesktopFeatures();
console.log(`Desktop features: ${featuresSummary(features)}`);

mkdirSync(goCache, { recursive: true });

const EMPTY_ENTITLEMENTS = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict/></plist>
`;

// tauri.conf.json signs macOS bundles with tauri/vz.entitlements. Its
// content must reflect the enabled features so a non-VM build does not claim
// the virtualization entitlement. Write the full vz capability only when the
// macosVirtualization feature is on.
function useVzEntitlement() {
  return features.macosVirtualization && process.platform === 'darwin' && !process.env.XALLET_SKIP_SIGN;
}

function writeMacOSEntitlements() {
  const content = features.macosVirtualization
    ? readFileSync(entitlements, 'utf8')
    : EMPTY_ENTITLEMENTS;
  writeFileSync(join(tauriDir, 'vz.entitlements'), content);
}

// The daemon only ships on host builds. A link-node desktop build skips it.
if (!features.host) {
  console.log('Desktop host feature is off; skipping xalletd daemon build.');
  writeMacOSEntitlements();
  process.exit(0);
}

mkdirSync(binDir, { recursive: true });

const result = spawnSync(
  process.env.GO_BINARY || 'go',
  ['build', '-o', output, './cmd/xalletd'],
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
writeMacOSEntitlements();

// Ad-hoc/dev sign the daemon so macOS lets it run. When macosVirtualization is
// on we apply the virtualization entitlement; otherwise a plain signature keeps
// the binary loadable without claiming the VM capability.
if (process.platform === 'darwin' && !process.env.XALLET_SKIP_SIGN) {
  const identity = process.env.MACOS_SIGNING_IDENTITY || '-';
  const args = ['--force', '--options', 'runtime', '-s', identity];
  if (useVzEntitlement()) {
    args.push('--entitlements', entitlements);
  }
  args.push(output);
  const sign = spawnSync('codesign', args, { stdio: 'inherit' });
  if (sign.status !== 0) {
    throw new Error('Could not sign the desktop daemon');
  }
  console.log(
    `Signed desktop daemon${useVzEntitlement() ? ' with vz entitlement' : ''}: ${output} (${identity})`,
  );
}
