import { FormEvent, useEffect, useState } from 'react';
import type {
  XalletAccountBinding, XalletAccountLink, XalletAuditEntry, XalletDelivery, XalletEntity, XalletGrant,
  XalletNodeEndpoint, XalletNodeRecord, XalletQuarantinedEvent, XalletRoute,
	XalletReplicationPeerState, XalletServiceHealthView,
} from '@xallet/runtime-core';

const base = 'http://localhost:8090';

async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(base + path, { ...init, headers: { 'Content-Type': 'application/json', ...init?.headers } });
  if (!response.ok) throw new Error((await response.text()).trim() || `Request failed (${response.status})`);
  return response.json() as Promise<T>;
}

export function RoutingConsole({ nodes }: { nodes: XalletNodeRecord[] }) {
  const [entity, setEntity] = useState<XalletEntity | null>(null);
  const [accounts, setAccounts] = useState<XalletAccountLink[]>([]);
  const [bindings, setBindings] = useState<XalletAccountBinding[]>([]);
  const [grants, setGrants] = useState<XalletGrant[]>([]);
  const [routes, setRoutes] = useState<XalletRoute[]>([]);
  const [deliveries, setDeliveries] = useState<XalletDelivery[]>([]);
  const [quarantine, setQuarantine] = useState<XalletQuarantinedEvent[]>([]);
  const [audit, setAudit] = useState<XalletAuditEntry[]>([]);
  const [endpoints, setEndpoints] = useState<XalletNodeEndpoint[]>([]);
  const [replicationPeers, setReplicationPeers] = useState<XalletReplicationPeerState[]>([]);
  const [applicationIds, setApplicationIds] = useState<string[]>([]);
  const [services, setServices] = useState<XalletServiceHealthView[]>([]);
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  const [entityForm, setEntityForm] = useState({ id: 'entity-local', displayName: 'My Xallet', coordinatorNodeId: '' });
  const [accountForm, setAccountForm] = useState({ adapterId: '', provider: '', providerAccountId: '', label: '' });
  const [grantForm, setGrantForm] = useState({ name: '', accountLinkId: '', eventTypes: 'message', allowedFields: 'provider,eventType,text,senderId,channelId', approval: 'every-time' });
  const [routeForm, setRouteForm] = useState({ name: '', accountLinkId: '', eventType: 'message', grantId: '', targetCapability: '', targetPlacement: '', preferredNodeId: '' });
  const [endpointForm, setEndpointForm] = useState({ nodeId: '', capability: '', url: '' });
  const [bindingForm, setBindingForm] = useState({ accountLinkId: '', nodeId: '', adapterId: '', providerAccountId: '', sessionRef: '', capabilities: 'whatsapp.receive,whatsapp.send', status: 'online', priority: 0 });

  async function refresh() {
    setBusy(true); setNotice('');
    try {
      const [entityResult, accountResult, grantResult, routeResult, deliveryResult, quarantineResult, auditResult, peerResult] = await Promise.all([
        api<XalletEntity>('/api/entity').catch(() => null),
        api<{ accountLinks: XalletAccountLink[] }>('/api/account-links'),
        api<{ grants: XalletGrant[] }>('/api/grants'),
        api<{ routes: XalletRoute[] }>('/api/routes'),
        api<{ deliveries: XalletDelivery[] }>('/api/deliveries'),
        api<{ events: XalletQuarantinedEvent[] }>('/api/quarantine'),
        api<{ entries: XalletAuditEntry[] }>('/api/audit'),
		api<{ peers: XalletReplicationPeerState[] }>('/api/replication/peers'),
      ]);
      setEntity(entityResult); setAccounts(accountResult.accountLinks); setGrants(grantResult.grants);
	  if (entityResult) setEntityForm({ id: entityResult.id, displayName: entityResult.displayName, coordinatorNodeId: entityResult.coordinatorNodeId || '' });
	  const bindingResults = await Promise.all(accountResult.accountLinks.map((account) => api<{ bindings: XalletAccountBinding[] }>(`/api/account-links/${account.id}/bindings`)));
	  setBindings(bindingResults.flatMap((value) => value.bindings));
      setRoutes(routeResult.routes); setDeliveries(deliveryResult.deliveries);
      setQuarantine(quarantineResult.events); setAudit(auditResult.entries);
	  setReplicationPeers(peerResult.peers);
	  const appResult = await api<{ applications: { id: string }[] }>('/api/applications').catch(() => ({ applications: [] }));
	  setApplicationIds(appResult.applications.map((value) => value.id));
	  if (appResult.applications.length > 0) {
	    const serviceResults = await Promise.all(appResult.applications.map((app) => api<{ services: XalletServiceHealthView[] }>(`/api/applications/${app.id}/services`).catch(() => null)));
	    setServices(serviceResults.flatMap((value) => (value ? value.services : [])));
	  } else { setServices([]); }
	  if (endpointForm.nodeId) setEndpoints((await api<{ endpoints: XalletNodeEndpoint[] }>(`/api/nodes/${endpointForm.nodeId}/endpoints`)).endpoints);
    } catch (error) { setNotice(message(error)); } finally { setBusy(false); }
  }

  useEffect(() => { refresh(); }, []);
  useEffect(() => { if (!endpointForm.nodeId && nodes[0]) setEndpointForm((value) => ({ ...value, nodeId: nodes[0].nodeId })); }, [nodes]);
  useEffect(() => { if (!endpointForm.nodeId) return; api<{ endpoints: XalletNodeEndpoint[] }>(`/api/nodes/${endpointForm.nodeId}/endpoints`).then((value) => setEndpoints(value.endpoints)).catch(() => setEndpoints([])); }, [endpointForm.nodeId]);

  async function submit(event: FormEvent, action: () => Promise<unknown>) {
    event.preventDefault(); setBusy(true); setNotice('');
    try { await action(); await refresh(); } catch (error) { setNotice(message(error)); setBusy(false); }
  }

  async function deliveryAction(id: string, action: 'approve' | 'reject' | 'retry') {
    setBusy(true); try { await api(`/api/deliveries/${id}/${action}`, { method: 'POST' }); await refresh(); } catch (error) { setNotice(message(error)); setBusy(false); }
  }

  async function linkQuarantined(value: XalletQuarantinedEvent) {
    setBusy(true); try {
      await api(`/api/quarantine/${value.event.id}/link`, { method: 'POST', body: JSON.stringify({ adapterId: value.event.adapterId, provider: value.event.provider, providerAccountId: value.event.providerAccountId, label: value.event.providerAccountId || value.event.provider, status: 'active' }) });
      await refresh();
    } catch (error) { setNotice(message(error)); setBusy(false); }
  }

  async function mutate(path: string, body: unknown) {
    setBusy(true); setNotice('');
    try { await api(path, { method: 'PATCH', body: JSON.stringify(body) }); await refresh(); }
    catch (error) { setNotice(message(error)); setBusy(false); }
  }

  return <section className="routing-console" aria-label="Entity routing console">
    <div className="panel-header"><div><p className="eyebrow">Entity router</p><h3>Accounts, grants, routes, and deliveries</h3></div><button type="button" onClick={refresh} disabled={busy}>Refresh</button></div>
    {notice && <div className="panel-notice">{notice}</div>}

    <div className="routing-grid">
      <form className="node-section routing-form" onSubmit={(event) => submit(event, () => api('/api/entity', { method: 'PUT', body: JSON.stringify(entityForm) }))}>
        <p className="eyebrow">Authority</p><h4>{entity?.displayName || 'Set up this host'}</h4>
        <input placeholder="Entity ID" value={entityForm.id} disabled={!!entity} onChange={(event) => setEntityForm({ ...entityForm, id: event.target.value })} />
        <input placeholder="Display name" value={entityForm.displayName} onChange={(event) => setEntityForm({ ...entityForm, displayName: event.target.value })} />
		<select value={entityForm.coordinatorNodeId} onChange={(event) => setEntityForm({ ...entityForm, coordinatorNodeId: event.target.value })}><option value="">This host only / compatibility mode</option>{nodes.filter((node) => node.roles?.includes('host') || node.role === 'host').map((node) => <option key={node.nodeId} value={node.nodeId}>{node.nodeId} coordinates deliveries</option>)}</select>
        <button disabled={busy}>Save entity</button>
      </form>
	  <form className="node-section routing-form" onSubmit={(event) => submit(event, () => api(`/api/account-links/${bindingForm.accountLinkId}/bindings`, { method: 'POST', body: JSON.stringify({ nodeId: bindingForm.nodeId, adapterId: bindingForm.adapterId, providerAccountId: bindingForm.providerAccountId, sessionRef: bindingForm.sessionRef, capabilities: csv(bindingForm.capabilities), status: bindingForm.status, priority: bindingForm.priority }) }))}>
		<p className="eyebrow">Runtime session</p><h4>Add account binding</h4>
		<select value={bindingForm.accountLinkId} onChange={(event) => setBindingForm({ ...bindingForm, accountLinkId: event.target.value })}><option value="">Select logical account</option>{accounts.map((account) => <option key={account.id} value={account.id}>{account.label || account.providerAccountId}</option>)}</select>
		<select value={bindingForm.nodeId} onChange={(event) => setBindingForm({ ...bindingForm, nodeId: event.target.value })}><option value="">Select host node</option>{nodes.map((node) => <option key={node.nodeId} value={node.nodeId}>{node.nodeId} · {(node.roles || [node.role]).join('+')}</option>)}</select>
		<input placeholder="Adapter ID on this node" value={bindingForm.adapterId} onChange={(event) => setBindingForm({ ...bindingForm, adapterId: event.target.value })} />
		<input placeholder="Account ID as this adapter sees it" value={bindingForm.providerAccountId} onChange={(event) => setBindingForm({ ...bindingForm, providerAccountId: event.target.value })} />
		<input placeholder="Session reference (not a secret)" value={bindingForm.sessionRef} onChange={(event) => setBindingForm({ ...bindingForm, sessionRef: event.target.value })} />
		<input placeholder="Capabilities" value={bindingForm.capabilities} onChange={(event) => setBindingForm({ ...bindingForm, capabilities: event.target.value })} />
		<input type="number" placeholder="Priority" value={bindingForm.priority} onChange={(event) => setBindingForm({ ...bindingForm, priority: Number(event.target.value) })} />
		<button disabled={busy}>Add binding</button>
	  </form>
      <form className="node-section routing-form" onSubmit={(event) => submit(event, () => api('/api/account-links', { method: 'POST', body: JSON.stringify({ ...accountForm, status: 'active' }) }))}>
        <p className="eyebrow">Provider account</p><h4>Link account</h4>
        <input placeholder="Adapter ID" value={accountForm.adapterId} onChange={(event) => setAccountForm({ ...accountForm, adapterId: event.target.value })} />
        <input placeholder="Provider" value={accountForm.provider} onChange={(event) => setAccountForm({ ...accountForm, provider: event.target.value })} />
        <input placeholder="Provider account ID" value={accountForm.providerAccountId} onChange={(event) => setAccountForm({ ...accountForm, providerAccountId: event.target.value })} />
        <input placeholder="Label" value={accountForm.label} onChange={(event) => setAccountForm({ ...accountForm, label: event.target.value })} />
        <button disabled={busy || !entity}>Link account</button>
      </form>
      <form className="node-section routing-form" onSubmit={(event) => submit(event, () => api('/api/grants', { method: 'POST', body: JSON.stringify({ ...grantForm, eventTypes: csv(grantForm.eventTypes), allowedFields: csv(grantForm.allowedFields), enabled: true }) }))}>
        <p className="eyebrow">Least privilege</p><h4>Create grant</h4>
        <input placeholder="Grant name" value={grantForm.name} onChange={(event) => setGrantForm({ ...grantForm, name: event.target.value })} />
        <select value={grantForm.accountLinkId} onChange={(event) => setGrantForm({ ...grantForm, accountLinkId: event.target.value })}><option value="">Select account</option>{accounts.filter((value) => value.status === 'active').map((value) => <option key={value.id} value={value.id}>{value.label || value.providerAccountId}</option>)}</select>
        <input placeholder="Event types, comma separated" value={grantForm.eventTypes} onChange={(event) => setGrantForm({ ...grantForm, eventTypes: event.target.value })} />
        <input placeholder="Allowed fields, comma separated" value={grantForm.allowedFields} onChange={(event) => setGrantForm({ ...grantForm, allowedFields: event.target.value })} />
        <select value={grantForm.approval} onChange={(event) => setGrantForm({ ...grantForm, approval: event.target.value })}><option value="every-time">Approve every time</option><option value="automatic">Automatic</option></select>
        <button disabled={busy}>Create grant</button>
      </form>
      <form className="node-section routing-form" onSubmit={(event) => submit(event, () => api('/api/routes', { method: 'POST', body: JSON.stringify({ ...routeForm, enabled: true }) }))}>
        <p className="eyebrow">Routing rule</p><h4>Create route</h4>
        <input placeholder="Route name" value={routeForm.name} onChange={(event) => setRouteForm({ ...routeForm, name: event.target.value })} />
        <select value={routeForm.grantId} onChange={(event) => { const grant = grants.find((value) => value.id === event.target.value); setRouteForm({ ...routeForm, grantId: event.target.value, accountLinkId: grant?.accountLinkId || '' }); }}><option value="">Select grant</option>{grants.filter((value) => value.enabled).map((value) => <option key={value.id} value={value.id}>{value.name}</option>)}</select>
        <input placeholder="Event type (blank = any)" value={routeForm.eventType} onChange={(event) => setRouteForm({ ...routeForm, eventType: event.target.value })} />
        <input placeholder="Target capability" value={routeForm.targetCapability} onChange={(event) => setRouteForm({ ...routeForm, targetCapability: event.target.value })} />
        <select value={routeForm.targetPlacement} onChange={(event) => setRouteForm({ ...routeForm, targetPlacement: event.target.value })}><option value="">Any placement</option><option value="device">Device</option><option value="remote">Remote</option></select>
        <select value={routeForm.preferredNodeId} onChange={(event) => setRouteForm({ ...routeForm, preferredNodeId: event.target.value })}><option value="">Any eligible node</option>{nodes.map((value) => <option key={value.nodeId} value={value.nodeId}>{value.nodeId}</option>)}</select>
        <button disabled={busy}>Create route</button>
      </form>
      <form className="node-section routing-form" onSubmit={(event) => submit(event, () => api(`/api/nodes/${endpointForm.nodeId}/endpoints`, { method: 'POST', body: JSON.stringify({ capability: endpointForm.capability, url: endpointForm.url, enabled: true }) }))}>
        <p className="eyebrow">Capability transport</p><h4>Register endpoint</h4>
        <select value={endpointForm.nodeId} onChange={(event) => setEndpointForm({ ...endpointForm, nodeId: event.target.value })}><option value="">Select paired node</option>{nodes.map((value) => <option key={value.nodeId} value={value.nodeId}>{value.nodeId}</option>)}</select>
        <input placeholder="Capability" value={endpointForm.capability} onChange={(event) => setEndpointForm({ ...endpointForm, capability: event.target.value })} />
        <input placeholder="https://node.example/action" value={endpointForm.url} onChange={(event) => setEndpointForm({ ...endpointForm, url: event.target.value })} />
        <button disabled={busy}>Register endpoint</button>
      </form>
    </div>

    <ConfigList title="Linked accounts" values={accounts.map((value) => ({ id: value.id, title: value.label || value.providerAccountId, detail: `${value.provider} · ${value.status}`, enabled: value.status === 'active', toggle: () => mutate(`/api/account-links/${value.id}`, { adapterId: value.adapterId, provider: value.provider, providerAccountId: value.providerAccountId, label: value.label, metadata: value.metadata, status: value.status === 'active' ? 'disabled' : 'active' }) }))} busy={busy} />
    <ConfigList title="Account bindings" values={bindings.map((value) => ({ id: value.id, title: `${value.nodeId} · ${value.sessionRef || value.id}`, detail: `${value.adapterId} · ${value.providerAccountId} · ${value.capabilities.join(', ')} · priority ${value.priority}`, enabled: value.status !== 'disabled', toggle: () => mutate(`/api/account-links/${value.accountLinkId}/bindings/${value.id}`, { nodeId: value.nodeId, adapterId: value.adapterId, providerAccountId: value.providerAccountId, sessionRef: value.sessionRef, capabilities: value.capabilities, status: value.status === 'disabled' ? 'online' : 'disabled', priority: value.priority, metadata: value.metadata }) }))} busy={busy} />
    <ConfigList title="Grants" values={grants.map((value) => ({ id: value.id, title: value.name, detail: `${value.approval} · ${value.allowedFields.join(', ')}`, enabled: value.enabled, toggle: () => mutate(`/api/grants/${value.id}`, { name: value.name, accountLinkId: value.accountLinkId, eventTypes: value.eventTypes, allowedFields: value.allowedFields, approval: value.approval, enabled: !value.enabled }) }))} busy={busy} />
    <ConfigList title="Routes" values={routes.map((value) => ({ id: value.id, title: value.name, detail: `${value.eventType || '*'} → ${value.targetCapability}`, enabled: value.enabled, toggle: () => mutate(`/api/routes/${value.id}`, { name: value.name, accountLinkId: value.accountLinkId, eventType: value.eventType, grantId: value.grantId, targetCapability: value.targetCapability, targetPlacement: value.targetPlacement, preferredNodeId: value.preferredNodeId, enabled: !value.enabled }) }))} busy={busy} />
    <ConfigList title="Node endpoints" values={endpoints.map((value) => ({ id: value.id, title: value.capability, detail: `${value.url}${value.lastError ? ` · ${value.lastError}` : ''}`, enabled: value.enabled, toggle: () => mutate(`/api/nodes/${value.nodeId}/endpoints/${value.id}`, { capability: value.capability, url: value.url, enabled: !value.enabled }) }))} busy={busy} />
	<section className="node-section"><div className="section-heading"><p className="eyebrow">Applications</p><h4>{applicationIds.length} managed services</h4></div><div className="routing-list">{services.length === 0 && <p className="empty-state">No applications defined.</p>}{applicationIds.map((applicationId) => { const group = services.filter((value) => value.applicationId === applicationId).sort((a, b) => a.order - b.order); return group.length ? <article key={applicationId}><div><strong>{applicationId}</strong>{group.map((service) => <span key={service.serviceId}>· {service.serviceId} <em className={`service-health-${service.status}`}>{service.status}</em> ({service.ready}/{service.desired}){service.dependsOn?.length ? ` after ${service.dependsOn.map((d) => d.serviceId).join(', ')}` : ''}</span>)}</div></article> : <article key={applicationId}><div><strong>{applicationId}</strong><span>· no instances reported</span></div></article>; })}</div></section>
	<section className="node-section"><div className="section-heading"><p className="eyebrow">Host replication</p><h4>{replicationPeers.length} sync peers</h4></div><div className="routing-list">{replicationPeers.length === 0 && <p className="empty-state">Register a sync.control endpoint on another host+sync node.</p>}{replicationPeers.map((peer) => <article key={peer.nodeId}><div><strong>{peer.nodeId}</strong><span>pull {peer.pullCursor} · push {peer.pushCursor} · {peer.lastError || (peer.lastSyncAt ? `synced ${new Date(peer.lastSyncAt).toLocaleString()}` : 'waiting')}</span></div></article>)}</div></section>

    <section className="node-section"><div className="section-heading"><p className="eyebrow">Needs attention</p><h4>{quarantine.filter((value) => !value.resolvedAt).length} quarantined events</h4></div><div className="routing-list">{quarantine.filter((value) => !value.resolvedAt).map((value) => <article key={value.event.id}><div><strong>{value.event.providerAccountId || 'Unknown account'}</strong><span>{value.event.adapterId} · {value.event.provider} · {value.reason}</span></div><button onClick={() => linkQuarantined(value)} disabled={busy || !entity}>Link and reprocess</button></article>)}</div></section>
    <section className="node-section"><div className="section-heading"><p className="eyebrow">Execution</p><h4>{deliveries.length} deliveries</h4></div><div className="routing-list">{deliveries.map((value) => <article key={value.id}><div><strong>{value.targetCapability}</strong><span>{value.status} · content {shortCID(value.contentId)} · attempts {value.attemptCount}{value.lastError ? ` · ${value.lastError}` : ''}</span></div><div className="panel-actions">{value.status === 'pending_approval' && <><button onClick={() => deliveryAction(value.id, 'approve')} disabled={busy}>Approve</button><button onClick={() => deliveryAction(value.id, 'reject')} disabled={busy}>Reject</button></>}{['failed', 'waiting_target', 'retry_wait'].includes(value.status) && <button onClick={() => deliveryAction(value.id, 'retry')} disabled={busy}>Retry</button>}</div></article>)}</div></section>
    <section className="node-section"><div className="section-heading"><p className="eyebrow">Audit</p><h4>Latest control actions</h4></div><div className="routing-list compact">{audit.slice(0, 30).map((value) => <article key={value.id}><div><strong>{value.kind}</strong><span>{value.resourceId || value.entityId} · {new Date(value.occurredAt).toLocaleString()}</span></div></article>)}</div></section>
  </section>;
}

function ConfigList({ title, values, busy }: { title: string; values: { id: string; title: string; detail: string; enabled: boolean; toggle: () => void }[]; busy: boolean }) {
  return <section className="node-section"><div className="section-heading"><p className="eyebrow">Configuration</p><h4>{title}</h4></div><div className="routing-list">{values.length === 0 && <p className="empty-state">None configured.</p>}{values.map((value) => <article key={value.id}><div><strong>{value.title}</strong><span>{value.detail} · {value.enabled ? 'enabled' : 'disabled'}</span></div><button type="button" onClick={value.toggle} disabled={busy}>{value.enabled ? 'Disable' : 'Enable'}</button></article>)}</div></section>;
}
function csv(value: string) { return value.split(',').map((part) => part.trim()).filter(Boolean); }
function message(value: unknown) { return value instanceof Error ? value.message : 'Routing request failed.'; }
function shortCID(value?: string) { return value ? `${value.slice(0, 12)}…${value.slice(-6)}` : 'legacy'; }
