import { useEffect, useMemo, useState } from 'react';
import { callNative, type DesktopRuntimeInventory, type DesktopRuntimeLayer } from './desktopBridge';
import { getCapabilities, type DesktopCapability } from './xalletV1';

function isProductLayer(layer: DesktopRuntimeLayer) {
  return layer.kind !== 'oci' && layer.kind !== 'virtualization';
}

function layerSource(layer: DesktopRuntimeLayer) {
  return layer.sourceKind === 'image' ? 'Image Layer' : 'Package Layer';
}

function organizerValues(inventory: DesktopRuntimeInventory, capabilities: DesktopCapability[]) {
  const values = ['Xallet local Organizer · coordinates this Computer’s Managers'];
  for (const capability of capabilities) {
    if (capability.kind !== 'organizer' || (capability.computerId && capability.computerId !== inventory.nodeId)) continue;
    values.push(`${capability.name} · ${capability.status}`);
  }
  // The capability endpoint is canonical. This fallback keeps the desktop
  // useful while connected to an older local daemon.
  for (const manager of inventory.managers) {
    if (manager.managerType === 'virtualizer') values.push(`${manager.name} · local virtualizer`);
  }
  return [...new Map(values.map((value) => [value.split(' · ')[0].toLowerCase(), value])).values()];
}

export function RuntimeInventory() {
  const [inventories, setInventories] = useState<DesktopRuntimeInventory[]>([]);
  const [capabilities, setCapabilities] = useState<DesktopCapability[]>([]);
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);

  async function refresh() {
    setBusy(true); setNotice('');
    try {
      const [nextInventories, nextCapabilities] = await Promise.all([
        callNative<DesktopRuntimeInventory[]>('GetRuntimeInventories'), getCapabilities(),
      ]);
      setInventories(nextInventories);
      setCapabilities(nextCapabilities);
    } catch (error) { setNotice(error instanceof Error ? error.message : 'Could not load this Computer’s available software.'); }
    finally { setBusy(false); }
  }

  useEffect(() => { void refresh(); const timer = window.setInterval(() => void refresh(), 10000); return () => window.clearInterval(timer); }, []);
  const totals = useMemo(() => inventories.reduce((value, inventory) => ({
    layers: value.layers + inventory.layers.filter(isProductLayer).length,
    managers: value.managers + inventory.managers.filter((manager) => manager.managerType !== 'virtualizer').length,
    organizers: value.organizers + organizerValues(inventory, capabilities).length,
  }), { layers: 0, managers: 0, organizers: 0 }), [inventories, capabilities]);

  return <section className="nodes-panel runtime-panel" aria-label="Computer software availability">
    <div className="panel-header"><div><p className="eyebrow">This computer</p><h3>Organizers make Managers, Layers, and container support available</h3></div><button type="button" onClick={() => void refresh()} disabled={busy}>{busy ? 'Refreshing…' : 'Refresh'}</button></div>
    {notice && <div className="panel-notice">{notice}</div>}
    <div className="runtime-summary"><span><strong>{totals.organizers}</strong> organizers</span><span><strong>{totals.managers}</strong> managers</span><span><strong>{totals.layers}</strong> layers</span></div>
    {inventories.map((inventory) => {
      const managers = inventory.managers.filter((manager) => manager.managerType !== 'virtualizer');
      const managerNames = new Map(inventory.managers.map((manager) => [manager.id, manager.name]));
      const layers = inventory.layers.filter(isProductLayer);
      return <section className="node-section" key={inventory.nodeId}>
        <div className="section-heading"><div><p className="eyebrow">Computer</p><h4>{inventory.nodeId}</h4></div><span className="node-pill">{new Date(inventory.observedAt).toLocaleTimeString()}</span></div>
        <div className="runtime-columns">
          <RuntimeList title="Organizers" values={organizerValues(inventory, capabilities)} empty="No Organizer is registered on this Computer." />
          <RuntimeList title="Managers" values={managers.map((manager) => `${manager.name} · ${manager.managerType}${manager.version ? ` · ${manager.version}` : ''}`)} empty="No software Managers were detected." />
          <RuntimeList title="Layers" values={layers.map((layer) => `${layer.name || layer.id} · ${layerSource(layer)}${layer.managerId ? ` · ${managerNames.get(layer.managerId) || 'managed locally'}` : ''}`)} empty="No package or image Layer is verified yet." />
        </div>
        <p className="runtime-note">Containers are created only when a Pocket needs them; live Loads are intentionally not listed in this availability view.</p>
      </section>;
    })}
    {inventories.length === 0 && !notice && <p className="empty-state">No Computer availability has been published yet.</p>}
  </section>;
}

function RuntimeList({ title, values, empty }: { title: string; values: string[]; empty: string }) {
  return <div className="runtime-list"><strong>{title}</strong>{values.length === 0 ? <span className="empty-state">{empty}</span> : values.slice(0, 50).map((value) => <span key={value}>{value}</span>)}</div>;
}
