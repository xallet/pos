#!/usr/bin/env node
// Cross-platform xalletd build + signing orchestrator.
//
// Builds the Go daemon for a target OS/arch, then applies platform-appropriate
// code signing so the virtual-machine (vz) adapter can boot Virtualization
// framework guests on macOS, or the Windows build can be Authenticode signed.
//
// Usage:
//   node infra/scripts/build-daemon.mjs [flags]
//
// Flags:
//   --platform <auto|macos|linux|windows>   target OS (default: host OS)
//   --arch     <auto|arm64|x64>             target arch (default: host arch)
//   --output   <path>                       exact output path
//   --dir      <path>                       output dir (default dist/<os>-<arch>)
//   --skip-sign                             build only, do not sign
//   --prod                                  production signing (real identity)
//   --identity <name-or-'-'>                macOS codesign identity (default: ad-hoc
//                                             '-' for dev, $MACOS_SIGNING_IDENTITY for prod)
//   --entitlements <path>                   macOS entitlements (default:
//                                             backend/vz.entitlements)
//
// Windows signing uses signtool when WINDOWS_CERT_FILE + WINDOWS_CERT_PASS (or a
// PFX via WINDOWS_CERT_PFX) are set; otherwise it is skipped with a warning.

import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { dirname, join, resolve } from 'node:path';
import { mkdirSync } from 'node:fs';

const appRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..');
const backendRoot = join(appRoot, 'backend');
const defaultEntitlements = join(backendRoot, 'vz.entitlements');

function usageAndExit() {
  const usage = `
Usage: node infra/scripts/build-daemon.mjs [--platform <os>] [--arch <arch>] [flags]

  --platform   auto | macos | linux | windows   (default: host)
  --arch       auto | arm64 | x64               (default: host)
  --output     <path>                           exact artifact path
  --dir        <path>                           output directory
  --skip-sign                                  build only
  --prod                                       production signing (identity required)
  --identity   <codesign identity|->
  --entitlements <path>
`;
  process.stderr.write(usage);
  process.exit(2);
}

function arg(name) {
  const index = process.argv.indexOf('--' + name);
  if (index === -1) return undefined;
  return process.argv[index + 1];
}
function flag(name) {
  return process.argv.includes('--' + name);
}

const GOOS = { macos: 'darwin', darwin: 'darwin', linux: 'linux', windows: 'windows', win32: 'windows' };
const GOARCH = { arm64: 'arm64', aarch64: 'arm64', x64: 'amd64', amd64: 'amd64' };

function resolvePlatform() {
  const requested = arg('platform') ?? 'auto';
  if (requested === 'auto') return process.platform === 'win32' ? 'windows' : process.platform;
  return GOOS[requested] ? requested : usageAndExit();
}
function resolveArch() {
  const requested = arg('arch') ?? 'auto';
  if (requested === 'auto') return process.arch;
  return GOARCH[requested] ? requested : usageAndExit();
}

function signDarwin(output, { prod, identity }) {
  const entitlements = arg('entitlements') ?? defaultEntitlements;
  const effectiveIdentity =
    identity ??
    (prod ? process.env.MACOS_SIGNING_IDENTITY : '-');
  if (!effectiveIdentity) {
    process.stderr.write(
      `[sign] prod signing requested but MACOS_SIGNING_IDENTITY is not set; skipping\n`,
    );
    return false;
  }
  const codesign = spawnSync(
    'codesign',
    ['--force', '--options', 'runtime', '-s', effectiveIdentity, '--entitlements', entitlements, output],
    { stdio: 'inherit' },
  );
  if (codesign.status !== 0) {
    process.stderr.write(`[sign] codesign failed (${codesign.status})\n`);
    return false;
  }
  const verify = spawnSync('codesign', ['--verify', '--strict', '--verbose=2', output], { stdio: 'inherit' });
  if (verify.status !== 0) {
    process.stderr.write(`[sign] codesign verification failed\n`);
    return false;
  }
  process.stdout.write(`[sign] signed ${output} as "${effectiveIdentity}"\n`);
  return true;
}

function signWindows(output) {
  const signtool =
    process.env.WINDOWS_SIGNTOOL ||
    (process.env.WINDOWS_CERT_PFX
      ? 'signtool'
      : undefined);
  if (!signtool) {
    process.stderr.write(
      '[sign] Windows signing skipped. Set WINDOWS_CERT_PFX (+ WINDOWS_CERT_PASS) to sign.\n',
    );
    return false;
  }
  const args = ['sign', '/fd', 'SHA256'];
  if (process.env.WINDOWS_CERT_FILE) {
    args.push('/f', process.env.WINDOWS_CERT_FILE, '/p', process.env.WINDOWS_CERT_PASS || '');
  } else if (process.env.WINDOWS_CERT_PFX) {
    args.push('/f', process.env.WINDOWS_CERT_PFX, '/p', process.env.WINDOWS_CERT_PASS || '');
  }
  if (process.env.WINDOWS_TIMESTAMP_URL) {
    args.push('/tr', process.env.WINDOWS_TIMESTAMP_URL, '/td', 'SHA256');
  }
  args.push(output);
  const run = spawnSync(signtool, args, { stdio: 'inherit', shell: process.platform === 'win32' });
  if (run.status !== 0) {
    process.stderr.write(`[sign] signtool failed (${run.status})\n`);
    return false;
  }
  process.stdout.write(`[sign] signed ${output} (Authenticode SHA256)\n`);
  return true;
}

function main() {
  const platform = resolvePlatform();
  const arch = resolveArch();
  const goos = GOOS[platform] ?? platform;
  const goarch = GOARCH[arch] ?? arch;

  const output =
    arg('output') ??
    join(
      arg('dir') ?? join(appRoot, 'dist', `${goos}-${goarch}`),
      goos === 'windows' ? 'xalletd.exe' : 'xalletd',
    );
  mkdirSync(dirname(output), { recursive: true });

  // cgo stays enabled only on macOS so the vz adapter (darwin && cgo) compiles
  // and can load the Virtualization.framework at runtime.
  const cgo = goos === 'darwin' ? '1' : '0';
  const goCache = join(appRoot, '.gocache', `build-${goos}-${goarch}`);
  mkdirSync(goCache, { recursive: true });

  const build = spawnSync(
    process.env.GO_BINARY || 'go',
    ['build', '-o', output, './xalletd'],
    {
      cwd: backendRoot,
      env: { ...process.env, GOOS: goos, GOARCH: goarch, CGO_ENABLED: cgo, GOCACHE: goCache },
      stdio: 'inherit',
    },
  );
  if (build.error) {
    process.stderr.write(`go build error: ${build.error.message}\n`);
    process.exit(1);
  }
  if (build.status !== 0) process.exit(build.status ?? 1);
  console.log(`Built xalletd: ${output} (${goos}/${goarch}, cgo=${cgo})`);

  if (flag('skip-sign')) return 0;

  const prod = flag('prod');
  const identity = arg('identity');
  const ok =
    goos === 'darwin'
      ? signDarwin(output, { prod, identity })
      : goos === 'windows'
        ? signWindows(output)
        : true; // linux artifacts are unsigned

  if (!ok) {
    process.stderr.write('[sign] signing did not complete; artifact left in place\n');
  }
  return ok ? 0 : 1;
}

process.exit(main());
