#!/usr/bin/env node
// Build reusable Package drivers and selected-process platform-extension
// entrypoints declared by the registry. Both remain declarative registry data;
// multiple declarations may intentionally share one executable.
//
// Usage:
//   node bin/build-packages.mjs
//   node bin/build-packages.mjs --platform windows --arch x64
//   node bin/build-packages.mjs --only xallet-package-webview-organizer
//   node bin/build-packages.mjs --list

import { readdirSync, existsSync, mkdirSync, readFileSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const workspaceRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const backendRoot = join(workspaceRoot, 'pkg', 'backend');
const commandRoot = join(backendRoot, 'cmd');

function argument(name) {
  const index = process.argv.indexOf(`--${name}`);
  return index === -1 ? undefined : process.argv[index + 1];
}

function hasFlag(name) {
  return process.argv.includes(`--${name}`);
}

function usage() {
  process.stderr.write(`
Usage: node bin/build-packages.mjs [options]

  --platform <auto|darwin|linux|windows>  target OS (default: host OS)
  --arch <auto|arm64|amd64>               target architecture (default: host)
  --output-dir <path>                     output directory (default: dist/packages)
  --only <command[,command...]>           build selected driver commands
  --list                                 list discovered driver commands
`);
}

function targetPlatform() {
  const requested = argument('platform') ?? 'auto';
  if (requested === 'auto') return process.platform === 'win32' ? 'windows' : process.platform;
  if (requested === 'macos') return 'darwin';
  if (requested === 'win32') return 'windows';
  if (requested === 'darwin' || requested === 'linux' || requested === 'windows') return requested;
  usage();
  process.exit(2);
}

function targetArchitecture() {
  const requested = argument('arch') ?? 'auto';
  if (requested === 'auto') return process.arch === 'x64' ? 'amd64' : process.arch;
  if (requested === 'x64') return 'amd64';
  if (requested === 'aarch64') return 'arm64';
  if (requested === 'arm64' || requested === 'amd64') return requested;
  usage();
  process.exit(2);
}

function packageCommands() {
  const manifestRoot = join(workspaceRoot, 'infra', 'registry', 'plugins');
  if (!existsSync(manifestRoot)) return [];

  const commands = new Set();
  for (const entry of readdirSync(manifestRoot, { withFileTypes: true })) {
    if (entry.isDirectory() || !entry.name.endsWith('.xallet.yaml')) continue;
    const manifestPath = join(manifestRoot, entry.name);
    const payload = readFileSync(manifestPath, 'utf8');
    const match = payload.match(/^\s*executable:\s*([^\s#]+)\s*$/m);
    if (!match) throw new Error(`${entry.name}: Package manifest is missing executable`);
    const executable = match[1].replace(/^['"]|['"]$/g, '');
    const prefix = 'dist/packages/';
    if (!executable.startsWith(prefix)) {
      throw new Error(`${entry.name}: executable must be under ${prefix}`);
    }
    const command = executable.slice(prefix.length).replace(/\.exe$/, '');
    if (!command.startsWith('xallet-package-')) {
      throw new Error(`${entry.name}: executable is not a Package driver command`);
    }
    if (!existsSync(join(commandRoot, command, 'main.go'))) {
      throw new Error(`${entry.name}: driver command source is missing for ${command}`);
    }
    commands.add(command);
  }
  return [...commands].sort();
}

function extensionCommands() {
  const manifestRoot = join(workspaceRoot, 'infra', 'registry', 'extensions');
  if (!existsSync(manifestRoot)) return [];

  const commands = new Set();
  for (const entry of readdirSync(manifestRoot, { withFileTypes: true })) {
    if (entry.isDirectory() || !entry.name.endsWith('.xallet.yaml')) continue;
    const manifestPath = join(manifestRoot, entry.name);
    const payload = readFileSync(manifestPath, 'utf8');
    if (!/^\s*-\s*process-ipc\s*$/m.test(payload)) continue;
    const match = payload.match(/^\s*executable:\s*([^\s#]+)\s*$/m);
    if (!match) throw new Error(`${entry.name}: process-ipc extension is missing executable`);
    const executable = match[1].replace(/^['"]|['"]$/g, '').replace(/\.exe$/, '');
    if (executable.includes('/') || !executable.startsWith('xallet-package-')) {
      throw new Error(`${entry.name}: extension executable must be an installed xallet-package command filename`);
    }
    if (!existsSync(join(commandRoot, executable, 'main.go'))) {
      throw new Error(`${entry.name}: extension command source is missing for ${executable}`);
    }
    commands.add(executable);
  }
  return [...commands].sort();
}

function selectedCommands() {
  const discovered = [...new Set([...packageCommands(), ...extensionCommands()])].sort();
  const requested = argument('only');
  if (!requested) return discovered;
  const selected = requested.split(',').map((value) => value.trim()).filter(Boolean);
  const unknown = selected.filter((name) => !discovered.includes(name));
  if (unknown.length > 0) {
    throw new Error(`unknown Package command(s): ${unknown.join(', ')}`);
  }
  return selected;
}

function main() {
  const commands = [...new Set([...packageCommands(), ...extensionCommands()])].sort();
  if (hasFlag('list')) {
    process.stdout.write(`${commands.join('\n')}\n`);
    return 0;
  }

  const goos = targetPlatform();
  const goarch = targetArchitecture();
  const outputDirectory = resolve(workspaceRoot, argument('output-dir') ?? 'dist/packages');
  const cacheDirectory = join(workspaceRoot, '.gocache', `packages-${goos}-${goarch}`);
  const selected = selectedCommands();
  mkdirSync(outputDirectory, { recursive: true });
  mkdirSync(cacheDirectory, { recursive: true });

  for (const command of selected) {
    const output = join(outputDirectory, goos === 'windows' ? `${command}.exe` : command);
    const result = spawnSync(process.env.GO_BINARY || 'go', ['build', '-o', output, `./cmd/${command}`], {
      cwd: backendRoot,
      env: {
        ...process.env,
        GOOS: goos,
        GOARCH: goarch,
        CGO_ENABLED: goos === 'darwin' ? '1' : '0',
        GOCACHE: cacheDirectory,
      },
      stdio: 'inherit',
    });
    if (result.error) {
      throw new Error(`could not build ${command}: ${result.error.message}`);
    }
    if (result.status !== 0) {
      return result.status ?? 1;
    }
    console.log(`Built Package: ${output} (${goos}/${goarch})`);
  }
  console.log(`Built ${selected.length} Package driver entrypoints in ${outputDirectory}`);
  return 0;
}

try {
  process.exit(main());
} catch (error) {
  process.stderr.write(`${error instanceof Error ? error.message : String(error)}\n`);
  process.exit(1);
}
