<script>
  import { X, FolderOpen, Copy, Play } from '@lucide/svelte';
  import Flag from './Flag.svelte';
  import { app, view, api, actions, toast } from '../lib/store.svelte.js';
  import { bytes, rate, ratio, date, duration, until, stateLabel, pct } from '../lib/format.js';
  import SpeedChart from './SpeedChart.svelte';
  import PieceMap from './PieceMap.svelte';

  const TABS = [
    { id: 'files', label: 'Files' },
    { id: 'peers', label: 'Peers' },
    { id: 'pieces', label: 'Pieces' },
    { id: 'trackers', label: 'Trackers' },
    { id: 'graph', label: 'Graph' },
  ];

  let d = $state(null);
  let cells = $state(0);
  let inflight = false;

  async function load(id) {
    if (inflight || !id) return;
    inflight = true;
    try {
      const res = await api.Details(id, view.drawerTab === 'pieces' ? cells : 0);
      if (view.focus === id) d = res;
    } catch {
      /* torrent removed between ticks */
    } finally {
      inflight = false;
    }
  }

  // Reload on every tick (history changes each second), on focus and tab change.
  $effect(() => {
    app.history;
    view.drawerTab;
    cells;
    load(view.focus);
  });
  $effect(() => {
    if (d && d.row.id !== view.focus) d = null;
  });

  // ---- resize ----
  let startY = 0,
    startH = 0;
  function grab(e) {
    startY = e.clientY;
    startH = view.drawerHeight;
    e.currentTarget.setPointerCapture(e.pointerId);
  }
  function drag(e) {
    if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
    view.drawerHeight = Math.min(Math.max(160, startH + startY - e.clientY), window.innerHeight - 180);
  }
  function drop() {
    localStorage.setItem('shard.drawerHeight', String(Math.round(view.drawerHeight)));
  }

  async function copyHash() {
    await navigator.clipboard.writeText(d.info.infoHash);
    toast('info', 'Info hash copied');
  }

  function split(path) {
    const i = path.lastIndexOf('/');
    return i < 0 ? ['', path] : [path.slice(0, i + 1), path.slice(i + 1)];
  }

  const MEDIA = /\.(mp4|m4v|mkv|webm|avi|mov|wmv|mpe?g|ts|m2ts|flv|ogv|mp3|flac|m4a|aac|ogg|opus|wav)$/i;
  const FLAG_HELP =
    'D downloading · d choked by peer · U uploading · u peer choked by us · I incoming · E extensions · X encrypted · S snubbed';

  async function setPriority(i, p) {
    const id = d.row.id,
      prev = d.files[i].priority;
    d.files[i].priority = p;
    try {
      await api.SetFilePriority(id, [i], p);
    } catch (e) {
      if (d?.row.id === id) d.files[i].priority = prev;
      toast('error', String(e?.message ?? e));
    }
  }
</script>

