<script>
  import {
    ArrowDown,
    ArrowUp,
    Pause,
    Play,
    Check,
    RefreshCw,
    Magnet,
    TriangleAlert,
    FolderOpen,
    Trash2,
    ChevronUp,
    ChevronDown,
  } from '@lucide/svelte';
  import { app, view, actions } from '../lib/store.svelte.js';
  import { bytes, rate, pct, eta, ratio, stateLabel } from '../lib/format.js';

  let { rows, empty } = $props();

  const COLS = [
    { key: 'name', label: 'Name', align: 'left' },
    { key: 'size', label: 'Size' },
    { key: 'progress', label: 'Done' },
    { key: 'down', label: 'Down' },
    { key: 'up', label: 'Up' },
    { key: 'eta', label: 'ETA' },
    { key: 'peers', label: 'Peers' },
    { key: 'ratio', label: 'Ratio' },
  ];

  function sortBy(key) {
    if (view.sort.key === key) view.sort.dir = -view.sort.dir;
    else view.sort = { key, dir: key === 'name' ? 1 : -1 };
  }

  function select(e, t) {
    const ids = rows.map((r) => r.id);
    if (e.shiftKey && view.anchor && ids.includes(view.anchor)) {
      const [a, b] = [ids.indexOf(view.anchor), ids.indexOf(t.id)].sort((x, y) => x - y);
      view.selected = ids.slice(a, b + 1);
    } else if (e.ctrlKey || e.metaKey) {
      view.selected = view.selected.includes(t.id) ? view.selected.filter((x) => x !== t.id) : [...view.selected, t.id];
      view.anchor = t.id;
    } else {
      view.selected = [t.id];
      view.anchor = t.id;
    }
    view.focus = view.selected.includes(t.id) ? t.id : (view.selected[0] ?? null);
  }

  function context(e, t) {
    e.preventDefault();
    if (!view.selected.includes(t.id)) {
      view.selected = [t.id];
      view.anchor = t.id;
    }
    view.focus = t.id;
    view.menu = { x: e.clientX, y: e.clientY };
  }

  function tone(t) {
    if (t.state === 'error') return 'danger';
    if (t.state === 'seeding') return 'up';
    if (t.state === 'paused' || t.state === 'checking' || t.state === 'metadata') return 'idle';
    if (t.completedAt) return 'up';
    return 'down';
  }

  let selectedSet = $derived(new Set(view.selected));
</script>

