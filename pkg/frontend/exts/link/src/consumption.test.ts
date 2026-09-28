import assert from 'node:assert/strict';
import { readdir, readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';
import test from 'node:test';

const root = dirname(fileURLToPath(import.meta.url));
async function sourceFiles(directory: string): Promise<string[]> {
  const entries = await readdir(directory, { withFileTypes: true });
  return (await Promise.all(entries.map(entry => entry.isDirectory() ? sourceFiles(join(directory, entry.name)) : entry.name.endsWith('.ts') ? [join(directory, entry.name)] : []))).flat();
}

test('portable SDKs have no Expo, React Native, or application-alias imports', async () => {
  const librariesRoot = join(root, '../../');
  const packageSources = [
    ['link', 'src'],
    ['mobile', 'contracts'],
    ['passport', 'src'],
    ['nearby', 'src'],
  ];
  const files = (await Promise.all(packageSources.map(([name, source]) => sourceFiles(join(librariesRoot, name, source))))).flat();
  const violations: string[] = [];
  for (const file of files) {
    const source = await readFile(file, 'utf8');
    if (/(?:from\s*|import\s*\()\s*['"](?:expo(?:-[^'"]*)?|react-native|@\/)/.test(source)) violations.push(file);
  }
  assert.deepEqual(violations, []);
});
