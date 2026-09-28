#!/usr/bin/env node

import {
  cpSync,
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  rmSync,
  statSync,
} from 'node:fs';
import { dirname, isAbsolute, join, relative, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const repositoryRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const sourceRoot = join(repositoryRoot, 'pkg', 'backend');
const distributionRoot = join(repositoryRoot, 'dist');
const publishableEntries = new Set([
  'cmd',
  'components',
  'extensions',
  'go.mod',
  'go.sum',
  'interfaces',
  'internal',
  'kernel',
  'protocol',
  'sdk',
  'transport',
  'vz.entitlements',
]);

function argument(name) {
  const index = process.argv.indexOf(`--${name}`);
  return index === -1 ? undefined : process.argv[index + 1];
}

function assertPublishableModule() {
  const goMod = readFileSync(join(sourceRoot, 'go.mod'), 'utf8');
  if (!/^module github\.com\/xallet\/xallet\s*$/m.test(goMod)) {
    throw new Error('pkg/backend/go.mod must declare module github.com/xallet/xallet');
  }

  const invalidImports = [];
  walk(sourceRoot, (path) => {
    if (!path.endsWith('.go')) return;
    const payload = readFileSync(path, 'utf8');
    if (payload.includes('github.com/akive/xallet/backend') || payload.includes('github.com/xallet/xallet/pkg/backend')) {
      invalidImports.push(relative(repositoryRoot, path));
    }
  });
  if (invalidImports.length > 0) {
    throw new Error(`Go source exposes a local backend path:\n${invalidImports.join('\n')}`);
  }
}

function walk(root, visit) {
  for (const entry of readdirSync(root, { withFileTypes: true })) {
    if (entry.name === 'vendor' || entry.name === 'node_modules' || entry.name === '.git') continue;
    const path = join(root, entry.name);
    if (entry.isDirectory()) {
      walk(path, visit);
    } else {
      visit(path);
    }
  }
}

function copyModule(destination) {
  cpSync(sourceRoot, destination, {
    recursive: true,
    filter(source) {
      const local = relative(sourceRoot, source);
      if (local === '') return true;
      const parts = local.split(sep);
      if (!publishableEntries.has(parts[0])) return false;
      if (
        parts.includes('vendor') ||
        parts.includes('node_modules') ||
        parts.includes('.git') ||
        parts.includes('.DS_Store') ||
        parts.includes('.gocache') ||
        parts.includes('tmp') ||
        parts.includes('target') ||
        parts.includes('build')
      ) {
        return false;
      }
      if (/\.(?:exe|dll|dylib|so)$/i.test(parts.at(-1) ?? '')) return false;
      if (local === join('components', 'workers', 'database-migrator', 'bin', 'xallet-migrate')) return false;
      return true;
    },
  });

  for (const fixture of [join('infra', 'registry'), join('infra', 'protocol'), 'example']) {
    const fixtureSource = join(repositoryRoot, fixture);
    if (existsSync(fixtureSource)) {
      cpSync(fixtureSource, join(destination, fixture), { recursive: true });
    }
  }
}

function main() {
  assertPublishableModule();

  const destination = resolve(repositoryRoot, argument('output-dir') ?? 'dist/go-module');
  const localDestination = relative(distributionRoot, destination);
  if (localDestination === '' || localDestination === '..' || localDestination.startsWith(`..${sep}`) || isAbsolute(localDestination)) {
    throw new Error('the Go module export directory must be a child of dist/');
  }
  if (existsSync(destination) && !statSync(destination).isDirectory()) {
    throw new Error(`Go module export target is not a directory: ${destination}`);
  }

  rmSync(destination, { recursive: true, force: true });
  mkdirSync(destination, { recursive: true });
  copyModule(destination);
  process.stdout.write(`Exported github.com/xallet/xallet module root to ${destination}\n`);
}

try {
  main();
} catch (error) {
  process.stderr.write(`${error instanceof Error ? error.message : String(error)}\n`);
  process.exit(1);
}
