<script>
  import { onMount } from 'svelte';
  import { FileUp, Link } from '@lucide/svelte';
  import { OnFileDrop } from '../wailsjs/runtime/runtime.js';
  import { app, view, addQueue, FILTERS, startEvents, visibleTorrents, actions, toast } from './lib/store.svelte.js';
  import { bytes } from './lib/format.js';
  import TopBar from './components/TopBar.svelte';
  import TorrentList from './components/TorrentList.svelte';
  import Drawer from './components/Drawer.svelte';
  import ContextMenu from './components/ContextMenu.svelte';
  import RemoveDialog from './components/RemoveDialog.svelte';
  import MagnetDialog from './components/MagnetDialog.svelte';
  import SettingsDialog from './components/SettingsDialog.svelte';
  import AddDialog from './components/AddDialog.svelte';
  import RssDialog from './components/RssDialog.svelte';
  import CommandPalette from './components/CommandPalette.svelte';
  import { Gauge, ShieldCheck, ShieldAlert } from '@lucide/svelte';
  import Toasts from './components/Toasts.svelte';
  import DropOverlay from './components/DropOverlay.svelte';
  import Logo from './components/Logo.svelte';

  let searchInput = $state();
  let rows = $derived(visibleTorrents());
  function portTitle(n) {
    if (!n) return 'Peers can reach shard on this TCP port if your router forwards it';
    if (n.method) return `Forwarded by ${n.method}: ${n.externalIP || '?'}:${n.externalPort}`;
    return n.err ? `Port forwarding failed: ${n.err}` : 'Looking for a router to forward the port';
  }
  let selectedSize = $derived(app.torrents.filter((t) => view.selected.includes(t.id)).reduce((n, t) => n + t.size, 0));

  onMount(() => {
    startEvents();
    try {
      OnFileDrop((_x, _y, paths) => {
        view.dragging = false;
        actions.addFiles(paths);
      }, false);
    } catch {
      /* browser dev mode: no native drop */
    }
  });

  // ---- drop overlay (native drop delivers the paths) ----
  let depth = 0;
  function dragEnter(e) {
    if (![...(e.dataTransfer?.types ?? [])].includes('Files')) return;
    depth++;
    view.dragging = true;
  }
  function dragLeave() {
    if (--depth <= 0) {
      depth = 0;
      view.dragging = false;
    }
  }

  // ---- keyboard ----
  function typing(e) {
    const el = e.target;
    return el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable;
  }

  function move(delta, extend) {
    if (!rows.length) return;
    const ids = rows.map((r) => r.id);
    let i = ids.indexOf(view.focus);
    i = i < 0 ? (delta > 0 ? 0 : ids.length - 1) : Math.min(Math.max(i + delta, 0), ids.length - 1);
    const id = ids[i];
    if (extend && view.anchor && ids.includes(view.anchor)) {
      const [a, b] = [ids.indexOf(view.anchor), i].sort((x, y) => x - y);
      view.selected = ids.slice(a, b + 1);
    } else {
      view.selected = [id];
      view.anchor = id;
    }
    view.focus = id;
    document.querySelectorAll('[role=row][aria-selected]')[i]?.scrollIntoView({ block: 'nearest' });
  }

  function keydown(e) {
    const ctrl = e.ctrlKey || e.metaKey;
    if (ctrl && (e.key === 'k' || e.key === 'p') && !view.dialog) {
      e.preventDefault();
      view.menu = null;
      view.palette = !view.palette;
      return;
    }
    if (view.dialog || view.menu || view.palette) return;
    if (ctrl && e.key === 'o') {
      e.preventDefault();
      actions.openFiles();
      return;
    }
    if (ctrl && e.key === ',') {
      e.preventDefault();
      view.dialog = 'settings';
      return;
    }
    if (ctrl && e.key === 'f') {
      e.preventDefault();
      searchInput?.focus();
      return;
    }
    if (typing(e)) return;
    const sel = view.selected;
    switch (e.key) {
      case '/':
        e.preventDefault();
        searchInput?.focus();
        break;
      case 'ArrowDown':
        e.preventDefault();
        move(1, e.shiftKey);
        break;
      case 'ArrowUp':
        e.preventDefault();
        move(-1, e.shiftKey);
        break;
      case 'Home':
        e.preventDefault();
        move(-1e9, e.shiftKey);
        break;
      case 'End':
        e.preventDefault();
        move(1e9, e.shiftKey);
        break;
      case 'a':
        if (ctrl) {
          e.preventDefault();
          view.selected = rows.map((r) => r.id);
          view.focus ??= view.selected[0] ?? null;
        }
        break;
      case 'Escape':
        view.selected = [];
        view.focus = null;
        break;
      case ' ':
        if (sel.length) {
          e.preventDefault();
          actions.toggle(sel);
        }
        break;
      case 'Enter':
        if (view.focus) actions.openFolder(view.focus);
        break;
      case 'Delete':
        if (sel.length) {
          view.removeData = e.shiftKey;
          view.dialog = 'remove';
        }
        break;
      case '1':
      case '2':
      case '3':
      case '4':
      case '5':
        if (view.focus) view.drawerTab = ['files', 'peers', 'pieces', 'trackers', 'graph'][Number(e.key) - 1];
        break;
    }
  }

  async function paste(e) {
    if (view.dialog || typing(e)) return;
    const text = e.clipboardData?.getData('text') ?? '';
    if (!/magnet:\?/i.test(text)) {
      if (text.trim()) toast('error', 'Clipboard has no magnet link');
      return;
    }
    e.preventDefault();
    await actions.addMagnets(text);
  }

  const emptyText = {
    active: 'Nothing downloading right now.',
    seeding: 'Nothing seeding.',
    paused: 'Nothing paused.',
    done: 'Nothing finished yet.',
    error: 'No errors.',
  };