<div class="list" role="grid" aria-label="Torrents" aria-multiselectable="true" aria-rowcount={rows.length}>
  <div class="row head" role="row">
    <span></span>
    {#each COLS as c}
      <button
        class="th"
        class:left={c.align === 'left'}
        role="columnheader"
        aria-sort={view.sort.key === c.key ? (view.sort.dir > 0 ? 'ascending' : 'descending') : 'none'}
        onclick={() => sortBy(c.key)}
      >
        {c.label}
        {#if view.sort.key === c.key}
          {#if view.sort.dir > 0}<ChevronUp size={12} />{:else}<ChevronDown size={12} />{/if}
        {/if}
      </button>
    {/each}
  </div>

  <div class="body">
    {#if !app.loaded}
      {#each Array(4) as _, i}
        <div class="row skeleton" style:opacity={1 - i * 0.22}><span></span><span class="bone"></span></div>
      {/each}
    {:else}
      {#each rows as t (t.id)}
        {@const sel = selectedSet.has(t.id)}
        {@const k = tone(t)}
        <div
          class="row item tone-{k}"
          class:sel
          class:focus={view.focus === t.id}
          role="row"
          aria-selected={sel}
          tabindex="-1"
          onclick={(e) => select(e, t)}
          ondblclick={() => actions.openFolder(t.id)}
          oncontextmenu={(e) => context(e, t)}
          onkeydown={() => {}}
        >
          <span class="glyph" title={stateLabel(t)}>
            {#if t.state === 'error'}<TriangleAlert size={14} />
            {:else if t.state === 'checking'}<RefreshCw size={14} class="spin" />
            {:else if t.state === 'metadata'}<Magnet size={14} />
            {:else if t.state === 'paused'}{#if t.completedAt}<Check size={14} />{:else}<Pause size={14} />{/if}
            {:else if t.state === 'seeding'}<ArrowUp size={14} />
            {:else}<ArrowDown size={14} />{/if}
          </span>

          <div class="name-cell">
            <div class="name-line">
              <span class="name" title={t.name}>{t.name}</span>
              {#if t.category}<span class="cat">{t.category}</span>{/if}
              <span class="sub">
                {#if t.state === 'error'}<span class="danger">{t.err}</span>
                {:else if t.state === 'metadata'}fetching metadata · {t.peers} peers
                {:else if t.state === 'checking'}checking {pct(t.progress)}
                {:else if t.state === 'paused' && t.finished}finished · seed limit reached
                {:else if t.state === 'paused'}paused{/if}
              </span>
              <span class="acts">
                <button
                  class="icon-btn"
                  title={t.state === 'paused' || t.state === 'error' ? 'Resume' : 'Pause'}
                  aria-label="Pause or resume"
                  onclick={(e) => {
                    e.stopPropagation();
                    actions.toggle([t.id]);
                  }}
                >
                  {#if t.state === 'paused' || t.state === 'error'}<Play size={14} />{:else}<Pause size={14} />{/if}
                </button>
                <button
                  class="icon-btn"
                  title="Show in folder"
                  aria-label="Show in folder"
                  onclick={(e) => {
                    e.stopPropagation();
                    actions.openFolder(t.id);
                  }}><FolderOpen size={14} /></button
                >
                <button
                  class="icon-btn danger"
                  title="Remove"
                  aria-label="Remove"
                  onclick={(e) => {
                    e.stopPropagation();
                    view.selected = [t.id];
                    view.focus = t.id;
                    view.removeData = false;
                    view.dialog = 'remove';
                  }}><Trash2 size={14} /></button
                >
              </span>
            </div>
            <div class="bar"><div class="fill" style:transform="scaleX({t.progress.toFixed(4)})"></div></div>
          </div>

          <span class="num mono">{t.hasMeta ? bytes(t.size) : '–'}</span>
          <span class="num mono"
            >{t.hasMeta ? pct(t.state === 'checking' ? t.done / (t.size || 1) : t.progress) : ''}</span
          >
          <span class="num mono down">{rate(t.down)}</span>
          <span class="num mono up">{rate(t.up)}</span>
          <span class="num mono muted">{eta(t.eta)}</span>
          <span class="num mono muted">{t.peers || t.knownPeers ? `${t.peers}/${t.knownPeers}` : ''}</span>
          <span class="num mono" class:muted={t.ratio < 1}>{ratio(t.ratio)}</span>
        </div>
      {:else}
        {@render empty?.()}
      {/each}
    {/if}
  </div>
</div>

<style>
  .list {
    display: flex;
    flex-direction: column;
    min-height: 0;
    flex: 1;
  }
  .row {
    display: grid;
    grid-template-columns: 36px minmax(200px, 1fr) 76px 60px 84px 84px 72px 64px 52px;
    align-items: center;
    column-gap: var(--s2);
    padding-right: var(--s4);
  }
  .head {
    height: 30px;
    border-bottom: 1px solid var(--border);
    background: var(--bg);
  }
  .th {
    display: inline-flex;
    align-items: center;
    justify-content: flex-end;
    gap: 2px;
    height: 100%;
    padding: 0;
    border: 0;
    background: none;
    font-size: 11px;
    font-weight: 500;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--muted);
    cursor: pointer;
  }
  .th:hover {
    color: var(--text);
  }
  .th.left {
    justify-content: flex-start;
  }

  .body {
    overflow-y: auto;
    flex: 1;
    min-height: 0;
  }

  .item {
    height: 44px;
    position: relative;
    border-bottom: 1px solid rgb(42 43 48 / 0.5);
    transition: background-color 100ms var(--ease);
  }
  .item:hover {
    background: var(--surface);
  }
  .item:focus-visible {
    outline: none;
  }
  .item.sel {
    background: var(--raised);
  }
  .item.sel::before {
    content: '';
    position: absolute;
    left: 0;
    top: 6px;
    bottom: 6px;
    width: 2px;
    border-radius: 2px;
    background: var(--down);
  }

  .glyph {
    display: grid;
    place-items: center;
    color: var(--muted);
  }
  .tone-down .glyph {
    color: var(--down);
  }
  .tone-up .glyph {
    color: var(--up);
  }
  .tone-danger .glyph {
    color: var(--danger);
  }
  .glyph :global(.spin) {
    animation: spin 1.4s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .name-cell {
    min-width: 0;
    display: grid;
    gap: 5px;
  }
  .name-line {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
    min-width: 0;
    height: 18px;
  }
  .cat {
    flex: none;
    padding: 1px 6px;
    border: 1px solid var(--border);
    border-radius: 4px;
    color: var(--muted);
    font-size: 11px;
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .tone-idle .name {
    color: var(--muted);
  }
  .sub {
    font-size: 12px;
    color: var(--muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    flex-shrink: 1;
    min-width: 0;
  }

  .acts {
    display: none;
    margin-left: auto;
    gap: 2px;
    align-self: center;
    flex-shrink: 0;
  }
  .acts .icon-btn {
    width: 24px;
    height: 24px;
  }
  .item:hover .acts {
    display: inline-flex;
  }

  .bar {
    height: 2px;
    border-radius: 2px;
    background: var(--border);
    overflow: hidden;
  }
  .fill {
    height: 100%;
    background: var(--down);
    transform-origin: left;
    transition: transform 300ms linear;
  }
  .tone-up .fill {
    background: var(--up);
  }
  .tone-idle .fill {
    background: var(--faint);
  }
  .tone-danger .fill {
    background: var(--danger);
  }

  .num {
    text-align: right;
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
  }

  .skeleton {
    height: 44px;
  }
  .bone {
    height: 10px;
    width: 60%;
    border-radius: 4px;
    background: var(--raised);
  }

  @media (max-width: 980px) {
    .row {
      grid-template-columns: 36px minmax(180px, 1fr) 70px 56px 80px 80px 64px;
    }
    .row > :nth-child(8),
    .row > :nth-child(9) {
      display: none;
    }
  }
</style>
