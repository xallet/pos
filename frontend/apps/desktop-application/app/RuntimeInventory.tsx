import { useEffect, useMemo, useState } from 'react';
import { callNative, type DesktopRuntimeInventory } from './desktopBridge';

export function RuntimeInventory() {
  const [inventories, setInventories] = useState<DesktopRuntimeInventory[]>([]);
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);

  async function refresh() {
    setBusy(true); setNotice('');
    try { setInventories(await callNative<DesktopRuntimeInventory[]>('GetRuntimeInventories')); }
    catch (error) { setNotice(error instanceof Error ? error.message : 'Could not load host inventory.'); }
    finally { setBusy(false); }
  }

  useEffect(() => { refresh(); const timer = window.setInterval(refresh, 10000); return () => window.clearInterval(timer); }, []);
  const totals = useMemo(() => inventories.reduce((value, inventory) => ({
    layers: value.layers + inventory.layers.length + inventory.objects.filter((object) => object.kind === 'layer').length,
    managers: value.managers + inventory.managers.length,
    packages: value.packages + inventory.packages.length,
    relations: value.relations + inventory.relations.length,
  }), { layers: 0, managers: 0, packages: 0, relations: 0 }), [inventories]);

  return <section className="nodes-panel runtime-panel" aria-label="Runtime inventory">
    <div className="panel-header"><div><p className="eyebrow">Host runtime</p><h3>Processes, managers, and execution layers</h3></div><button type="button" onClick={refresh} disabled={busy}>{busy ? 'Refreshing…' : 'Refresh'}</button></div>
    {notice && <div className="panel-notice">{notice}</div>}
    <div className="runtime-summary"><span><strong>{totals.layers}</strong> layers</span><span><strong>{totals.managers}</strong> managers</span><span><strong>{totals.packages}</strong> packages</span><span><strong>{totals.relations}</strong> relations</span></div>
    {inventories.map((inventory) => <section className="node-section" key={inventory.nodeId}>
      <div className="section-heading"><div><p className="eyebrow">Node</p><h4>{inventory.nodeId}</h4></div><span className="node-pill">{new Date(inventory.observedAt).toLocaleTimeString()}</span></div>
      <div className="runtime-columns">
        <RuntimeList title="Managers" values={inventory.managers.map((manager) => `${manager.name} · ${manager.managerType}${manager.version ? ` · ${manager.version}` : ''}`)} empty="No package or runtime managers detected." />
        <RuntimeList title="Layers / processes" values={[...inventory.layers.map((layer) => `${layer.name || layer.id} · ${layer.kind}${layer.managerId ? ` · ${layer.managerId}` : ''}`), ...inventory.objects.filter((object) => object.kind === 'layer').map((object) => `${object.name || object.id} · pid ${object.pid ?? '?'} · ${object.status || 'unknown'}${object.managerId ? ` · ${object.managerId}` : ''}`)]} empty="No execution layers reported." />
        <RuntimeList title="Packages" values={inventory.packages.map((pkg) => `${pkg.name} ${pkg.version || ''} · ${pkg.managerId}`)} empty="No installed packages reported." />
      </div>
      <div className="runtime-relations"><strong>Relations</strong>{inventory.relations.length === 0 ? <span>No relationships reported.</span> : inventory.relations.slice(0, 20).map((relation) => <span key={`${relation.from}-${relation.to}-${relation.kind}`}><code>{relation.from}</code> {relation.kind} <code>{relation.to}</code></span>)}</div>
    </section>)}
    {inventories.length === 0 && !notice && <p className="empty-state">No host inventory has been published yet.</p>}
  </section>;
}

function RuntimeList({ title, values, empty }: { title: string; values: string[]; empty: string }) {
  return <div className="runtime-list"><strong>{title}</strong>{values.length === 0 ? <span className="empty-state">{empty}</span> : values.slice(0, 50).map((value) => <span key={value}>{value}</span>)}</div>;
}
