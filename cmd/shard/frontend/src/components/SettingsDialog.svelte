<script>
  import { FolderOpen, Plus, X } from '@lucide/svelte';
  import Modal from './Modal.svelte';
  import { BrowserOpenURL } from '../../wailsjs/runtime/runtime.js';
  import { view, api, toast, app, applySettings } from '../lib/store.svelte.js';

  const TABS = [
    { id: 'general', label: 'General' },
    { id: 'speed', label: 'Speed' },
    { id: 'network', label: 'Network' },
    { id: 'privacy', label: 'Privacy' },
    { id: 'automation', label: 'Categories & automation' },
  ];
  const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];

  let tab = $state('general');
  let s = $state(null);
  let saving = $state(false);
  let adapters = $state([]);
  let close = () => (view.dialog = null);

  api.GetSettings().then((v) => {
    v.categories ??= [];
    if (v.scheduleDays?.length !== 7) v.scheduleDays = [true, true, true, true, true, true, true];
    s = v;
  });
  api.Adapters().then((v) => (adapters = v ?? []));

  // ---- default handler ----
  let handler = $state(null); // { magnet, torrent }
  let registering = $state(false);
  api.DefaultHandlerStatus().then((v) => (handler = v));

  async function makeDefault() {
    registering = true;
    try {
      handler = await api.MakeDefaultHandler();
      if (handler.magnet && handler.torrent) toast('info', 'shard now opens magnet links and .torrent files');
      else
        toast(
          'info',
          'Windows kept your earlier choice. In Default apps, pick shard for MAGNET and .torrent, then reopen Settings.',
        );
    } catch (e) {
      toast('error', String(e?.message ?? e));
    } finally {
      registering = false;
    }
  }

  function handlerText(h) {
    if (!h) return '…';
    if (h.magnet && h.torrent) return 'shard opens magnet links and .torrent files';
    if (h.magnet) return 'shard opens magnet links; .torrent files open elsewhere';
    if (h.torrent) return 'shard opens .torrent files; magnet links open elsewhere';
    return 'Magnet links and .torrent files open in another app';
  }

  function natText(n) {
    if (!n) return 'port forwarding off';
    if (n.method) return `${n.method} · ${n.externalIP || '?'}:${n.externalPort}`;
    return n.err ? `not forwarded: ${n.err}` : 'looking for a router…';
  }

  function bindText(b) {
    if (!b) return '';
    if (b.state === 'down') return `${b.adapter} has no connection: shard sends nothing`;
    if (b.state === 'changed') return `${b.adapter} reconnected with a new address: restart shard`;
    return `bound to ${b.adapter} (${b.ip})`;
  }

  async function browse(get, set) {
    const dir = await api.PickDirectory(get() ?? '').catch(() => '');
    if (dir) set(dir);
  }

  const n = (v) => Math.max(0, Math.round(Number(v) || 0));

  async function save() {
    const names = s.categories.map((c) => c.name.trim());
    if (names.some((x) => !x)) return toast('error', 'Every category needs a name');
    if (new Set(names).size !== names.length) return toast('error', 'Category names must be different');
    saving = true;
    try {
      const out = {
        ...s,
        categories: s.categories.map((c) => ({ name: c.name.trim(), dir: c.dir.trim() })),
        listenPort: Number(s.listenPort) || 0,
        seedRatio: Number(s.seedRatio) || 0,
        seedMinutes: n(s.seedMinutes),
        downloadLimit: n(s.downloadLimit),
        uploadLimit: n(s.uploadLimit),
        altDownloadLimit: n(s.altDownloadLimit),
        altUploadLimit: n(s.altUploadLimit),
      };
      const restart = await api.SaveSettings(out);
      applySettings(out);
      close();
      toast('info', restart ? 'Saved. Network changes apply after restarting shard.' : 'Settings saved');
    } catch (e) {
      toast('error', String(e?.message ?? e));
    } finally {
      saving = false;
    }
  }
</script>

