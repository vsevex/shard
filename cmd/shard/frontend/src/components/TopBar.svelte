<script>
  import { Plus, Search, Settings, ArrowDown, ArrowUp, Link, FileUp, Rss } from '@lucide/svelte';
  import Logo from './Logo.svelte';
  import SpeedChart from './SpeedChart.svelte';
  import { app, view, FILTERS, actions } from '../lib/store.svelte.js';
  import { rateAlways } from '../lib/format.js';

  let { searchInput = $bindable() } = $props();
  let addOpen = $state(false);

  let counts = $derived(Object.fromEntries(FILTERS.map((f) => [f.id, app.torrents.filter(f.test).length])));

  function addMenuKey(e) {
    if (e.key === 'Escape') addOpen = false;
  }
</script>

<svelte:window onclick={() => (addOpen = false)} />

<header class="bar">
  <div class="brand">
    <Logo size={18} />
    <span class="word">shard</span>
  </div>

  <nav class="filters" aria-label="Filter torrents">
    {#each FILTERS as f}
      {#if f.id !== 'error' || counts.error > 0}
        <button
          class="chip"
          class:on={view.filter === f.id}
          class:err={f.id === 'error'}
          aria-pressed={view.filter === f.id}
          onclick={() => (view.filter = f.id)}
        >
          {f.label}
          <span class="count mono">{counts[f.id]}</span>
        </button>
      {/if}
    {/each}
  </nav>

  {#if app.categories.length}
    <select class="input catsel" bind:value={view.category} aria-label="Category">
      <option value={null}>All categories</option>
      <option value="">Uncategorized</option>
      {#each app.categories as c}
        <option value={c.name}>{c.name}</option>
      {/each}
    </select>
  {/if}

  <label class="search">
    <Search size={14} />
    <input
      bind:this={searchInput}
      bind:value={view.search}
      placeholder="Filter by name"
      spellcheck="false"
      aria-label="Filter by name"
      onkeydown={(e) => e.key === 'Escape' && ((view.search = ''), e.currentTarget.blur())}
    />
    <kbd>/</kbd>
  </label>

  <div class="speeds" title="Total speed, last 60 seconds">
    <div class="spark">
      <SpeedChart
        down={app.history.down.slice(-60)}
        up={app.history.up.slice(-60)}
        span={60}
        height={22}
        axes={false}
      />
    </div>
    <div class="rates mono">
      <span class="down"><ArrowDown size={12} strokeWidth={2.5} />{rateAlways(app.down)}</span>
      <span class="up"><ArrowUp size={12} strokeWidth={2.5} />{rateAlways(app.up)}</span>
    </div>
  </div>

  <div class="add" onkeydown={addMenuKey} role="presentation">
    <button
      class="btn primary"
      onclick={(e) => {
        e.stopPropagation();
        addOpen = !addOpen;
      }}
      aria-haspopup="menu"
      aria-expanded={addOpen}
    >
      <Plus size={15} strokeWidth={2.5} /> Add
    </button>
    {#if addOpen}
      <div class="menu" role="menu">
        <button role="menuitem" onclick={() => actions.openFiles()}
          ><FileUp size={14} /> Torrent file… <kbd>Ctrl O</kbd></button
        >
        <button role="menuitem" onclick={() => (view.dialog = 'magnet')}
          ><Link size={14} /> Magnet link… <kbd>Ctrl V</kbd></button
        >
        <button role="menuitem" onclick={() => (view.dialog = 'rss')}><Rss size={14} /> RSS feeds…</button>
      </div>
    {/if}
  </div>

  <button class="icon-btn" title="Settings (Ctrl+,)" aria-label="Settings" onclick={() => (view.dialog = 'settings')}>
    <Settings size={16} />
  </button>
</header>

<style>
  .bar {
    display: flex;
    align-items: center;
    gap: var(--s3);
    height: 48px;
    padding: 0 var(--s3) 0 var(--s4);
    background: var(--surface);
    border-bottom: 1px solid var(--border);
  }
  .brand {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-right: var(--s2);
  }
  .word {
    font-weight: 600;
    font-size: 14px;
    letter-spacing: 0.01em;
  }

  .catsel {
    height: 28px;
    padding: 0 var(--s2);
    max-width: 160px;
  }
  .filters {
    display: flex;
    gap: 2px;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 28px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r);
    background: transparent;
    color: var(--muted);
    cursor: pointer;
    transition:
      background-color 120ms var(--ease),
      color 120ms var(--ease);
  }
  .chip:hover {
    color: var(--text);
    background: var(--raised);
  }
  .chip.on {
    color: var(--text);
    background: var(--raised-2);
  }
  .chip.err {
    color: var(--danger);
  }
  .count {
    font-size: 11px;
    color: var(--muted);
  }
  .chip.on .count {
    color: var(--down);
  }

  .search {
    flex: 1;
    max-width: 320px;
    min-width: 140px;
    display: flex;
    align-items: center;
    gap: var(--s2);
    height: 30px;
    padding: 0 6px 0 10px;
    margin-left: auto;
    border: 1px solid var(--border);
    border-radius: var(--r);
    background: var(--bg);
    color: var(--muted);
    transition: border-color 120ms var(--ease);
  }
  .search:focus-within {
    border-color: var(--down);
  }
  .search input {
    flex: 1;
    min-width: 0;
    border: 0;
    background: none;
    outline: none;
    user-select: text;
  }
  .search input::placeholder {
    color: var(--muted);
  }

  .speeds {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .spark {
    width: 72px;
  }
  .rates {
    display: grid;
    font-size: 11px;
    line-height: 14px;
    min-width: 82px;
  }
  .rates span {
    display: inline-flex;
    align-items: center;
    gap: 3px;
  }

  .add {
    position: relative;
  }
  .menu {
    position: absolute;
    right: 0;
    top: 36px;
    z-index: 20;
    min-width: 210px;
    padding: var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r-lg);
    background: var(--raised);
    box-shadow: var(--shadow-pop);
  }
  .menu button {
    display: flex;
    align-items: center;
    gap: var(--s2);
    width: 100%;
    height: 32px;
    padding: 0 var(--s2);
    border: 0;
    border-radius: var(--r);
    background: none;
    cursor: pointer;
    text-align: left;
  }
  .menu button:hover {
    background: var(--raised-2);
  }
  .menu kbd {
    margin-left: auto;
  }

  @media (max-width: 980px) {
    .spark {
      display: none;
    }
  }
  @media (max-width: 860px) {
    .count {
      display: none;
    }
  }
</style>
