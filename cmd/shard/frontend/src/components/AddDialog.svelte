<script>
  // Choose the folder, category and files before a torrent downloads. Works
  // off the head of addQueue: { src } for a .torrent file or URL; { id } for a
  // magnet that is waiting for this choice. A magnet opens the dialog as soon
  // as it is added ({ id, fresh }), while its file list is still on the way.
  import { FolderOpen, LoaderCircle } from '@lucide/svelte';
  import Modal from './Modal.svelte';
  import FileTree from './FileTree.svelte';
  import { addQueue, api, toast, app } from '../lib/store.svelte.js';
  import { bytes } from '../lib/format.js';

  let item = $derived(addQueue[0]);
  let p = $state(null); // { name, size, files, dir, comment, confirm, waiting, fresh }
  let checked = $state([]);
  let dir = $state('');
  let baseDir = '';
  let category = $state('');
  let start = $state(true);
  let filter = $state('');
  let free = $state(-1);
  let busy = $state(false);

  // Load whatever is at the head of the queue.
  $effect(() => {
    const it = item;
    p = null;
    filter = '';
    if (it) load(it);
  });

  async function load(it) {
    try {
      if (it.src) {
        const pv = await api.Inspect(it.src);
        if (pv.exists) {
          toast('info', `${pv.name}: already in the list`);
          return next();
        }
        show(it, { ...pv, confirm: false });
      } else {
        const d = await api.Details(it.id, 0);
        show(it, {
          name: d.row.name,
          size: d.row.total,
          files: d.files ?? [],
          dir: d.row.saveDir,
          start: !app.startPaused,
          category: d.row.category,
          confirm: true,
          waiting: !d.row.hasMeta,
          fresh: !!it.fresh,
        });
      }
    } catch (e) {
      toast('error', String(e?.message ?? e));
      next();
    }
  }

  function show(it, pv) {
    if (it !== addQueue[0]) return; // queue moved on meanwhile
    checked = pv.files.map((f) => f.priority !== 0);
    dir = baseDir = pv.dir;
    category = pv.category ?? '';
    start = pv.start;
    p = pv;
  }

  // The magnet this dialog is waiting on, as of the last tick.
  let row = $derived(item?.id ? app.torrents.find((t) => t.id === item.id) : null);

  // Fill in the file list when it arrives; give up if the magnet is removed.
  $effect(() => {
    if (!p?.waiting || !item?.id) return;
    if (!row) {
      if (app.loaded) next();
      return;
    }
    if (!row.hasMeta) return;
    const it = item;
    api.Details(it.id, 0).then((d) => {
      if (it !== addQueue[0] || !p?.waiting) return;
      checked = d.files.map((f) => f.priority !== 0);
      p.files = d.files;
      p.size = d.row.total;
      p.name = d.row.name;
      p.waiting = false;
    });
  });

  // A category with its own folder saves there.
  function pickCategory(name) {
    category = name;
    const c = app.categories.find((c) => c.name === name);
    dir = c?.dir || baseDir;
  }

  function next() {
    addQueue.shift();
  }

  // Cancel on a magnet added just now takes it back out of the list.
  async function cancel() {
    if (p?.fresh) await api.Remove([item.id], false).catch(() => {});
    next();
  }

  // Free space, refreshed when the folder changes.
  $effect(() => {
    const d = dir;
    free = -1;
    if (d) api.FreeSpace(d).then((n) => d === dir && (free = n));
  });

  let selectedSize = $derived(p ? p.files.reduce((n, f, i) => n + (checked[i] ? f.size : 0), 0) : 0);
  let selectedCount = $derived(checked.filter(Boolean).length);
  let tooBig = $derived(free >= 0 && selectedSize > free);
  let canSubmit = $derived(!!p && !busy && (p.waiting || selectedCount > 0));

  async function browse() {
    const d = await api.PickDirectory(dir).catch(() => '');
    if (d) dir = d;
  }

  async function submit() {
    if (!canSubmit) return;
    busy = true;
    const all = selectedCount === p.files.length;
    const files = p.files.map((f, i) => (checked[i] ? (f.priority === 2 ? 2 : 1) : 0));
    try {
      if (p.confirm) {
        await api.ConfirmFiles(item.id, p.waiting ? null : files, start, dir, category);
        if (p.waiting) toast('info', `${p.name}: downloads everything once the file list arrives`);
      } else {
        const r = await api.Add({
          source: item.src,
          dir,
          files: all ? null : files,
          start,
          selectFiles: false,
          category,
        });
        toast('info', 'Added: ' + r.name);
      }
      next();
    } catch (e) {
      toast('error', String(e?.message ?? e));
    } finally {
      busy = false;
    }
  }

  const setAll = (v) => (checked = checked.map(() => v));
