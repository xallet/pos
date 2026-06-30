import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';
import {
  type BrowserDriver,
  type XalletServiceManifest,
  listXalletServicesForHost,
} from '@xallet/runtime-core';
import { type FileSystemTree, WebContainer } from '@webcontainer/api';

export default defineBackground(() => {
  console.log('Xallet Runtime Spoke Initialized');

  const services = listXalletServicesForHost('web-extension');

  let currentState = { 
    status: 'Ready',
    booted: false,
    services,
    selectedServiceId: services[0]?.id ?? '',
    runningServiceId: undefined as string | undefined,
    previewUrl: undefined as string | undefined,
    output: ['WebContainer host ready. Select a workload to start.'],
  };

  const sdk = new XalletSpokeSDK(
    'WebContainer Host',
    currentState,
    'entrypoints/runtime-ui/index.html'
  );

  let webcontainerInstance: WebContainer | null = null;
  let runningProcess: any = null;

  function updateInternalState(newState: Partial<typeof currentState>) {
    currentState = { ...currentState, ...newState };
    sdk.updateState(currentState);
    
    // Broadcast to our own Remote UI (the terminal iframe)
    browser.runtime.sendMessage({ 
        type: 'STATE_UPDATED', 
        payload: currentState 
    }).catch(() => {}); // Ignore if UI not open
  }

  function appendOutput(line: string) {
    updateInternalState({ output: [...currentState.output, line].slice(-500) });
  }

  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'GET_SPOKE_STATE') {
      sendResponse(currentState);
    }
    if (message.type === 'START_SERVICE') {
      startService(message.payload.serviceId);
      sendResponse({ status: 'starting' });
    }
    if (message.type === 'RUN_COMMAND') {
      const command = message.payload.command;
      runCommand(command);
      sendResponse({ status: 'command_sent' });
    }
    return true;
  });

  async function ensureWebContainer() {
    if (webcontainerInstance) {
      return webcontainerInstance;
    }

    updateInternalState({ status: 'Booting WebContainer...' });
    webcontainerInstance = await WebContainer.boot();
    updateInternalState({ status: 'WebContainer ready', booted: true });
    return webcontainerInstance;
  }

  function getWebContainerDriver(service: XalletServiceManifest) {
    const driver = service.hosts['web-extension']?.driver as BrowserDriver | undefined;
    return driver?.kind === 'webcontainer' ? driver : undefined;
  }

  function toWebContainerTree(files: Record<string, string>) {
    return Object.fromEntries(
      Object.entries(files).map(([path, contents]) => [
        path,
        {
          file: {
            contents,
          },
        },
      ]),
    ) as FileSystemTree;
  }

  async function runCommand(command: string) {
    if (!webcontainerInstance) {
      appendOutput(`$ ${command}`);
      appendOutput('Error: WebContainer is not booted.');
      return;
    }

    appendOutput(`$ ${command}`);
    const [binary, ...args] = splitCommand(command);
    if (!binary) return;

    const process = await webcontainerInstance.spawn(binary, args);
    process.output.pipeTo(
      new WritableStream({
        write(chunk) {
          appendOutput(chunk);
        },
      }),
    );

    const exitCode = await process.exit;
    appendOutput(`Command exited with ${exitCode}.`);
  }

  async function startService(serviceId: string) {
    const service = services.find((item) => item.id === serviceId);
    const driver = service ? getWebContainerDriver(service) : undefined;

    if (!service || !driver) {
      appendOutput(`Cannot start ${serviceId}: no WebContainer driver configured.`);
      return;
    }

    updateInternalState({
      status: `Starting ${service.name}...`,
      selectedServiceId: service.id,
      runningServiceId: service.id,
      previewUrl: undefined,
      output: [`Mounting ${service.name}...`],
    });

    const instance = await ensureWebContainer();
    runningProcess?.kill?.();
    await instance.mount(toWebContainerTree(driver.files));

    if (driver.installCommand) {
      await runCommand(driver.installCommand);
    }

    instance.on('server-ready', (port, url) => {
      if (port === driver.previewPort) {
        updateInternalState({ previewUrl: url });
      }
    });

    const [binary, ...args] = splitCommand(driver.startCommand);
    if (!binary) {
      appendOutput(`Cannot start ${service.name}: empty start command.`);
      updateInternalState({ status: `${service.name} failed` });
      return;
    }

    runningProcess = await instance.spawn(binary, args);
    runningProcess.output.pipeTo(
      new WritableStream({
        write(chunk) {
          appendOutput(chunk);
        },
      }),
    );

    updateInternalState({ status: `${service.name} running` });
  }

  function splitCommand(command: string) {
    return command.match(/(?:[^\s"]+|"[^"]*")+/g)?.map((part) => part.replace(/^"|"$/g, '')) ?? [];
  }
});
