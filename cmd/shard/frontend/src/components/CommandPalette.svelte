<script>
  // Ctrl+K: run any command or jump to a torrent by typing part of its name.
  import { Search } from '@lucide/svelte';
  import { app, view, actions, FILTERS } from '../lib/store.svelte.js';
  import { stateLabel } from '../lib/format.js';

  let q = $state('');
  let active = $state(0);
  let input = $state();
  let list = $state();

  const close = () => (view.palette = false);
  const sel = () => [...view.selected];

  let commands = $derived([
    { label: 'Add torrent file…', hint: 'Ctrl O', run: () => actions.openFiles() },
    { label: 'Add magnet link…', run: () => (view.dialog = 'magnet') },
    { label: 'RSS feeds…', run: () => (view.dialog = 'rss') },
    { label: 'Settings…', run: () => (view.dialog = 'settings') },
    {
      label: app.altManual ? 'Turn off alternative speed limits' : 'Turn on alternative speed limits',
      run: () => actions.toggleAltSpeed(),
    },
    { label: 'Pause all', run: () => actions.pause(app.torrents.map((t) => t.id)) },
    { label: 'Resume all', run: () => actions.resume(app.torrents.map((t) => t.id)) },
    ...(view.selected.length
      ? [
          { label: 'Pause selected', hint: 'Space', run: () => actions.pause(sel()) },
          { label: 'Resume selected', run: () => actions.resume(sel()) },
          { label: 'Verify selected', run: () => actions.recheck(sel()) },
          { label: 'Move selected to…', run: () => actions.moveTo(sel()) },
          ...app.categories.map((c) => ({
            label: `Set category: ${c.name}`,
            run: () => actions.setCategory(sel(), c.name),
          })),
          { label: 'Remove selected…', hint: 'Del', run: () => ((view.removeData = false), (view.dialog = 'remove')) },
        ]
      : []),
    ...FILTERS.map((f) => ({ label: `Show: ${f.label}`, run: () => ((view.filter = f.id), (view.category = null)) })),
    ...app.categories.map((c) => ({ label: `Show category: ${c.name}`, run: () => (view.category = c.name) })),
  ]);

  // Commands first, then torrents; every word typed must appear.
  let results = $derived.by(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    const hit = (s) => words.every((w) => s.toLowerCase().includes(w));
    const cmds = commands.filter((c) => hit(c.label)).map((c) => ({ ...c, kind: 'command' }));
    const ts = words.length
      ? app.torrents
          .filter((t) => hit(t.name))
          .slice(0, 30)
          .map((t) => ({
            kind: 'torrent',
            label: t.name,
            hint: stateLabel(t),
            run: () => {
              view.filter = 'all';
              view.category = null;
              view.search = '';
              view.selected = [t.id];
              view.focus = t.id;
            },
          }))
      : [];
    return [...cmds, ...ts];
  });

  $effect(() => {
    q;
    active = 0;
  });
  $effect(() => input?.focus());
  $effect(() => {
    list?.querySelector(`[data-i="${active}"]`)?.scrollIntoView({ block: 'nearest' });
  });

  function run(r) {
    close();
    r?.run();
  }

  function key(e) {
    if (e.key === 'ArrowDown') active = Math.min(active + 1, results.length - 1);
    else if (e.key === 'ArrowUp') active = Math.max(active - 1, 0);
    else if (e.key === 'Enter') run(results[active]);
    else if (e.key === 'Escape') close();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<div class="scrim" role="presentation" onpointerdown={(e) => e.target === e.currentTarget && close()}>
  <div class="palette" role="dialog" aria-label="Command palette">
    <label class="search">
      <Search size={16} />
      <input
        bind:this={input}
        bind:value={q}
        onkeydown={key}
        placeholder="Type a command or a torrent name"
        spellcheck="false"
        aria-label="Command or torrent"
        aria-controls="palette-results"
        aria-activedescendant="palette-{active}"
      />
    </label>
    <div class="results" id="palette-results" role="listbox" bind:this={list}>
      {#each results as r, i}
        <button
          id="palette-{i}"
          data-i={i}
          role="option"
          aria-selected={i === active}
          class:on={i === active}
          onpointermove={() => (active = i)}
          onclick={() => run(r)}
        >
          <span class="kind label">{r.kind === 'torrent' ? 'Torrent' : 'Command'}</span>
          <span class="name">{r.label}</span>
          {#if r.hint}<span class="hint muted">{r.hint}</span>{/if}
        </button>
      {:else}
        <p class="none muted">Nothing matches “{q}”.</p>
      {/each}
    </div>
  </div>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: 40;
    display: grid;
    justify-items: center;
    align-items: start;
    padding-top: 12vh;
    background: rgb(0 0 0 / 0.35);
  }
  .palette {
    width: min(600px, 92vw);
    border: 1px solid var(--border);
    border-radius: var(--r-lg);
    background: var(--surface);
    box-shadow: var(--shadow-modal);
    overflow: hidden;
    animation: dialog-in 140ms var(--ease);
  }
  .search {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: 0 var(--s4);
    border-bottom: 1px solid var(--border);
    color: var(--muted);
  }
  .search input {
    flex: 1;
    height: 46px;
    border: 0;
    outline: none;
    background: none;
    font-size: 14px;
  }
  .results {
    max-height: 50vh;
    overflow-y: auto;
    padding: var(--s1);
  }
  .results button {
    display: flex;
    align-items: center;
    gap: var(--s3);
    width: 100%;
    height: 36px;
    padding: 0 var(--s3);
    border: 0;
    border-radius: var(--r);
    background: none;
    text-align: left;
    cursor: pointer;
  }
  .results button.on {
    background: var(--raised-2);
  }
  .kind {
    flex: none;
    width: 64px;
  }
  .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .hint {
    flex: none;
    font-size: 12px;
  }
  .none {
    margin: 0;
    padding: var(--s3);
    font-size: 13px;
  }
</style>