<section class="drawer" style:height="{view.drawerHeight}px" aria-label="Torrent details">
  <div
    class="grip"
    role="separator"
    aria-orientation="horizontal"
    aria-label="Resize details"
    onpointerdown={grab}
    onpointermove={drag}
    onpointerup={drop}
  ></div>

  <header class="head">
    <div class="tabs" role="tablist">
      {#each TABS as t}
        <button role="tab" class="tab" aria-selected={view.drawerTab === t.id} onclick={() => (view.drawerTab = t.id)}>
          {t.label}
          {#if d && t.id === 'peers'}<span class="mono n">{d.peers.length}</span>{/if}
          {#if d && t.id === 'files'}<span class="mono n">{d.files.length}</span>{/if}
        </button>
      {/each}
    </div>
    <div class="title">
      {#if d}
        <span class="name" title={d.row.name}>{d.row.name}</span>
        <span class="muted">{stateLabel(d.row)}</span>
      {/if}
    </div>
    <button
      class="icon-btn"
      aria-label="Close details (Esc)"
      title="Close (Esc)"
      onclick={() => {
        view.focus = null;
        view.selected = [];
      }}><X size={16} /></button
    >
  </header>

  <div class="content">
    {#if !d}
      <div class="placeholder muted">Loading…</div>
    {:else}
      <div class="pane">
        {#if view.drawerTab === 'files'}
          {#if !d.files.length}
            <p class="placeholder muted">File list appears once metadata has arrived.</p>
          {:else}
            {#if d.row.needsFiles}
              <div class="choose">
                <span>Waiting for you to choose files.</span><button
                  class="btn small"
                  onclick={() => actions.chooseFiles(d.row.id)}>Choose files…</button
                >
              </div>
            {/if}
            <table>
              <thead
                ><tr
                  ><th class="l">File</th><th>Size</th><th class="pcol">Progress</th><th class="l">Priority</th><th
                    class="play-col"
                  ></th></tr
                ></thead
              >
              <tbody>
                {#each d.files as f, i}
                  {@const [dir, base] = split(f.path)}
                  {@const p = f.size ? f.completed / f.size : 1}
                  <tr class:skipped={f.priority === 0}>
                    <td class="l path" title={f.path}><span class="muted">{dir}</span>{base}</td>
                    <td class="mono">{bytes(f.size)}</td>
                    <td class="pcol">
                      <div class="mini">
                        <div class="bar"><div class="fill" class:full={p >= 1} style:width="{p * 100}%"></div></div>
                        <span class="mono">{pct(p)}</span>
                      </div>
                    </td>
                    <td class="l">
                      <select
                        class="prio"
                        class:high={f.priority === 2}
                        aria-label="Priority of {base}"
                        value={f.priority}
                        onchange={(e) => setPriority(i, Number(e.currentTarget.value))}
                      >
                        <option value={2}>High</option>
                        <option value={1}>Normal</option>
                        <option value={0}>Skip</option>
                      </select>
                    </td>
                    <td class="play-col">
                      {#if MEDIA.test(f.path)}
                        <button
                          class="icon-btn"
                          title="Play while downloading (right-click to copy the stream address)"
                          aria-label="Play {base}"
                          onclick={() => actions.play(d.row.id, i)}
                          oncontextmenu={(e) => {
                            e.preventDefault();
                            actions.copyStreamURL(d.row.id, i);
                          }}><Play size={14} /></button
                        >
                      {/if}
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {/if}
        {:else if view.drawerTab === 'peers'}
          {#if !d.peers.length}
            <p class="placeholder muted">
              No connected peers. {d.row.knownPeers
                ? `${d.row.knownPeers} known, connecting as slots free up.`
                : 'Waiting for trackers and DHT.'}
            </p>
          {:else}
            <table>
              <thead
                ><tr
                  ><th class="flag-col"></th><th class="l">Address</th><th class="l">Client</th><th
                    class="l"
                    title={FLAG_HELP}>Flags</th
                  ><th>Has</th><th>Down</th><th>Up</th><th>Received</th><th>Sent</th></tr
                ></thead
              >
              <tbody>
                {#each d.peers as p (p.addr)}
                  <tr>
                    <td class="flag-col"><Flag code={p.country} /></td>
                    <td class="l mono">{p.addr}</td>
                    <td class="l clip">{p.client || '–'}</td>
                    <td class="l mono muted" title={FLAG_HELP}>{p.flags}</td>
                    <td class="mono">{pct(p.progress)}</td>
                    <td class="mono down">{rate(p.down)}</td>
                    <td class="mono up">{rate(p.up)}</td>
                    <td class="mono muted">{bytes(p.downloaded)}</td>
                    <td class="mono muted">{bytes(p.uploaded)}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {/if}
        {:else if view.drawerTab === 'pieces'}
          <PieceMap pieces={d.pieces} total={d.info.pieces} bind:cells />
        {:else if view.drawerTab === 'trackers'}
          {#if !d.trackers.length}
            <p class="placeholder muted">No trackers. Peers come from DHT and peer exchange.</p>
          {:else}
            <table>
              <thead
                ><tr
                  ><th class="l">Tracker</th><th class="l">Status</th><th>Seeds</th><th>Leechers</th><th>Peers</th><th
                    >Next</th
                  ></tr
                ></thead
              >
              <tbody>
                {#each d.trackers as t (t.url)}
                  <tr>
                    <td class="l mono clip" title={t.url}>{t.url}</td>
                    <td class="l clip" title={t.err}
                      >{#if t.err}<span class="danger">{t.err.split(': ').pop()}</span>{:else if t.next}<span
                          class="down">OK</span
                        >{:else}<span class="muted">–</span>{/if}</td
                    >
                    <td class="mono">{t.next && !t.err ? t.seeders : ''}</td>
                    <td class="mono">{t.next && !t.err ? t.leechers : ''}</td>
                    <td class="mono">{t.next && !t.err ? t.peers : ''}</td>
                    <td class="mono muted">{until(t.next)}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {/if}
        {:else if view.drawerTab === 'graph'}
          <div class="graph">
            <div class="legend mono">
              <span class="down">● down {rate(d.row.down) || '0 KB/s'}</span>
              <span class="up">● up {rate(d.row.up) || '0 KB/s'}</span>
            </div>
            <SpeedChart down={d.history.down} up={d.history.up} height={Math.max(80, view.drawerHeight - 150)} />
          </div>
        {/if}
      </div>

      <aside class="info">
        <dl>
          {#if d.row.category}<dt>Category</dt>
            <dd>{d.row.category}</dd>{/if}
          <dt>Size</dt>
          <dd class="mono">{d.row.hasMeta ? bytes(d.row.size) : '–'}</dd>
          <dt>Done</dt>
          <dd class="mono">{bytes(d.row.done)}</dd>
          <dt>Received</dt>
          <dd class="mono">{bytes(d.row.downloaded)}</dd>
          <dt>Sent</dt>
          <dd class="mono">{bytes(d.row.uploaded)} · {ratio(d.row.ratio)}</dd>
          <dt>Seeding</dt>
          <dd class="mono">{duration(d.info.seedingTime)}</dd>
          <dt>Pieces</dt>
          <dd class="mono">{d.info.pieces ? `${d.info.pieces} × ${bytes(d.info.pieceLength)}` : '–'}</dd>
          {#if d.info.hashFailures}<dt>Bad pieces</dt>
            <dd class="mono danger">{d.info.hashFailures}</dd>{/if}
          <dt>Added</dt>
          <dd>{date(d.row.addedAt)}</dd>
          <dt>Completed</dt>
          <dd>{date(d.row.completedAt)}</dd>
          {#if d.info.createdBy}<dt>Created by</dt>
            <dd class="clip">{d.info.createdBy}</dd>{/if}
          {#if d.info.comment}<dt>Comment</dt>
            <dd class="clip" title={d.info.comment}>{d.info.comment}</dd>{/if}
          {#if d.info.private}<dt>Private</dt>
            <dd>yes, no DHT or PEX</dd>{/if}
        </dl>
        <button class="link" title="Show in folder" onclick={() => actions.openFolder(d.row.id)}
          ><FolderOpen size={13} /><span class="clip">{d.row.saveDir}</span></button
        >
        <button class="link mono" title="Copy info hash" onclick={copyHash}
          ><Copy size={13} /><span class="clip">{d.info.infoHash}</span></button
        >
      </aside>
    {/if}
  </div>
</section>

<style>
  .drawer {
    position: relative;
    display: flex;
    flex-direction: column;
    flex-shrink: 0;
    background: var(--surface);
    border-top: 1px solid var(--border);
    animation: rise 180ms var(--ease);
  }
  @keyframes rise {
    from {
      transform: translateY(16px);
      opacity: 0;
    }
  }
  .grip {
    position: absolute;
    top: -4px;
    left: 0;
    right: 0;
    height: 8px;
    cursor: ns-resize;
    z-index: 2;
  }

  .head {
    display: flex;
    align-items: center;
    gap: var(--s4);
    height: 38px;
    padding: 0 var(--s2) 0 var(--s3);
    border-bottom: 1px solid var(--border);
  }
  .tabs {
    display: flex;
    height: 100%;
  }
  .tab {
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 0 var(--s3);
    border: 0;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .tab:hover {
    color: var(--text);
  }
  .tab[aria-selected='true'] {
    color: var(--text);
  }
  .tab[aria-selected='true']::after {
    content: '';
    position: absolute;
    left: var(--s3);
    right: var(--s3);
    bottom: -1px;
    height: 2px;
    background: var(--down);
    border-radius: 2px;
  }
  .n {
    font-size: 11px;
    color: var(--muted);
  }
  .title {
    flex: 1;
    min-width: 0;
    display: flex;
    gap: var(--s2);
    justify-content: flex-end;
    font-size: 12px;
  }
  .title .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .title .muted {
    white-space: nowrap;
  }

  .content {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: 1fr 260px;
  }
  .pane {
    min-width: 0;
    overflow: auto;
  }
  .placeholder {
    padding: var(--s6);
    margin: 0;
  }

  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
  }
  th {
    position: sticky;
    top: 0;
    z-index: 1;
    background: var(--surface);
    height: 28px;
    padding: 0 var(--s3);
    text-align: right;
    font-size: 11px;
    font-weight: 500;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--muted);
    border-bottom: 1px solid var(--border);
    white-space: nowrap;
  }
  td {
    height: 28px;
    padding: 0 var(--s3);
    text-align: right;
    white-space: nowrap;
    border-bottom: 1px solid rgb(42 43 48 / 0.5);
  }
  .l {
    text-align: left;
  }
  th:not(.l):not(.pcol),
  td:not(.l):not(.pcol) {
    width: 1%;
  }
  .clip {
    max-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  tr.skipped td:not(:last-child) {
    color: var(--muted);
  }
  tr.skipped .fill {
    background: var(--faint);
  }
  .prio {
    height: 22px;
    padding: 0 var(--s1);
    border: 1px solid transparent;
    border-radius: var(--r);
    background: transparent;
    color: var(--muted);
    font-size: 12px;
    cursor: pointer;
  }
  .prio:hover {
    border-color: var(--border);
    background: var(--raised);
  }
  .prio.high {
    color: var(--down);
  }
  tr:not(.skipped) .prio:not(.high) {
    color: var(--text);
  }
  .prio option {
    background: var(--raised);
    color: var(--text);
  }
  .choose {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s3);
    padding: var(--s2) var(--s3);
    border-bottom: 1px solid var(--border);
    background: var(--up-dim);
    font-size: 13px;
  }
  .small {
    height: 26px;
    font-size: 12px;
  }
  .play-col {
    width: 1%;
    padding: 0 var(--s2);
  }
  .play-col .icon-btn {
    width: 24px;
    height: 24px;
  }
  .flag-col {
    width: 1%;
    padding-right: 0;
  }
  td.path {
    max-width: 0;
    width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .pcol {
    width: 170px;
  }
  .mini {
    display: flex;
    align-items: center;
    gap: var(--s2);
    justify-content: flex-end;
  }
  .mini .mono {
    width: 46px;
  }
  .mini .bar {
    width: 100px;
    height: 4px;
    border-radius: 2px;
    background: var(--border);
    overflow: hidden;
  }
  .mini .fill {
    height: 100%;
    background: var(--down);
  }
  .mini .fill.full {
    background: var(--faint);
  }

  .graph {
    padding: var(--s3) var(--s4) var(--s2);
  }
  .legend {
    display: flex;
    gap: var(--s4);
    font-size: 11px;
    margin-bottom: var(--s3);
  }

  .info {
    border-left: 1px solid var(--border);
    padding: var(--s3) var(--s4);
    overflow-y: auto;
    display: grid;
    align-content: start;
    gap: var(--s2);
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 5px var(--s3);
    margin: 0 0 var(--s1);
    font-size: 12px;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    min-width: 0;
    text-align: right;
  }
  dd.clip {
    max-width: none;
    white-space: nowrap;
  }
  .link {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 4px 6px;
    margin: 0 -6px;
    border: 0;
    border-radius: var(--r);
    background: none;
    color: var(--muted);
    font-size: 11px;
    cursor: pointer;
    min-width: 0;
    text-align: left;
  }
  .link:hover {
    background: var(--raised);
    color: var(--text);
  }
  .link :global(svg) {
    flex-shrink: 0;
  }
  .link .clip {
    max-width: none;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  @media (max-width: 900px) {
    .content {
      grid-template-columns: 1fr;
    }
    .info {
      display: none;
    }
  }
</style>
