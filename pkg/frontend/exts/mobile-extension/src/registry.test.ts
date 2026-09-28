import assert from 'node:assert/strict';
import test from 'node:test';
import { MobileExtensionRegistry } from './registry';
import { XALLET_KEYBOARD_STARTER_PACK } from './starter-pack';

function memoryStore() {
  let registry: string | null = null;
  return {
    readRegistry: async () => registry,
    writeState: async (value: string) => { registry = value; },
  };
}

test('extension installs and granted capabilities stay within each app storage namespace', async () => {
  const appA = new MobileExtensionRegistry(memoryStore());
  const appB = new MobileExtensionRegistry(memoryStore());
  await appA.install(XALLET_KEYBOARD_STARTER_PACK);
  const registryA = await appA.get();
  const registryB = await appB.get();
  assert.equal(registryA.extensions.length, 1);
  assert.equal(registryA.extensions[0].manifest.permissions.selection, true);
  assert.equal(registryB.extensions.length, 0);
});
