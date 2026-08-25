import { useEffect, useState } from 'react';
import type { XalletEntityRecoveryDescriptor, XalletProfileSetupInput } from '@xallet/runtime-core';
import { nativeApp } from './desktopBridge';
import {
  beginPasskeyRegistration,
  createEntity,
  createPasskey,
  DesktopActivity,
  DesktopComputer,
  DesktopComputerDetail,
  EntitySecurity,
  exportRecoveryKit,
  getActivity,
  getCapabilities,
  getComputer,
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
  computer?: DesktopComputerDetail;
  activity: DesktopActivity[];
};

type Props = {
  onOpenBrowser: () => void;
};

const recoveryKitFileName = (entityId: string) => `xallet-entity-${entityId.slice(0, 8)}-recovery-kit.json`;

function timeLabel(value?: string) {
  if (!value) return 'Just now';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function packageLabel(value: { id: string; name: string }) {
  return value.name || value.id;
}

function roleLabel(roles: string[]) {
  return roles.length ? roles.join(' · ') : 'package';
}

async function saveRecoveryKit(fileName: string, descriptor: XalletEntityRecoveryDescriptor): Promise<string | null> {
  const native = nativeApp();
  if (native?.SaveEntityRecoveryFile) return native.SaveEntityRecoveryFile(fileName, descriptor);

  const url = URL.createObjectURL(new Blob([JSON.stringify(descriptor, null, 2)], { type: 'application/json' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = fileName;
  link.click();
  URL.revokeObjectURL(url);
  return 'Downloaded by the browser';
}

export function MainPeerHome({ onOpenBrowser }: Props) {
  const [data, setData] = useState<HomeData | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState<string | null>(null);
  const [message, setMessage] = useState('');
  const [form, setForm] = useState({ recoveryPhrase: '', recoveryPassphrase: '' });
  const [restoreMode, setRestoreMode] = useState(false);
  const [seedBackup, setSeedBackup] = useState<{ phrase: string; descriptor: XalletEntityRecoveryDescriptor } | null>(null);
  const [backupConfirmed, setBackupConfirmed] = useState(false);

  async function refresh() {
    setLoading(true);
    try {
      const setup = await getEntity();
      const [security, computers, activity] = await Promise.all([
        getEntitySecurity(), getComputers(), getActivity(),
      ]);
      const computer = computers[0] ? await getComputer(computers[0].nodeId) : undefined;
      setData({ setup, security, computers, computer, activity });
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
    if (restoreMode && !form.recoveryPhrase.trim()) return setMessage('Enter your 24-word Xallet recovery phrase.');
    setBusy('create');
    setMessage('');
    try {
      const input: XalletProfileSetupInput = {
        profile: { displayName: '' },
        identity: { kind: 'person', label: 'Owner' },
        security: restoreMode ? { recoveryPhrase: form.recoveryPhrase, recoveryPassphrase: form.recoveryPassphrase || undefined } : undefined,
      };
      const setup = await createEntity(input);
      if (setup.recoverySeed && setup.recoveryDescriptor) {
        setSeedBackup({ phrase: setup.recoverySeed.phrase, descriptor: setup.recoveryDescriptor });
        setBackupConfirmed(false);
        setMessage('Write down your recovery phrase before continuing. Xallet cannot show it again.');
      } else {
        setMessage('Entity restored from your recovery phrase.');
      }
      setForm({ recoveryPhrase: '', recoveryPassphrase: '' });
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

  async function saveExportedRecoveryKit() {
    if (!data) return;
    setBusy('recovery');
    setMessage('');
    try {
      const recovery = await exportRecoveryKit();
      const saved = await saveRecoveryKit(recovery.fileName || recoveryKitFileName(data.setup.entity.id), recovery.descriptor);
      setMessage(saved ? `Recovery kit saved to ${saved}. It identifies your Entity but does not contain your recovery phrase.` : 'Recovery-kit export was cancelled.');
    } catch (error) {
      setMessage(error instanceof Error ? error.message : 'Could not create the recovery file.');
    } finally {
      setBusy(null);
    }
  }

  async function saveInitialRecoveryKit() {
    if (!seedBackup) return;
    setBusy('recovery-kit');
    setMessage('');
    try {
      const saved = await saveRecoveryKit(recoveryKitFileName(seedBackup.descriptor.entityId), seedBackup.descriptor);
      setMessage(saved ? `Recovery kit saved to ${saved}. It identifies your Entity but does not contain your recovery phrase.` : 'Recovery-kit export was cancelled.');
    } catch (error) {
      setMessage(error instanceof Error ? error.message : 'Could not save the recovery kit.');
    } finally {
      setBusy(null);
    }
  }

  if (loading && !data) return <section className="home-loading">Connecting to this computer’s Main peer…</section>;

  if (seedBackup) {
    const words = seedBackup.phrase.split(' ');
    return (
      <section className="onboarding recovery-seed" aria-label="Back up your recovery phrase">
        <div className="onboarding-intro">
          <p className="eyebrow">Back up your Entity</p>
          <h3>Write down this recovery phrase.</h3>
          <p>It is the root of your Entity. Anyone with these words can restore it; Xallet will not show them again.</p>
        </div>
        <ol className="seed-words">{words.map((word, index) => <li key={`${index}-${word}`}><span>{index + 1}</span>{word}</li>)}</ol>
        <p className="form-note">Fingerprint: {seedBackup.descriptor.fingerprint}. Keep the phrase offline. Do not put it in chat, email, or a cloud note.</p>
        <label className="backup-confirm"><input type="checkbox" checked={backupConfirmed} onChange={(event) => setBackupConfirmed(event.target.checked)} /> I have written down the 24 words and can keep them safe.</label>
        <div className="seed-actions">
          <button type="button" className="subtle" onClick={() => void saveInitialRecoveryKit()} disabled={busy === 'recovery-kit'}>{busy === 'recovery-kit' ? 'Opening save dialog…' : 'Save recovery kit'}</button>
          <button type="button" className="primary" disabled={!backupConfirmed} onClick={() => { setSeedBackup(null); setMessage('Your Entity is ready. Add a passkey to the owner Identity next.'); }}>Continue</button>
        </div>
        {message && <p className="home-message">{message}</p>}
      </section>
    );
  }

  if (!data) {
    return (
      <section className="onboarding" aria-label="Create an Entity">
        <div className="onboarding-intro">
          <p className="eyebrow">Start here</p>
          <h3>{restoreMode ? 'Restore your Entity' : 'Create your Entity'}</h3>
          <p>An Entity is the private digital life that Xallet monitors and helps you manage. This Mac becomes its first Main peer; the desktop app is the control client.</p>
        </div>
        <form className="entity-form" onSubmit={establishEntity}>
          {restoreMode && <><label>24-word recovery phrase<textarea value={form.recoveryPhrase} placeholder="word word word …" onChange={(event) => setForm({ ...form, recoveryPhrase: event.target.value })} autoFocus /></label><label>Optional recovery passphrase<input value={form.recoveryPassphrase} type="password" onChange={(event) => setForm({ ...form, recoveryPassphrase: event.target.value })} /></label></>}
          <p className="form-note">{restoreMode ? 'Use the phrase that created this Xallet. A passphrase, if used, is never stored or recoverable.' : 'Xallet generates a 24-word recovery phrase next. It is the root of your ownership. You can name your Profile later.'}</p>
          <button className="primary" type="submit" disabled={busy === 'create'}>{busy === 'create' ? 'Setting up…' : restoreMode ? 'Restore Entity' : 'Create Entity'}</button>
          <button className="text-button" type="button" onClick={() => { setRestoreMode(!restoreMode); setMessage(''); }}>{restoreMode ? 'Create a new Entity instead' : 'I already have a recovery phrase'}</button>
          {message && <p className="home-message">{message}</p>}
        </form>
      </section>
    );
  }

  const computer = data.computer ?? data.computers[0];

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
            <div><dt>Packages</dt><dd>{computer?.packageCount ?? 0}</dd></div>
            <div><dt>Builders</dt><dd>{computer?.builderPackageCount ?? 0}</dd></div>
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
          <p className="form-note">{data.security.entity.seedConfigured ? `Recovery phrase backed by ${data.security.entity.seedFormat}. Fingerprint: ${data.security.entity.entityFingerprint}.` : 'This legacy Entity still uses its existing recovery material.'}</p>
          <button type="button" className="subtle" onClick={() => void saveExportedRecoveryKit()} disabled={busy === 'recovery' || !data.security.entity.seedConfigured}>{busy === 'recovery' ? 'Saving…' : 'Save recovery kit'}</button>
        </article>

      </div>

      <section className="home-section">
        <div className="section-heading"><div><p className="card-label">Next steps</p><h4>Connect what matters</h4></div></div>
        <div className="next-steps">
          <button type="button" onClick={onOpenBrowser}><strong>Connect a browser</strong><span>Let the browser Manager bring browser context into your Entity.</span></button>
        </div>
      </section>

      <section className="home-section" aria-label="Computer software graph">
        <div className="section-heading">
          <div><p className="card-label">Computer graph</p><h4>What is installed and active here</h4></div>
        </div>
        <p className="software-intro">Every software unit is a Package. Its role explains what it does; Workers and Containers describe live activity and isolation boundaries. Xallet keeps the observed relationships between them.</p>
        <div className="software-grid">
          <article className="software-column">
            <p className="software-label">Packages · {data.computer?.software.packages.length ?? 0}</p>
            {data.computer?.software.packages.map((pkg) => (
              <div className="software-row" key={pkg.id}>
                <strong title={pkg.id}>{packageLabel(pkg)}</strong>
                <span>{roleLabel(pkg.roles)}{pkg.version ? ` · ${pkg.version}` : ''}</span>
                {pkg.capabilities?.length ? <span title={pkg.capabilities.join(', ')}>{pkg.capabilities.join(', ')}</span> : null}
              </div>
            ))}
            {!data.computer?.software.packages.length && <p className="empty-copy">No Packages have been observed yet.</p>}
          </article>
          <article className="software-column">
            <p className="software-label">Live work · {(data.computer?.software.workers.length ?? 0) + (data.computer?.software.containers.length ?? 0)}</p>
            {data.computer?.software.workers.map((worker) => (
              <div className="software-row" key={worker.id}>
                <strong title={worker.id}>{worker.packageId}</strong>
                <span>Worker · {worker.status}{worker.health ? ` · ${worker.health}` : ''}</span>
                {worker.containerId ? <span>inside {worker.containerId}</span> : null}
              </div>
            ))}
            {data.computer?.software.containers.map((container) => (
              <div className="software-row" key={container.id}>
                <strong title={container.id}>{container.id}</strong>
                <span>Container · {container.status}{container.health ? ` · ${container.health}` : ''}</span>
                <span>managed by {container.managerPackageId}</span>
              </div>
            ))}
            {!data.computer?.software.workers.length && !data.computer?.software.containers.length && <p className="empty-copy">No active Workers or Containers.</p>}
          </article>
          <article className="software-column">
            <p className="software-label">Relationships · {data.computer?.software.relations.length ?? 0}</p>
            {data.computer?.software.relations.map((relation, index) => (
              <div className="software-row" key={`${relation.from}-${relation.to}-${relation.kind}-${index}`}>
                <strong title={`${relation.from} → ${relation.to}`}>{relation.from}</strong>
                <span>{relation.kind} → {relation.to}</span>
                {relation.confidence ? <span>{relation.confidence} observation</span> : null}
              </div>
            ))}
            {!data.computer?.software.relations.length && <p className="empty-copy">No relationships have been observed yet.</p>}
          </article>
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
