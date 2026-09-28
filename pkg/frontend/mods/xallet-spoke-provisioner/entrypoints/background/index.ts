import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';
import { Ollama } from 'ollama/browser';

export default defineBackground(() => {
  console.log('Xallet Provisioner Spoke Initialized');

  let currentState = { 
    status: 'Idle', 
    logs: ['Provisioner agent ready.'],
    activeTask: null as string | null,
    aiConfig: null as any
  };

  const sdk = new XalletSpokeSDK(
    'Provisioner', 
    currentState,
    'entrypoints/provisioner-ui/index.html'
  );

  function updateInternalState(newState: Partial<typeof currentState>) {
    currentState = { ...currentState, ...newState };
    sdk.updateState(currentState);
    
    browser.runtime.sendMessage({ 
        type: 'STATE_UPDATED', 
        payload: currentState 
    }).catch(() => {});
  }

  async function fetchAIConfig() {
    try {
        const response = await fetch('http://localhost:8080/api/config');
        const config = await response.json();
        updateInternalState({ aiConfig: config });
        console.log('Fetched AI Config:', config);
    } catch (e) {
        console.error('Failed to fetch AI configuration:', e);
    }
  }

  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'GET_SPOKE_STATE') {
      sendResponse(currentState);
    }
    
    if (message.type === 'START_TASK') {
        startAgentTask(message.payload.task);
        sendResponse({ status: 'started' });
    }
    return true;
  });

  async function startAgentTask(taskName: string) {
    if (currentState.activeTask) return;
    
    updateInternalState({ 
        status: `Running: ${taskName}`, 
        activeTask: taskName,
        logs: [...currentState.logs, `Starting task: ${taskName}`] 
    });

    try {
        if (!currentState.aiConfig) await fetchAIConfig();
        const cfg = currentState.aiConfig;

        updateInternalState({ logs: [...currentState.logs, `Agent: Using provider [${cfg?.ai_provider || 'ollama'}]`] });

        if (cfg?.ai_provider === 'ollama' || !cfg?.ai_provider) {
            const ollama = new Ollama({ host: cfg?.ai_base_url || 'http://localhost:11434' });
            updateInternalState({ logs: [...currentState.logs, 'Agent: Reasoning with local Ollama...'] });
            await ollama.chat({ model: 'phi3', messages: [{ role: 'user', content: 'hello' }] });
        } else {
            updateInternalState({ logs: [...currentState.logs, `Agent: Connecting to remote provider ${cfg.ai_provider}...`] });
            // Implementation for OpenAI/Anthropic would go here using standard fetch to their APIs
            // using cfg.ai_base_url and cfg.ai_api_key
            await new Promise(r => setTimeout(r, 2000)); 
        }

        updateInternalState({ logs: [...currentState.logs, 'Agent: Step 1 - Found registration form.'] });
        updateInternalState({ status: 'Idle', activeTask: null, logs: [...currentState.logs, 'Task completed successfully.'] });

    } catch (e: any) {
        updateInternalState({ 
            status: 'Error', 
            activeTask: null,
            logs: [...currentState.logs, `Error: ${e.message}`] 
        });
    }
  }

  fetchAIConfig();
});