</script>

{#if item && p}
  {#key item}
    <Modal onclose={cancel} label="Add torrent" width={640}>
      <form
        class="add"
        onsubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <header class="head">
          <h2 class="dialog-title" title={p.name}>{p.name}</h2>
          <p class="sub muted">
            {#if p.waiting}Magnet link{:else}{bytes(p.size)} · {p.files.length} file{p.files.length === 1
                ? ''
                : 's'}{/if}
            {#if addQueue.length > 1}<span class="queue">· {addQueue.length - 1} more waiting</span>{/if}
          </p>
        </header>

        <label class="field">
          <span>Save to</span>
          <div class="row">
            <input class="input mono grow" bind:value={dir} spellcheck="false" />
            <button type="button" class="btn" onclick={browse}><FolderOpen size={14} />Browse</button>
          </div>
        </label>
        {#if app.categories.length}
          <label class="field">
            <span>Category</span>
            <select class="input" value={category} onchange={(e) => pickCategory(e.currentTarget.value)}>
              <option value="">None</option>
              {#each app.categories as c}
                <option value={c.name}>{c.name}</option>
              {/each}
            </select>
          </label>
        {/if}

        {#if p.waiting}
          <div class="files waiting">
            <LoaderCircle size={16} class="spin" />
            <div>
              <p>Getting the file list from peers…</p>
              <p class="muted">
                {row?.peers ?? 0} connected of {row?.knownPeers ?? 0} known. Nothing downloads until you choose.
              </p>
            </div>
          </div>
        {:else}
          <div class="files">
            <div class="bar">
              <button type="button" class="btn ghost small" onclick={() => setAll(true)}>Select all</button>
              <button type="button" class="btn ghost small" onclick={() => setAll(false)}>Select none</button>
              {#if p.files.length > 12}
                <input
                  class="input small grow"
                  placeholder="Filter files"
                  aria-label="Filter files"
                  bind:value={filter}
                  spellcheck="false"
                />
              {/if}
            </div>
            <FileTree files={p.files} bind:checked {filter} />
          </div>

          <p class="summary mono" class:warn={tooBig}>
            {bytes(selectedSize)} of {bytes(p.size)} selected ({selectedCount}/{p.files.length})
            {#if free >= 0}· {bytes(free)} free{#if tooBig}: not enough space{/if}{/if}
          </p>
        {/if}
        <button type="submit" hidden aria-label="Add"></button>
      </form>
      <div class="dialog-actions">
        <label class="check"><input type="checkbox" bind:checked={start} /><span>Start downloading</span></label>
        <span class="grow"></span>
        {#if p.confirm && !p.fresh}
          <button class="btn" onclick={next}>Later</button>
        {:else}
          <button class="btn" onclick={cancel}>Cancel</button>
        {/if}
        <button
          class="btn primary"
          disabled={!canSubmit}
          title={p.waiting ? 'Download everything once the file list arrives' : ''}
          onclick={submit}>{p.waiting ? 'Download all' : p.confirm ? 'Download' : 'Add'}</button
        >
      </div>
    </Modal>
  {/key}
{/if}

<style>
  .add {
    display: grid;
    gap: var(--s4);
    padding: var(--s6) var(--s6) var(--s3);
  }
  .head {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .dialog-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .sub {
    margin: 0;
    font-size: 12px;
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
  .files.waiting {
    grid-template-rows: none;
    grid-auto-flow: column;
    grid-template-columns: auto 1fr;
    align-content: center;
    justify-content: center;
    gap: var(--s3);
    height: 160px;
    padding: 0 var(--s6);
  }
  .waiting p {
    margin: 0;
    line-height: 1.5;
  }
  .waiting :global(.spin) {
    margin-top: 2px;
    color: var(--down);
    animation: spin 1.2s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  .files {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr);
    height: min(46vh, 420px);
    border: 1px solid var(--border);
    border-radius: var(--r);
    background: var(--bg);
    overflow: hidden;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border-bottom: 1px solid var(--border);
  }
  .small {
    height: 26px;
    font-size: 12px;
  }
  .summary {
    margin: 0;
    font-size: 12px;
    color: var(--muted);
  }
  .summary.warn {
    color: var(--danger);
  }
  .dialog-actions {
    align-items: center;
  }
</style>
