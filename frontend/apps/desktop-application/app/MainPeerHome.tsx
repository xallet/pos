import { useEffect, useState } from 'react';
import type { XalletEntityRecoveryBundle, XalletProfileSetupInput } from '@xallet/runtime-core';
import { nativeApp } from './desktopBridge';
import {
  beginPasskeyRegistration,
  createEntity,
  createPasskey,
  DesktopActivity,
  DesktopCapability,
  DesktopComputer,
  EntitySecurity,
  exportRecoveryFile,
  getActivity,
  getCapabilities,
  getComputers,
  getEntity,
  getEntitySecurity,
  isNotConfigured,
  passkeysSupported,
  finishPasskeyRegistration,
} from './xalletV1';

type HomeData = {
  setup: Awaited<ReturnType<typeof getEntity>>;
  security: EntitySecurity;
  computers: DesktopComputer[];
  capabilities: DesktopCapability[];
  activity: DesktopActivity[];
};

type Props = {
  onOpenBrowser: () => void;
  onOpenAdvanced: () => void;
};

const recoveryFileName = (entityId: string) => `xallet-entity-${entityId.slice(0, 8)}-recovery.json`;

function timeLabel(value?: string) {
  if (!value) return 'Just now';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

async function saveRecoveryFile(fileName: string, bundle: XalletEntityRecoveryBundle): Promise<string | null> {
  const native = nativeApp();
  if (native?.SaveEntityRecoveryFile) return native.SaveEntityRecoveryFile(fileName, bundle);

  const url = URL.createObjectURL(new Blob([JSON.stringify(bundle, null, 2)], { type: 'application/json' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = fileName;
  link.click();
  URL.revokeObjectURL(url);
  return 'Downloaded by the browser';
}

export function MainPeerHome({ onOpenBrowser, onOpenAdvanced }: Props) {
  const [data, setData] = useState<HomeData | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState<string | null>(null);
  const [message, setMessage] = useState('');
  const [form, setForm] = useState({ profile: '', passphrase: '', confirmation: '' });
  const [recoveryPassphrase, setRecoveryPassphrase] = useState('');

  async function refresh() {
    setLoading(true);
    try {
      const setup = await getEntity();
      const [security, computers, capabilities, activity] = await Promise.all([
        getEntitySecurity(), getComputers(), getCapabilities(), getActivity(),
      ]);
      setData({ setup, security, computers, capabilities, activity });
      setMessage('');
    } catch (error) {
      if (isNotConfigured(error)) {
        setData(null);
        setMessage('');
      } else {
        setMessage(error instanceof Error ? error.message : 'Could not reach the local Main peer.');
      }
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => { void refresh(); }, []);

  async function establishEntity(event: React.FormEvent) {
    event.preventDefault();
    if (!form.profile.trim()) return setMessage('Give this Profile a name.');
    if (form.passphrase.length < 12) return setMessage('Use an Entity passphrase with at least 12 characters.');
    if (form.passphrase !== form.confirmation) return setMessage('The Entity passphrases do not match.');
    setBusy('create');
    setMessage('');
    try {
      const input: XalletProfileSetupInput = {
        profile: { displayName: form.profile.trim() },
        identity: { kind: 'person', label: `${form.profile.trim()} owner` },
        security: { passphrase: form.passphrase },
      };
      const setup = await createEntity(input);
      if (setup.recoveryBundle) {
        const saved = await saveRecoveryFile(recoveryFileName(setup.entity.id), setup.recoveryBundle);
        setMessage(saved
          ? `Entity created. Your recovery file was saved to ${saved}. Keep it somewhere you control.`
          : 'Entity created. Save its recovery file from Security before closing Xallet.');
      }
      setForm({ profile: '', passphrase: '', confirmation: '' });
      await refresh();
    } catch (error) {
      setMessage(error instanceof Error ? error.message : 'Could not create this Entity.');
    } finally {
      setBusy(null);
    }
  }

  async function enrollPasskey() {
    if (!data) return;
    if (!passkeysSupported()) {
      setMessage('This desktop webview cannot create a passkey. Use a supported browser connected to this Xallet to enroll one.');
      return;
    }
    setBusy('passkey');
    setMessage('');
    try {
      const ceremony = await beginPasskeyRegistration(data.setup.identity.id);
      const response = await createPasskey(ceremony.publicKey);
      await finishPasskeyRegistration(ceremony.ceremonyId, 'This computer', response);
      await refresh();
      setMessage('Passkey added to the owner Identity.');
    } catch (error) {
      setMessage(error instanceof Error ? error.message : 'The passkey could not be added on this device.');
    } finally {
      setBusy(null);
    }
  }

  async function exportRecovery(event: React.FormEvent) {
    event.preventDefault();
    if (!data || !recoveryPassphrase) return setMessage('Enter the Entity passphrase to create another recovery file.');
    setBusy('recovery');
    setMessage('');
    try {
      const recovery = await exportRecoveryFile(recoveryPassphrase);
      const saved = await saveRecoveryFile(recovery.fileName || recoveryFileName(data.setup.entity.id), recovery.bundle);
      setRecoveryPassphrase('');
      setMessage(saved ? `Recovery file saved to ${saved}.` : 'Recovery file export was cancelled.');
    } catch (error) {
      setMessage(error instanceof Error ? error.message : 'Could not create the recovery file.');
    } finally {
      setBusy(null);
    }
  }

  if (loading && !data) return <section className="home-loading">Connecting to this computer’s Main peer…</section>;

  if (!data) {
    return (
      <section className="onboarding" aria-label="Create an Entity">
        <div className="onboarding-intro">
          <p className="eyebrow">Start here</p>
          <h3>Create your Entity</h3>
          <p>An Entity is the private digital life that Xallet monitors and helps you manage. This Mac becomes its first Main peer; the desktop app is the control client.</p>
        </div>
        <form className="entity-form" onSubmit={establishEntity}>
          <label>Profile name<input value={form.profile} placeholder="e.g. Ada" onChange={(event) => setForm({ ...form, profile: event.target.value })} autoFocus /></label>
          <label>Entity passphrase<input value={form.passphrase} type="password" placeholder="At least 12 characters" onChange={(event) => setForm({ ...form, passphrase: event.target.value })} /></label>
          <label>Confirm passphrase<input value={form.confirmation} type="password" onChange={(event) => setForm({ ...form, confirmation: event.target.value })} /></label>
          <p className="form-note">This passphrase encrypts a portable recovery file. Xallet never stores it.</p>
          <button className="primary" type="submit" disabled={busy === 'create'}>{busy === 'create' ? 'Creating…' : 'Create Entity'}</button>
          {message && <p className="home-message">{message}</p>}
        </form>
      </section>
    );
  }

  const computer = data.computers[0];
  const readyCapabilities = data.capabilities.filter((item) => item.status === 'ready').length;
  const needsSetup = data.capabilities.filter((item) => item.status !== 'ready');

  return (
    <section className="main-peer-home" aria-label="Main peer home">
      <header className="home-header">
        <div>
          <p className="eyebrow">{data.setup.profile.displayName}'s Profile</p>
          <h3>This computer is ready to look after your digital life.</h3>
          <p>{computer?.health.status === 'healthy' ? 'The local Main peer is healthy.' : 'Xallet is checking this computer’s local runtime.'} Add a browser, account, or Pocket when you are ready.</p>
        </div>
        <button type="button" onClick={() => void refresh()} disabled={loading || busy !== null}>{loading ? 'Refreshing…' : 'Refresh'}</button>
      </header>

      {message && <p className="home-message">{message}</p>}

      <div className="home-grid">
        <article className="home-card computer-card">
          <p className="card-label">This computer</p>
          <h4>{computer?.platform || 'Local computer'}</h4>
          <p>{computer?.health.status === 'healthy' ? 'Main peer healthy' : computer?.health.status || 'Checking health'}</p>
          <dl>
            <div><dt>Managers</dt><dd>{computer?.managerCount ?? 0}</dd></div>
            <div><dt>Layers</dt><dd>{computer?.layerCount ?? 0}</dd></div>
            <div><dt>Browser contexts</dt><dd>{computer?.availableBrowserContextCount ?? 0}</dd></div>
          </dl>
        </article>

        <article className="home-card security-card">
          <p className="card-label">Identity & recovery</p>
          <h4>{data.setup.identity.label}</h4>
          <p>{data.security.identity.passkeyCount > 0 ? `${data.security.identity.passkeyCount} passkey${data.security.identity.passkeyCount === 1 ? '' : 's'} protecting this Identity.` : 'Add a passkey to protect this Identity.'}</p>
          <button type="button" className="subtle" onClick={() => void enrollPasskey()} disabled={busy === 'passkey' || data.security.identity.passkeyCount > 0}>
            {busy === 'passkey' ? 'Adding passkey…' : data.security.identity.passkeyCount > 0 ? 'Passkey protected' : 'Add passkey'}
          </button>
          <form className="recovery-export" onSubmit={exportRecovery}>
            <label>Save another recovery file<input type="password" value={recoveryPassphrase} placeholder="Entity passphrase" onChange={(event) => setRecoveryPassphrase(event.target.value)} /></label>
            <button type="submit" className="subtle" disabled={busy === 'recovery'}>{busy === 'recovery' ? 'Saving…' : 'Save file'}</button>
          </form>
        </article>

        <article className="home-card">
          <p className="card-label">Available here</p>
          <h4>{readyCapabilities} ready capabilities</h4>
          <p>{needsSetup.length ? `${needsSetup.length} need setup or are unavailable on this computer.` : 'Everything Xallet found is ready to use.'}</p>
          <button type="button" className="subtle" onClick={onOpenAdvanced}>See runtime details</button>
        </article>
      </div>

      <section className="home-section">
        <div className="section-heading"><div><p className="card-label">Next steps</p><h4>Connect what matters</h4></div></div>
        <div className="next-steps">
          <button type="button" onClick={onOpenBrowser}><strong>Connect a browser</strong><span>Let the browser Layer bring browser context into your Entity.</span></button>
          <button type="button" onClick={onOpenAdvanced}><strong>Explore capabilities</strong><span>See the Managers, Layers, virtualizers, storage, display, and networking this computer can provide.</span></button>
        </div>
      </section>

      <section className="home-section">
        <div className="section-heading"><div><p className="card-label">Recent activity</p><h4>What Xallet has observed</h4></div></div>
        <div className="activity-list">
          {data.activity.slice(0, 6).map((item) => <article key={item.id}><div><strong>{item.title}</strong><p>{item.summary}</p></div><time>{timeLabel(item.occurredAt)}</time></article>)}
          {!data.activity.length && <p className="empty-copy">No activity yet. Xallet will record safe, useful events here as you connect and run things.</p>}
        </div>
      </section>
    </section>
  );
}
