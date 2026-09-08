import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';

const appRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const read = (path) => readFileSync(resolve(appRoot, path), 'utf8');

test('desktop builds and bundles only client artifacts', () => {
  const config = JSON.parse(read('tauri.conf.json'));
  const pkg = JSON.parse(read('package.json'));
  const hooks = [config.build.beforeDevCommand, config.build.beforeBuildCommand];
  for (const command of hooks) {
    assert.doesNotMatch(command, /daemon|build:backend|build:packages|\bgo\b/);
  }
  assert.equal(pkg.scripts['daemon:build'], undefined);
  for (const [source, destination] of Object.entries(config.bundle.resources)) {
    assert.doesNotMatch(`${source} ${destination}`, /xalletd|backend|infra\/registry|desktop\/daemon/);
  }
  assert.equal(config.bundle.macOS.entitlements, undefined);
  assert.equal(existsSync(resolve(appRoot, 'scripts/build-desktop-daemon.mjs')), false);
});

test('desktop has no backend process or service lifecycle entrypoints', () => {
  const source = read('src/lib.rs');
  assert.doesNotMatch(source, /\b(?:launchctl|systemctl|schtasks|XALLET_DAEMON|XALLET_HOST|XALLET_MACOS_VIRTUALIZATION)\b/);
  assert.doesNotMatch(source, /\bfn (?:start_daemon_if_needed|install_runtime_service|remove_runtime_service|uninstall_runtime_service|runtime_binary)\b/);
  assert.doesNotMatch(source, /Mutex<Option<Child>>|"runtime\.host"|"vm\.virtualization"/);
  assert.match(source, /fn get_gateway_status\(\) -> GatewayStatus/);
  assert.match(source, /This client does not launch xalletd/);
});

test('client readiness uses a typed backend status, not display text', () => {
  const bridge = read('app/desktopBridge.ts');
  const app = read('app/main.tsx');
  assert.match(bridge, /GetGatewayStatus: \(\) => Promise<DesktopGatewayStatus>/);
  assert.match(app, /setGatewayStatus\(status.message\)/);
  assert.match(app, /return status.ready;/);
  assert.doesNotMatch(app, /status.startsWith\('gateway listening/);
});
