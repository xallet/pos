import { readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

export const DESKTOP_FEATURE_KEYS = ['host', 'macosVirtualization'];

function envKey(key) {
  return `XALLET_${key.replace(/([a-z])([A-Z])/g, '$1_$2').toUpperCase()}`;
}

function boolEnv(value) {
  if (value === undefined || value === '') return undefined;
  return !['0', 'false', 'no', 'off'].includes(value.toLowerCase());
}

export function loadDesktopFeatures(configPath = desktopFeaturesConfigPath()) {
  const configured = readJson(configPath);
  const features = applyDefaults(configured);

  for (const key of DESKTOP_FEATURE_KEYS) {
    const override = boolEnv(process.env[envKey(key)]);
    if (override !== undefined) features[key] = override;
  }

  const coarse = process.env.XALLET_FEATURES;
  if (coarse !== undefined) {
    const enabled = new Set(
      coarse
        .split(',')
        .map((part) => part.trim())
        .filter(Boolean),
    );
    for (const key of DESKTOP_FEATURE_KEYS) {
      features[key] = enabled.has(key);
    }
  }

  if (!features.host) {
    features.macosVirtualization = false;
  }

  return features;
}

export function hasDesktopFeature(config, key) {
  return config[key];
}

function applyDefaults(configured) {
  const get = (key, fallback) => {
    if (typeof configured[key] === 'object' && configured[key] !== null) {
      const enabled = configured[key].enabled;
      if (typeof enabled === 'boolean') return enabled;
    }
    return fallback;
  };

  return {
    host: get('host', true),
    macosVirtualization: get('macosVirtualization', false),
  };
}

export function desktopFeaturesConfigPath() {
  const appRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');
  return join(appRoot, 'desktop-features.json');
}

function readJson(path) {
  try {
    return JSON.parse(readFileSync(path, 'utf8'));
  } catch {
    return {};
  }
}

export function featuresSummary(features) {
  return (
    Object.entries(features)
      .filter(([, enabled]) => enabled)
      .map(([key]) => key)
      .join(', ') || '(none)'
  );
}
