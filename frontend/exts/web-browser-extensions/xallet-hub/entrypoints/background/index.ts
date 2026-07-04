import { XalletHubSDK } from '@xallet/browser-ext-sdk';
import {
  getRegistryService,
  listRegistryTargetsForBrowser,
  listRegistryServices,
  toRegistryTargetView,
} from '@xallet/runtime-core';

export default defineBackground(() => {
  console.log('Xallet Hub Background Initialized');

  // Initialize Hub SDK
  const hub = new XalletHubSDK({
    username: 'XalletUser',
    id: 'x-12345',
  });

  browser.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (message.type === 'GET_REGISTRY_SERVICES') {
      sendResponse(
        listRegistryServices().map((service) => ({
          ...service,
          targets: listRegistryTargetsForBrowser(service),
        })),
      );
      return true;
    }

    if (message.type === 'RUN_REGISTRY_TARGET') {
      runRegistryTarget(message.payload.serviceId, message.payload.targetId)
        .then(sendResponse)
        .catch((error) => {
          sendResponse({ ok: false, error: error instanceof Error ? error.message : String(error) });
        });
      return true;
    }

    return false;
  });

  async function runRegistryTarget(serviceId: string, targetId: string) {
    const service = getRegistryService(serviceId);
    const runner = service?.runners[targetId];
    if (!service || !runner) {
      return { ok: false, error: `Unknown registry target ${serviceId}:${targetId}` };
    }

    const target = toRegistryTargetView(targetId, runner);
    if (!target.supported) {
      return { ok: false, error: target.message };
    }

    if (runner.driver === 'webcontainer') {
      const spoke = findSpoke('WebContainer Host');
      if (!spoke) {
        return { ok: false, error: 'Install or enable the Xallet WebContainer Runtime spoke first.' };
      }
      return browser.runtime.sendMessage(spoke.id, {
        type: 'START_SERVICE',
        payload: { serviceId },
      });
    }

    if (runner.driver === 'nodepod') {
      const spoke = findSpoke('Nodepod Runtime');
      if (!spoke) {
        return { ok: false, error: 'Install or enable the Xallet Nodepod Runtime spoke first.' };
      }
      return browser.runtime.sendMessage(spoke.id, {
        type: 'START_SERVICE',
        payload: { serviceId },
      });
    }

    if (runner.driver === 'extension-spoke') {
      const spoke = findSpoke(service.name);
      if (!spoke) {
        return {
          ok: false,
          error: `Install or enable ${runner.package ?? service.name} to use this browser capability.`,
        };
      }
      return {
        ok: true,
        status: 'ready',
        spoke,
        message: `${service.name} spoke is active.`,
      };
    }

    return {
      ok: false,
      error: `${target.name} is visible in the browser but must be executed by another Xallet host.`,
    };
  }

  function findSpoke(name: string) {
    return Array.from(hub.getRegistry().values()).find((spoke) => spoke.name === name);
  }
});
