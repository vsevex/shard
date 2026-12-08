<script>
  import { FolderOpen } from '@lucide/svelte';
  import Modal from './Modal.svelte';
  import { view, api, toast, app, applySettings } from '../lib/store.svelte.js';

  let s = $state(null);
  let saving = $state(false);
  let close = () => (view.dialog = null);

  api.GetSettings().then((v) => (s = v));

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

  async function browse() {
    const dir = await api.PickDirectory(s.downloadDir).catch(() => '');
    if (dir) s.downloadDir = dir;
  }

  async function save() {
    saving = true;
    try {
      const restart = await api.SaveSettings({
        ...s,
        listenPort: Number(s.listenPort) || 0,
        seedRatio: Number(s.seedRatio) || 0,
        seedMinutes: Math.round(Number(s.seedMinutes) || 0),
        downloadLimit: Math.max(0, Math.round(Number(s.downloadLimit) || 0)),
        uploadLimit: Math.max(0, Math.round(Number(s.uploadLimit) || 0)),
      });
      applySettings(s);
      close();
      toast('info', restart ? 'Saved. Network changes apply after restarting shard.' : 'Settings saved');
    } catch (e) {
      toast('error', String(e?.message ?? e));
    } finally {
      saving = false;
    }
  }
</script>

<Modal onclose={close} label="Settings" width={500}>
  {#if s}
    <form
      class="dialog-body"
      onsubmit={(e) => {
        e.preventDefault();
        save();
      }}
    >
      <h2 class="dialog-title">Settings</h2>

      <fieldset>
        <legend class="label">Downloads</legend>
        <label class="field">
          <span>Save new torrents to</span>
          <div class="row">
            <input class="input mono grow" bind:value={s.downloadDir} spellcheck="false" />
            <button type="button" class="btn" onclick={browse}><FolderOpen size={14} />Browse</button>
          </div>
        </label>
        <label class="toggle"
          ><input type="checkbox" bind:checked={s.startPaused} /><span>Add torrents paused</span></label
        >
        <label class="toggle"
          ><input type="checkbox" bind:checked={s.askFiles} /><span>Choose files and folder before downloading</span
          ></label
        >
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
        <legend class="label">Speed</legend>
        <div class="pair">
          <label class="field">
            <span>Download limit (KB/s)</span>
            <input class="input mono" type="number" min="0" step="64" bind:value={s.downloadLimit} />
          </label>
          <label class="field">
            <span>Upload limit (KB/s)</span>
            <input class="input mono" type="number" min="0" step="64" bind:value={s.uploadLimit} />
          </label>
        </div>
        <p class="hint muted">0 means unlimited. Shared by all torrents.</p>
        <label class="field">
          <span>Encryption</span>
          <select class="input" bind:value={s.encryption}>
            <option value="prefer">Prefer encrypted, fall back to plain</option>
            <option value="require">Require encryption (fewer peers)</option>
            <option value="off">Off (plain connections only)</option>
          </select>
        </label>
      </fieldset>

      <fieldset>
        <legend class="label">Network <span class="muted">· applies after restart</span></legend>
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
        <label class="toggle"
          ><input type="checkbox" bind:checked={s.dht} /><span
            >DHT (find peers without trackers, needed for most magnets)</span
          ></label
        >
        <label class="toggle"
          ><input type="checkbox" bind:checked={s.lsd} /><span>Find peers on the local network (LSD)</span></label
        >
        <label class="toggle"
          ><input type="checkbox" bind:checked={s.portMapping} /><span
            >Forward the port on the router (UPnP / NAT-PMP)</span
          ></label
        >
      </fieldset>

      <fieldset>
        <legend class="label">Window</legend>
        <label class="toggle"
          ><input type="checkbox" bind:checked={s.closeToTray} /><span
            >Closing the window keeps shard running in the tray</span
          ></label
        >
        <label class="toggle"
          ><input type="checkbox" bind:checked={s.runOnStartup} /><span
            >Start shard when I sign in to Windows (in the tray)</span
          ></label
        >
        <div class="handler">
          <span class:muted={!(handler?.magnet && handler?.torrent)}>{handlerText(handler)}</span>
          {#if handler && !(handler.magnet && handler.torrent)}
            <button type="button" class="btn" disabled={registering} onclick={makeDefault}
              >Make shard the default</button
            >
          {/if}
        </div>
      </fieldset>
      <button type="submit" hidden aria-label="Save"></button>
    </form>
    <div class="dialog-actions">
      <button class="btn" onclick={close}>Cancel</button>
      <button class="btn primary" disabled={saving} onclick={save}>Save</button>
    </div>
  {:else}
    <div class="dialog-body muted">Loading…</div>
  {/if}
</Modal>

<style>
  fieldset {
    border: 0;
    padding: 0;
    margin: 0;
    display: grid;
    gap: var(--s3);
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
  .row {
    display: flex;
    gap: var(--s2);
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
  .now {
    height: 30px;
    display: flex;
    align-items: center;
    color: var(--text);
  }
  .toggle {
    display: flex;
    align-items: center;
    gap: var(--s2);
    cursor: pointer;
  }
  .toggle input {
    accent-color: var(--down);
    width: 15px;
    height: 15px;
    margin: 0;
  }
  .handler {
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
  }
</style>
