import './style.css';
import ReactDOM from 'react-dom/client';
import App from './App';

export default defineContentScript({
  matches: ['<all_urls>'],
  cssInjectionMode: 'ui',

  async main(ctx: any) {
    const ui = await createShadowRootUi(ctx, {
      name: 'xallet-sidebar',
      position: 'overlay',
      anchor: 'body',
      append: 'last',
      onMount: (container: HTMLElement) => {
        const root = ReactDOM.createRoot(container);
        root.render(<App />);
        return root;
      },
      onRemove: (root: ReturnType<typeof ReactDOM.createRoot> | undefined) => {
        root?.unmount();
      },
    });

    ui.mount();
  },
});
