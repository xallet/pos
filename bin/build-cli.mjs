#!/usr/bin/env node
// Cross-platform build helper for the standalone Xallet command client.
// The CLI is a public /v1 client and has no host-native dependencies.
//
// Usage:
//   node bin/build-cli.mjs [--platform <auto|macos|linux|windows>]
//                         [--arch <auto|arm64|x64>]
//                         [--output <path>] [--dir <path>]

import { mkdirSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const backend = join(root, 'pkg', 'backend');
const platformMap = { macos: 'darwin', darwin: 'darwin', linux: 'linux', windows: 'windows', win32: 'windows' };
const archMap = { arm64: 'arm64', aarch64: 'arm64', x64: 'amd64', amd64: 'amd64' };

function value(name) {
  const index = process.argv.indexOf(`--${name}`);
  return index === -1 ? undefined : process.argv[index + 1];
}

function usage() {
  process.stderr.write('Usage: node bin/build-cli.mjs [--platform <os>] [--arch <arch>] [--output <path>] [--dir <path>]\n');
  process.exit(2);
}

function platform() {
  const requested = value('platform') ?? 'auto';
  if (requested === 'auto') return process.platform === 'win32' ? 'windows' : process.platform;
  if (!platformMap[requested]) usage();
  return requested;
}

function arch() {
  const requested = value('arch') ?? 'auto';
  if (requested === 'auto') return process.arch;
  if (!archMap[requested]) usage();
  return requested;
}

const selectedPlatform = platform();
const selectedArch = arch();
const goos = platformMap[selectedPlatform] ?? selectedPlatform;
const goarch = archMap[selectedArch] ?? selectedArch;
const output = value('output') ?? join(value('dir') ?? join(root, 'dist', `${goos}-${goarch}`), goos === 'windows' ? 'xallet.exe' : 'xallet');
mkdirSync(dirname(output), { recursive: true });

const result = spawnSync(process.env.GO_BINARY || 'go', ['build', '-o', output, './cmd/xallet'], {
  cwd: backend,
  env: { ...process.env, GOOS: goos, GOARCH: goarch, CGO_ENABLED: '0', GOCACHE: join(root, '.gocache', `cli-${goos}-${goarch}`) },
  stdio: 'inherit',
});
if (result.error) {
  process.stderr.write(`go build error: ${result.error.message}\n`);
  process.exit(1);
}
if (result.status !== 0) process.exit(result.status ?? 1);
process.stdout.write(`Built xallet: ${output} (${goos}/${goarch})\n`);
