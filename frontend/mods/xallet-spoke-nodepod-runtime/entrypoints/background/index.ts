import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';
import {
  type XalletControlEventLike,
} from '@xallet/browser-ext-sdk';
import { Nodepod, type NodepodProcess } from '@scelar/nodepod';
import {
  type XalletRegistryRunner,
  type XalletRegistryServiceManifest,
  listRunnableRegistryServicesForBrowser,
} from '@xallet/runtime-core';

type NodepodRunner = XalletRegistryRunner & {
  entry: string;
  files: Record<string, string>;
};

export default defineBackground(() => {
  console.log('Xallet Nodepod Runtime Spoke Initialized');

  const services = listRunnableRegistryServicesForBrowser();

  let currentState = {
    status: 'Ready',
    booted: false,
    services,
    selectedServiceId: services[0]?.id ?? '',
    runningServiceId: undefined as string | undefined,
    output: ['Nodepod runtime ready. Select a workload to start.'],
    port: undefined as number | undefined,
  };

  const sdk = new XalletSpokeSDK(
    'Nodepod Runtime',
    currentState,
    'entrypoints/runtime-ui/index.html',
  );

  let pod: Nodepod | null = null;
  let runningProcess: NodepodProcess | null = null;
  let lazyKill: () => void = () => {};

  function updateInternalState(newState: Partial<typeof currentState>) {
    currentState = { ...currentState, ...newState };
    sdk.updateState(currentState);
    browser.runtime.sendMessage({ type: 'STATE_UPDATED', payload: currentState }).catch(() => {});
  }

  function appendOutput(line: string) {
    updateInternalState({ output: [...currentState.output, line].slice(-500) });
  }

  async function report(kind: string, payload: Record<string, unknown> = {}) {
    const event: XalletControlEventLike = {
      kind,
      payload,
      occurredAt: new Date().toISOString(),
    };
    const result = await sdk.reportEvent(event);
    if (result && result.ok) {
      appendOutput(`Reported ${kind} to paired host.`);
    }
  }

  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'GET_SPOKE_STATE') {
      sendResponse(currentState);
    }
    if (message.type === 'START_SERVICE') {
      startService(message.payload.serviceId).then(() => sendResponse({ status: 'starting' }));
    }
    if (message.type === 'RUN_COMMAND') {
      runCommand(message.payload.command).then(() => sendResponse({ status: 'command_sent' }));
    }
    return true;
  });

  async function ensurePod() {
    if (pod) {
      return pod;
    }
    updateInternalState({ status: 'Booting Nodepod runtime...' });
    pod = await Nodepod.boot({ headless: true, serviceWorker: false });
    updateInternalState({ status: 'Nodepod runtime ready', booted: true });
    await report('NODEPOD_READY', {});
    return pod;
  }

  function getNodepodRunner(service: XalletRegistryServiceManifest): NodepodRunner | undefined {
    const runner = Object.values(service.runners ?? {}).find((r) => r?.driver === 'nodepod');
    return runner?.driver === 'nodepod' && runner.entry && runner.files
      ? (runner as NodepodRunner)
      : undefined;
  }

  async function runCommand(command: string) {
    appendOutput(`$ ${command}`);
    if (!pod) {
      appendOutput('Error: Nodepod runtime is not booted.');
      return;
    }
    const [binary, ...args] = splitCommand(command);
    if (!binary) return;
    try {
      const proc = await pod.spawn(binary, args, { cwd: '/' });
      proc.on('output', (chunk) => appendOutput(chunk));
      const outcome = await proc.completion;
      appendOutput(`Command exited with ${outcome.exitCode}.`);
    } catch (error) {
      appendOutput(`Error: ${error instanceof Error ? error.message : String(error)}`);
    }
  }

  async function startService(serviceId: string) {
    const service = services.find((item) => item.id === serviceId);
    const runner = service ? getNodepodRunner(service) : undefined;

    if (!service || !runner) {
      appendOutput(`Cannot start ${serviceId}: no Nodepod driver configured.`);
      return;
    }

    updateInternalState({
      status: `Starting ${service.name}...`,
      selectedServiceId: service.id,
      runningServiceId: service.id,
      output: [`Booting ${service.name} inside Nodepod...`],
    });

    const instance = await ensurePod();
    lazyKill();
    runningProcess = null;

    for (const [path, contents] of Object.entries(runner.files)) {
      try {
        await instance.fs.writeFile(path, contents);
      } catch {
        await instance.fs.mkdir(path.split('/').slice(0, -1).join('/') || '/', { recursive: true });
        await instance.fs.writeFile(path, contents);
      }
    }

    const [binary, ...args] = splitCommand(runner.entry);
    appendOutput(`$ ${binary} ${args.join(' ')}`);
    const proc = await instance.spawn(binary, args, { cwd: '/' });
    runningProcess = proc;
    lazyKill = () => proc.kill();

    proc.on('output', (chunk) => appendOutput(chunk));
    proc.on('error', (chunk) => appendOutput(chunk));
    proc.on('exit', (code) => {
      appendOutput(`${service.name} exited with ${code}.`);
      updateInternalState({ status: `${service.name} exited` });
      runningProcess = null;
    });

    updateInternalState({ status: `${service.name} running in Nodepod` });
    await report('NODEPOD_SERVICE_STARTED', { serviceId: service.id, entry: runner.entry });
  }

  function splitCommand(command: string) {
    return command.match(/(?:[^\s"]+|"[^"]*")+/g)?.map((part) => part.replace(/^"|"$/g, '')) ?? [];
  }
});