<Modal onclose={close} label="Settings" width={760}>
  {#if s}
    <div class="layout">
      <nav class="tabs" aria-label="Settings sections">
        <h2 class="dialog-title">Settings</h2>
        {#each TABS as t}
          <button class="tab" class:on={tab === t.id} aria-current={tab === t.id} onclick={() => (tab = t.id)}
            >{t.label}</button
          >
        {/each}
      </nav>

      <form
        class="body"
        onsubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        {#if tab === 'general'}
          <fieldset>
            <legend class="label">Downloads</legend>
            <label class="field">
              <span>Save new torrents to</span>
              <div class="row">
                <input class="input mono grow" bind:value={s.downloadDir} spellcheck="false" />
                <button
                  type="button"
                  class="btn"
                  onclick={() =>
                    browse(
                      () => s.downloadDir,
                      (d) => (s.downloadDir = d),
                    )}><FolderOpen size={14} />Browse</button
                >
              </div>
            </label>
            <label class="check"
              ><input type="checkbox" bind:checked={s.startPaused} /><span>Add torrents paused</span></label
            >
            <label class="check">
              <input type="checkbox" bind:checked={s.askFiles} /><span>Choose files and folder before downloading</span>
            </label>
          </fieldset>

          <fieldset>
            <legend class="label">Seeding</legend>
            <div class="pair">
              <label class="field">
                <span>Stop at ratio</span>
                <input class="input mono" type="number" min="0" step="0.1" bind:value={s.seedRatio} />
              </label>
              <label class="field">
                <span>Stop after (minutes)</span>
                <input class="input mono" type="number" min="0" step="10" bind:value={s.seedMinutes} />
              </label>
            </div>
            <p class="hint muted">0 means no limit. Whichever is reached first pauses the torrent.</p>
          </fieldset>

          <fieldset>
            <legend class="label">Window</legend>
            <label class="check">
              <input type="checkbox" bind:checked={s.closeToTray} /><span
                >Closing the window keeps shard running in the tray</span
              >
            </label>
            <label class="check">
              <input type="checkbox" bind:checked={s.runOnStartup} /><span
                >Start shard when I sign in to Windows (in the tray)</span
              >
            </label>
            <div class="line">
              <span class:muted={!(handler?.magnet && handler?.torrent)}>{handlerText(handler)}</span>
              {#if handler && !(handler.magnet && handler.torrent)}
                <button type="button" class="btn" disabled={registering} onclick={makeDefault}
                  >Make shard the default</button
                >
              {/if}
            </div>
          </fieldset>
        {:else if tab === 'speed'}
          <fieldset>
            <legend class="label">Limits</legend>
            <div class="pair">
              <label class="field">
                <span>Download (KB/s)</span>
                <input class="input mono" type="number" min="0" step="64" bind:value={s.downloadLimit} />
              </label>
              <label class="field">
                <span>Upload (KB/s)</span>
                <input class="input mono" type="number" min="0" step="64" bind:value={s.uploadLimit} />
              </label>
            </div>
            <p class="hint muted">0 means unlimited. Shared by all torrents.</p>
          </fieldset>

          <fieldset>
            <legend class="label">Alternative limits</legend>
            <div class="pair">
              <label class="field">
                <span>Download (KB/s)</span>
                <input class="input mono" type="number" min="0" step="64" bind:value={s.altDownloadLimit} />
              </label>
              <label class="field">
                <span>Upload (KB/s)</span>
                <input class="input mono" type="number" min="0" step="64" bind:value={s.altUploadLimit} />
              </label>
            </div>
            <label class="check">
              <input type="checkbox" bind:checked={s.altSpeed} /><span
                >Use them now (also the gauge button in the status bar)</span
              >
            </label>
            <label class="check">
              <input type="checkbox" bind:checked={s.schedule} /><span>Use them on a schedule</span>
            </label>
            {#if s.schedule}
              <div class="schedule">
                <label class="field"
                  ><span>From</span><input class="input mono" type="time" bind:value={s.scheduleFrom} /></label
                >
                <label class="field"
                  ><span>To</span><input class="input mono" type="time" bind:value={s.scheduleTo} /></label
                >
                <div class="field">
                  <span>On</span>
                  <div class="days">
                    {#each DAYS as d, i}
                      <button
                        type="button"
                        class="day"
                        class:on={s.scheduleDays[i]}
                        aria-pressed={s.scheduleDays[i]}
                        onclick={() => (s.scheduleDays[i] = !s.scheduleDays[i])}>{d}</button
                      >
                    {/each}
                  </div>
                </div>
              </div>
              <p class="hint muted">A window that ends before it starts runs overnight.</p>
            {/if}
          </fieldset>
        {:else if tab === 'network'}
          <fieldset>
            <legend class="label">Connection <span class="muted">· applies after restart</span></legend>
            <div class="pair">
              <label class="field">
                <span>Listening port</span>
                <input class="input mono" type="number" min="0" max="65535" bind:value={s.listenPort} />
              </label>
              <div class="field">
                <span>Currently</span>
                <span class="mono now">{app.port || '–'} · {app.dhtNodes} DHT nodes</span>
              </div>
            </div>
            <div class="field">
              <span>Router</span>
              <span class="mono now">{natText(app.nat)}</span>
            </div>
            <label class="check">
              <input type="checkbox" bind:checked={s.dht} /><span
                >DHT (find peers without trackers, needed for most magnets)</span
              >
            </label>
            <label class="check">
              <input type="checkbox" bind:checked={s.lsd} /><span>Find peers on the local network (LSD)</span>
            </label>
            <label class="check">
              <input type="checkbox" bind:checked={s.portMapping} /><span
                >Forward the port on the router (UPnP / NAT-PMP)</span
              >
            </label>
          </fieldset>

          <fieldset>
            <legend class="label">Network adapter <span class="muted">· applies after restart</span></legend>
            <label class="field">
              <span>Send and receive only through</span>
              <select class="input" bind:value={s.bindAdapter}>
                <option value="">Any adapter</option>
                {#each adapters as ad}
                  <option value={ad.name}>{ad.name}{ad.ipv4 ? ` (${ad.ipv4})` : ' (not connected)'}</option>
                {/each}
                {#if s.bindAdapter && !adapters.some((a) => a.name === s.bindAdapter)}
                  <option value={s.bindAdapter}>{s.bindAdapter} (not found)</option>
                {/if}
              </select>
            </label>
            <p class="hint muted">
              Pick your VPN's adapter to use it as a kill switch: if the VPN drops, shard stops instead of using another
              connection. {bindText(app.bind)}
            </p>
          </fieldset>

          <fieldset>
            <legend class="label">Encryption</legend>
            <select class="input" bind:value={s.encryption} aria-label="Encryption">
              <option value="prefer">Prefer encrypted, fall back to plain</option>
              <option value="require">Require encryption (fewer peers)</option>
              <option value="off">Off (plain connections only)</option>
            </select>
          </fieldset>
        {:else if tab === 'privacy'}
          <fieldset>
            <legend class="label">IP blocklist</legend>
            <label class="field">
              <span>File or web address (P2P, eMule DAT or CIDR list; .gz works)</span>
              <input class="input mono" bind:value={s.blocklist} spellcheck="false" placeholder="Off" />
            </label>
            <p class="hint muted">
              {app.blockRanges
                ? `${app.blockRanges.toLocaleString()} ranges loaded · ${app.blocked.toLocaleString()} connections refused`
                : 'Peers in the listed ranges are never connected. A web address is downloaded again once a day.'}
            </p>
          </fieldset>

          <fieldset>
            <legend class="label">Peer countries</legend>
            <label class="check">
              <input type="checkbox" bind:checked={s.peerCountry} /><span
                >Show each peer's country in the Peers tab</span
              >
            </label>
            <p class="hint muted">
              Downloads the free country database from db-ip.com once a month (about 8 MB). IP geolocation by
              <a
                href="https://db-ip.com"
                onclick={(e) => {
                  e.preventDefault();
                  BrowserOpenURL('https://db-ip.com');
                }}>DB-IP</a
              >.
            </p>
          </fieldset>
        {:else}
          <fieldset>
            <legend class="label">Categories</legend>
            {#each s.categories as c, i}
              <div class="cat">
                <input class="input" placeholder="Name" aria-label="Category name" bind:value={c.name} />
                <input
                  class="input mono grow"
                  placeholder="Save folder (optional)"
                  aria-label="Category folder"
                  bind:value={c.dir}
                  spellcheck="false"
                />
                <button
                  type="button"
                  class="icon-btn"
                  aria-label="Choose folder"
                  onclick={() =>
                    browse(
                      () => c.dir,
                      (d) => (c.dir = d),
                    )}><FolderOpen size={15} /></button
                >
                <button
                  type="button"
                  class="icon-btn danger"
                  aria-label="Remove {c.name || 'category'}"
                  onclick={() => s.categories.splice(i, 1)}><X size={15} /></button
                >
              </div>
            {/each}
            <div>
              <button type="button" class="btn" onclick={() => s.categories.push({ name: '', dir: '' })}
                ><Plus size={14} />Add category</button
              >
            </div>
            <p class="hint muted">Torrents in a category with a folder are saved (or moved) there.</p>
          </fieldset>

          <fieldset>
            <legend class="label">Watch folder</legend>
            <label class="field">
              <span>Add .torrent files that appear in</span>
              <div class="row">
                <input class="input mono grow" bind:value={s.watchDir} spellcheck="false" placeholder="Off" />
                <button
                  type="button"
                  class="btn"
                  onclick={() =>
                    browse(
                      () => s.watchDir,
                      (d) => (s.watchDir = d),
                    )}><FolderOpen size={14} />Browse</button
                >
              </div>
            </label>
            <p class="hint muted">Added files are renamed to .torrent.added.</p>
          </fieldset>

          <fieldset>
            <legend class="label">When a download finishes</legend>
            <label class="field">
              <span>Move it to</span>
              <div class="row">
                <input
                  class="input mono grow"
                  bind:value={s.moveDoneTo}
                  spellcheck="false"
                  placeholder="Leave it where it is"
                />
                <button
                  type="button"
                  class="btn"
                  onclick={() =>
                    browse(
                      () => s.moveDoneTo,
                      (d) => (s.moveDoneTo = d),
                    )}><FolderOpen size={14} />Browse</button
                >
              </div>
            </label>
            <label class="field">
              <span>Run this command</span>
              <input class="input mono" bind:value={s.onDoneRun} spellcheck="false" placeholder="Nothing" />
            </label>
            <p class="hint muted">
              <span class="mono">%N</span> name · <span class="mono">%F</span> file or folder ·
              <span class="mono">%D</span> save folder · <span class="mono">%I</span> info hash ·
              <span class="mono">%C</span> category
            </p>
          </fieldset>
        {/if}
        <button type="submit" hidden aria-label="Save"></button>
      </form>
    </div>
    <div class="dialog-actions">
      <button class="btn" onclick={close}>Cancel</button>
      <button class="btn primary" disabled={saving} onclick={save}>Save</button>
    </div>
  {:else}
    <div class="dialog-body muted">Loading…</div>
  {/if}
</Modal>

<style>
  .layout {
    display: grid;
    grid-template-columns: auto 1fr;
    height: min(64vh, 560px);
  }
  .tabs {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: var(--s6) var(--s3);
    border-right: 1px solid var(--border);
  }
  .tabs .dialog-title {
    padding: 0 var(--s3) var(--s3);
  }
  .tab {
    height: 32px;
    padding: 0 var(--s3);
    border: 0;
    border-radius: var(--r);
    background: none;
    color: var(--muted);
    text-align: left;
    white-space: nowrap;
    cursor: pointer;
  }
  .tab:hover {
    background: var(--raised);
    color: var(--text);
  }
  .tab.on {
    background: var(--raised-2);
    color: var(--text);
  }
  .body {
    display: grid;
    align-content: start;
    gap: var(--s6);
    padding: var(--s6);
    overflow-y: auto;
  }
  fieldset {
    border: 0;
    padding: 0;
    margin: 0;
    display: grid;
    gap: var(--s3);
    min-width: 0;
  }
  legend {
    padding: 0;
    margin-bottom: var(--s3);
  }
  .field {
    display: grid;
    gap: 6px;
    font-size: 12px;
    color: var(--muted);
  }
  .row,
  .cat {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .cat .input:first-child {
    width: 150px;
  }
  .grow {
    flex: 1;
    min-width: 0;
  }
  .pair {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--s3);
  }
  .pair input {
    width: 100%;
  }
  .schedule {
    display: grid;
    grid-template-columns: 110px 110px 1fr;
    gap: var(--s3);
  }
  .days {
    display: flex;
    gap: 2px;
  }
  .day {
    flex: 1;
    height: 30px;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: var(--r);
    background: var(--bg);
    color: var(--muted);
    font-size: 12px;
    cursor: pointer;
  }
  .day.on {
    border-color: var(--down);
    background: var(--down-dim);
    color: var(--text);
  }
  .now {
    height: 30px;
    display: flex;
    align-items: center;
    color: var(--text);
  }
  .line {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s3);
    min-height: 30px;
    font-size: 13px;
  }
  .hint {
    margin: -4px 0 0;
    font-size: 12px;
    line-height: 1.5;
  }
  .hint a {
    color: var(--down);
  }
</style>