</script>

<svelte:window
  onkeydown={keydown}
  onpaste={paste}
  ondragenter={dragEnter}
  ondragleave={dragLeave}
  ondrop={() => {
    depth = 0;
    view.dragging = false;
  }}
  ondragover={(e) => e.preventDefault()}
/>

<div class="shell">
  <TopBar bind:searchInput />

  <main class="main">
    <TorrentList {rows}>
      {#snippet empty()}
        {#if app.torrents.length === 0}
          <div class="empty">
            <Logo size={40} />
            <h1>No torrents yet</h1>
            <p class="muted">Drop a .torrent file anywhere in this window, or paste a magnet link.</p>
            <div class="cta">
              <button class="btn primary" onclick={() => actions.openFiles()}
                ><FileUp size={15} />Open .torrent file</button
              >
              <button class="btn" onclick={() => (view.dialog = 'magnet')}><Link size={15} />Add magnet</button>
            </div>
            <dl class="keys">
              <dt><kbd>Ctrl</kbd> <kbd>V</kbd></dt>
              <dd>add a copied magnet link</dd>
              <dt><kbd>/</kbd></dt>
              <dd>filter by name</dd>
              <dt><kbd>Space</kbd></dt>
              <dd>pause or resume the selection</dd>
              <dt><kbd>Del</kbd></dt>
              <dd>remove (<kbd>Shift</kbd> also deletes files)</dd>
            </dl>
          </div>
        {:else}
          <div class="empty small">
            <p class="muted">
              {view.search ? `No torrent matches “${view.search}”.` : emptyText[view.filter]}
            </p>
            <button
              class="btn ghost"
              onclick={() => {
                view.search = '';
                view.filter = 'all';
              }}>Show all {app.torrents.length}</button
            >
          </div>
        {/if}
      {/snippet}
    </TorrentList>
  </main>

  {#if view.focus}
    <Drawer />
  {/if}

  <footer class="status mono">
    <span>{app.torrents.length} torrent{app.torrents.length === 1 ? '' : 's'}</span>
    {#if view.selected.length}<span>{view.selected.length} selected · {bytes(selectedSize)}</span>{/if}
    {#if app.downLimit || app.upLimit}
      <span class="right" title="Speed limits (Settings)"
        >limit ↓{app.downLimit ? bytes(app.downLimit) + '/s' : '∞'} ↑{app.upLimit
          ? bytes(app.upLimit) + '/s'
          : '∞'}</span
      >
    {/if}
    {#if app.bind}
      <span
        class:right={!app.downLimit && !app.upLimit}
        class="bind"
        class:warn={app.bind.state !== 'ok'}
        title={app.bind.state === 'ok'
          ? `All traffic goes through ${app.bind.adapter}`
          : app.bind.state === 'down'
            ? `${app.bind.adapter} has no connection: nothing is sent`
            : `${app.bind.adapter} reconnected with a new address: restart shard`}
        >{#if app.bind.state === 'ok'}<ShieldCheck size={12} />{:else}<ShieldAlert size={12} />{/if}{app.bind
          .adapter}</span
      >
    {/if}
    {#if app.blockRanges}<span title="Blocklist: ranges loaded · connections refused"
        >blocked {app.blocked.toLocaleString()}</span
      >{/if}
    <span class:right={!app.downLimit && !app.upLimit && !app.bind} title={portTitle(app.nat)}
      >port {app.port || '–'}{#if app.nat?.method}
        · {app.nat.method}{/if}</span
    >
    <span title="Nodes in the DHT routing table" class:warn={app.loaded && app.dhtNodes === 0}>DHT {app.dhtNodes}</span>
    <button
      class="alt"
      class:on={app.altSpeed}
      aria-pressed={app.altManual}
      title={app.altSpeed
        ? app.altManual
          ? 'Alternative speed limits are on (click to turn off)'
          : 'Alternative speed limits are on by schedule'
        : 'Turn on alternative speed limits'}
      onclick={() => actions.toggleAltSpeed()}><Gauge size={13} /></button
    >
  </footer>
</div>

{#if view.menu}<ContextMenu />{/if}
{#if view.dialog === 'remove'}<RemoveDialog />{/if}
{#if view.dialog === 'magnet'}<MagnetDialog />{/if}
{#if view.dialog === 'settings'}<SettingsDialog />{/if}
{#if view.dialog === 'rss'}<RssDialog />{/if}
{#if view.palette}<CommandPalette />{/if}
{#if addQueue.length && !view.dialog}<AddDialog />{/if}
{#if view.dragging}<DropOverlay />{/if}
<Toasts />

<style>
  .shell {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .main {
    flex: 1;
    min-height: 0;
    display: flex;
  }

  .empty {
    display: grid;
    justify-items: center;
    align-content: center;
    gap: var(--s3);
    min-height: 100%;
    padding: 48px var(--s6);
    text-align: center;
  }
  .empty h1 {
    margin: var(--s2) 0 0;
    font-size: 18px;
    font-weight: 600;
  }
  .empty p {
    margin: 0;
    max-width: 380px;
  }
  .cta {
    display: flex;
    gap: var(--s2);
    margin-top: var(--s2);
  }
  .keys {
    display: grid;
    grid-template-columns: auto auto;
    gap: var(--s2) var(--s3);
    margin: var(--s6) 0 0;
    font-size: 12px;
    color: var(--muted);
    text-align: left;
  }
  .keys dt {
    text-align: right;
  }
  .keys dd {
    margin: 0;
  }
  .empty.small {
    min-height: 0;
    padding: 48px;
  }

  .status {
    display: flex;
    gap: var(--s4);
    align-items: center;
    height: 26px;
    padding: 0 var(--s4);
    font-size: 11px;
    color: var(--muted);
    background: var(--surface);
    border-top: 1px solid var(--border);
  }
  .right {
    margin-left: auto;
  }
  .bind {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .alt {
    display: inline-grid;
    place-items: center;
    width: 22px;
    height: 20px;
    margin-right: calc(-1 * var(--s2));
    padding: 0;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .alt:hover {
    background: var(--raised);
    color: var(--text);
  }
  .alt.on {
    color: var(--up);
  }
  .warn {
    color: var(--up);
  }
</style>
