#!/usr/bin/env node

import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const workspaceRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const distributionRoot = join(workspaceRoot, 'dist', 'extensions');
const requestedTargets = new Set(
  process.argv
    .filter((argument) => argument.startsWith('--target='))
    .map((argument) => argument.slice('--target='.length)),
);
const targets = requestedTargets.size > 0 ? requestedTargets : new Set(['chromium', 'firefox']);
const npm = process.platform === 'win32' ? 'npm.cmd' : 'npm';

const extensionDirectories = [
  join(workspaceRoot, 'pkg', 'frontend', 'apps', 'web'),
  ...readdirSync(join(workspaceRoot, 'pkg', 'frontend', 'mods'), { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => join(workspaceRoot, 'pkg', 'frontend', 'mods', entry.name))
    .filter((directory) => existsSync(join(directory, 'wxt.config.ts')))
    .sort(),
];

const targetConfig = {
  chromium: { script: 'build', sourceDirectory: 'chrome-mv3' },
  firefox: { script: 'build:firefox', sourceDirectory: 'firefox-mv2' },
};

for (const target of targets) {
  if (!targetConfig[target]) {
    throw new Error(`Unsupported extension target: ${target}. Use chromium or firefox.`);
  }
}

function packageInfo(directory) {
  const manifest = JSON.parse(readFileSync(join(directory, 'package.json'), 'utf8'));
  const id = manifest.name === 'browser-extension' ? 'browser-extension' : basename(directory);
  return {
    id,
    workspace: manifest.name,
    name: id === 'browser-extension' ? 'Xallet Browser Link' : manifest.name.replace(/^@xallet\//, ''),
    sourceRoot: join(workspaceRoot, 'dist', id),
  };
}

function runWorkspaceScript(extension, script) {
  const result = spawnSync(npm, ['--workspace', extension.workspace, 'run', script], {
    cwd: workspaceRoot,
    stdio: 'inherit',
  });
  if (result.error) throw new Error(`Could not build ${extension.name}: ${result.error.message}`);
  if (result.status !== 0) process.exit(result.status ?? 1);
}

function installationGuide(extension, target) {
  if (target === 'firefox') {
    return `# ${extension.name}\n\n1. Open about:debugging#/runtime/this-firefox in Firefox.\n2. Choose Load Temporary Add-on.\n3. Select manifest.json in this folder.\n\nFirefox requires a Mozilla-signed add-on for permanent installation. This folder is a ready local/development build.\n`;
  }
  return `# ${extension.name}\n\n1. Open chrome://extensions (or edge://extensions / brave://extensions).\n2. Turn on Developer mode.\n3. Choose Load unpacked.\n4. Select this folder.\n\nThis is a ready unpacked extension build. Keep the folder where the browser can continue to read it.\n`;
}

mkdirSync(distributionRoot, { recursive: true });
const catalog = {
  schema: 'xallet.extensions.v1',
  builtAt: new Date().toISOString(),
  extensions: [],
};

for (const directory of extensionDirectories) {
  const extension = packageInfo(directory);
  for (const target of targets) {
    const config = targetConfig[target];
    runWorkspaceScript(extension, config.script);
    const source = join(extension.sourceRoot, config.sourceDirectory);
    if (!existsSync(join(source, 'manifest.json'))) {
      throw new Error(`${extension.name} did not produce ${config.sourceDirectory}/manifest.json`);
    }
    const destination = join(distributionRoot, extension.id, target);
    rmSync(destination, { recursive: true, force: true });
    mkdirSync(destination, { recursive: true });
    cpSync(source, destination, { recursive: true });
    writeFileSync(join(destination, 'INSTALL.md'), installationGuide(extension, target));
    catalog.extensions.push({
      id: extension.id,
      package: extension.workspace,
      name: extension.name,
      browser: target,
      relativePath: `${extension.id}/${target}`,
      installable: true,
    });
  }
}

writeFileSync(join(distributionRoot, 'catalog.json'), `${JSON.stringify(catalog, null, 2)}\n`);
writeFileSync(
  join(distributionRoot, 'README.md'),
  '# Xallet Extensions\n\nEach folder contains a browser-ready unpacked extension and its INSTALL.md guide. Chromium builds work in Chrome, Edge, Brave, and Arc. Firefox builds are ready for Firefox’s temporary add-on flow; permanent Firefox distribution requires Mozilla signing. Safari requires a separately signed native Safari extension container and is not represented as an installable folder here.\n',
);
console.log(`Staged ${catalog.extensions.length} ready extension builds in ${distributionRoot}`);
