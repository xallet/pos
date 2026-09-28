import { listRegistryServices } from './registry';
import type {
  BrowserDriver,
  CloudDriver,
  DesktopDriver,
  XalletHostKind,
  XalletHostTarget,
  XalletHypervisor,
  XalletRegistryRunner,
  XalletRegistryServiceManifest,
  XalletServiceManifest,
} from './types';

export function createXalletServiceCatalog(
  registryServices: XalletRegistryServiceManifest[] = listRegistryServices(),
): XalletServiceManifest[] {
  return registryServices.map(registryServiceToCatalogManifest);
}

export const xalletServiceCatalog = createXalletServiceCatalog();

export function getXalletService(id: string) {
  return xalletServiceCatalog.find((service) => service.id === id);
}

export function listXalletServicesForHost(host: XalletHostKind) {
  return xalletServiceCatalog.filter((service) => service.hosts[host]?.enabled);
}

export function listUnsupportedXalletServicesForHost(host: XalletHostKind) {
  return xalletServiceCatalog.filter((service) => service.hosts[host] && !service.hosts[host]?.enabled);
}

export function registryServiceToCatalogManifest(service: XalletRegistryServiceManifest): XalletServiceManifest {
  return {
    id: service.id,
    name: service.name,
    version: service.version,
    summary: service.summary,
    category: service.category ?? 'utility',
    capabilities: service.capabilities ?? [],
    features: service.features,
    secrets: service.secrets,
    ports: service.ports,
    health: service.health,
    restart: service.restart,
    hosts: registryRunnersToHosts(service.runners),
  };
}

function registryRunnersToHosts(
  runners: XalletRegistryServiceManifest['runners'],
): Partial<Record<XalletHostKind, XalletHostTarget>> {
  const hosts: Partial<Record<XalletHostKind, XalletHostTarget>> = {};

  for (const [runnerId, runner] of Object.entries(runners).sort(([left], [right]) => {
    const leftPriority = runnerPriority(left);
    const rightPriority = runnerPriority(right);
    return leftPriority === rightPriority ? left.localeCompare(right) : leftPriority - rightPriority;
  })) {
    const host = hostForRunner(runnerId, runner);
    if (!host || hosts[host]) {
      continue;
    }

    hosts[host] = {
      enabled: runner.supported ?? defaultEnabledForRunner(runner),
      notes: runner.message,
      driver: driverForRunner(runner),
    };
  }

  return hosts;
}

function runnerPriority(runnerId: string) {
  switch (runnerId) {
    case 'local':
    case 'desktop':
      return 0;
    case 'web-extension':
      return 1;
    case 'safari':
      return 2;
    case 'mobile':
      return 3;
    default:
      return 10;
  }
}

function hostForRunner(runnerId: string, runner: XalletRegistryRunner): XalletHostKind | undefined {
  if (runnerId === 'local' || runnerId === 'desktop') {
    return 'desktop';
  }
  if (runnerId === 'safari') {
    return 'safari';
  }
  if (
    runnerId === 'web-extension' ||
    runner.driver === 'browser-hub' ||
    runner.driver === 'extension-spoke' ||
    runner.driver === 'webcontainer'
  ) {
    return 'web-extension';
  }
  if (runnerId === 'cloudflare' || runnerId === 'cloudflare-worker' || runner.driver === 'cloudflare-worker') {
    return 'cloudflare-worker';
  }
  if (runnerId === 'vercel' || runner.driver === 'vercel') {
    return 'vercel';
  }
  if (runnerId === 'mobile') {
    return 'mobile';
  }
  if (isDeployRunner(runner) || runner.driver === 'remote-control') {
    return runnerId;
  }
  if (runner.driver === 'process' || runner.driver === 'oci' || runner.driver === 'package-install') {
    return 'desktop';
  }
  return undefined;
}

function isDeployRunner(runner: XalletRegistryRunner) {
  return (
    runner.driver === 'deploy-command' ||
    runner.driver.endsWith('-worker') ||
    runner.driver === 'vercel' ||
    runner.action === 'deploy'
  );
}

function defaultEnabledForRunner(runner: XalletRegistryRunner) {
  return runner.driver !== 'remote-control';
}

function driverForRunner(runner: XalletRegistryRunner): DesktopDriver | BrowserDriver | CloudDriver | undefined {
  switch (runner.driver) {
    case 'oci':
      return {
        kind: 'oci',
        image: runner.image ?? '',
        platform: runner.platform,
        build: runner.build,
        command: runner.args,
        environment: runner.env,
        engine: runner.engine,
        endpoints: runner.endpoints,
        volumes: runner.volumes,
        secrets: runner.secrets,
        networks: runner.networks,
        resources: runner.resources,
        devices: runner.devices,
        containerHealth: runner.containerHealth,
        user: runner.user,
        workingDir: runner.workingDir,
        readOnly: runner.readOnly,
        replicas: runner.replicas,
      };
    case 'process':
      return {
        kind: 'process',
        command: runner.binary ?? runner.command ?? '',
        args: runner.args,
        cwd: runner.cwd,
      };
    case 'package-install':
      return {
        kind: 'package-install',
        implementation: runner.implementation ?? '',
        manager: runner.manager,
        capability: runner.capability,
        package: runner.package,
        binary: runner.binary,
        binaries: runner.binaries,
      };
    case 'virtual-machine':
      return {
        kind: 'virtual-machine',
        image: runner.image ?? '',
        hypervisor: (runner.hypervisor ?? 'qemu') as XalletHypervisor,
        disk: runner.disk,
        graphics: runner.graphics,
        environment: runner.env,
        resources: runner.resources,
        endpoints: runner.endpoints,
        volumes: runner.volumes,
        secrets: runner.secrets,
        guestHealth: runner.guestHealth,
        snapshot: runner.snapshot,
        replicas: runner.replicas,
      };
    case 'browser-hub':
      return {
        kind: 'browser-hub',
        package: runner.package ?? 'browser-extension',
        permissions: runner.permissions ?? [],
        commands: runner.commands ?? [],
      };
    case 'extension-spoke':
      return {
        kind: 'extension-spoke',
        package: runner.package ?? '',
        permissions: runner.permissions ?? [],
        commands: runner.commands ?? [],
        uiPath: runner.uiPath,
      };
    case 'webcontainer':
      return {
        kind: 'webcontainer',
        files: runner.files ?? {},
        installCommand: runner.installCommand,
        startCommand: runner.startCommand ?? runner.command ?? '',
        previewPort: runner.previewPort,
      };
    case 'nodepod':
      return {
        kind: 'nodepod',
        entry: runner.entry ?? '',
        files: runner.files ?? {},
      };
    case 'cloudflare-worker':
    case 'vercel':
    case 'deploy-command':
      return {
        kind: 'deploy-command',
        provider:
          runner.provider ??
          (runner.driver === 'cloudflare-worker' ? 'cloudflare' : runner.driver === 'vercel' ? 'vercel' : undefined),
        component: runner.component,
        project: runner.project,
        command: commandForRunner(runner),
        cwd: runner.cwd ?? '.',
        removeCommand: runner.removeCommand,
        removeArgs: runner.removeArgs,
      };
    case 'remote-control':
      return {
        kind: 'remote-control',
        reason: runner.message ?? `Use ${runner.target ?? 'another Xallet host'} for this runner.`,
      };
  }
}

function commandForRunner(runner: XalletRegistryRunner) {
  if (runner.command) {
    return runner.command;
  }
  if (runner.binary) {
    return [runner.binary, ...(runner.args ?? [])].join(' ');
  }
  return runner.driver;
}
