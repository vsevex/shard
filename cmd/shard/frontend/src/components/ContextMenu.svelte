<script>
  import {
    Pause,
    Play,
    RefreshCw,
    FolderOpen,
    Link,
    Trash2,
    FileX,
    ListChecks,
    FolderInput,
    Tag,
    Check,
  } from '@lucide/svelte';
  import { app, view, actions } from '../lib/store.svelte.js';

  let menu = $state();
  let ids = $derived([...view.selected]);
  let ts = $derived(app.torrents.filter((t) => ids.includes(t.id)));
  let anyRunning = $derived(ts.some((t) => t.state !== 'paused' && t.state !== 'error'));
  let anyStopped = $derived(ts.some((t) => t.state === 'paused' || t.state === 'error'));
  let one = $derived(ts.length === 1 ? ts[0] : null);

  // Keep the menu inside the window.
  let pos = $derived.by(() => {
    const W = 220,
      H = 300 + (app.categories.length ? 30 * (app.categories.length + 2) : 0);
    return {
      x: Math.min(view.menu.x, window.innerWidth - W - 8),
      y: Math.min(view.menu.y, window.innerHeight - H - 8),
    };
  });

  $effect(() => menu?.querySelector('button')?.focus());

  function run(f) {
    view.menu = null;
    f();
  }
  function key(e) {
    const items = [...menu.querySelectorAll('button')];
    const i = items.indexOf(document.activeElement);
    if (e.key === 'Escape') view.menu = null;
    else if (e.key === 'ArrowDown') items[(i + 1) % items.length].focus();
    else if (e.key === 'ArrowUp') items[(i - 1 + items.length) % items.length].focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<svelte:window
  onpointerdown={(e) => !menu?.contains(e.target) && (view.menu = null)}
  onblur={() => (view.menu = null)}
/>

<div
  class="menu"
  role="menu"
  tabindex="-1"
  bind:this={menu}
  style:left="{pos.x}px"
  style:top="{pos.y}px"
  onkeydown={key}
>
  {#if ts.length > 1}<div class="hdr label">{ts.length} torrents</div>{/if}
  {#if anyStopped}<button role="menuitem" onclick={() => run(() => actions.resume(ids))}
      ><Play size={14} />Resume<kbd>Space</kbd></button
    >{/if}
  {#if anyRunning}<button role="menuitem" onclick={() => run(() => actions.pause(ids))}
      ><Pause size={14} />Pause<kbd>Space</kbd></button
    >{/if}
  <button role="menuitem" onclick={() => run(() => actions.recheck(ids))}><RefreshCw size={14} />Verify files</button>
  {#if one}
    <hr />
    {#if one.needsFiles}<button role="menuitem" onclick={() => run(() => actions.chooseFiles(one.id))}
        ><ListChecks size={14} />Choose files…</button
      >{/if}
    <button role="menuitem" onclick={() => run(() => actions.openFolder(one.id))}
      ><FolderOpen size={14} />Show in folder<kbd>Enter</kbd></button
    >
    <button role="menuitem" onclick={() => run(() => actions.copyMagnet(one.id))}
      ><Link size={14} />Copy magnet link</button
    >
  {/if}
  <button role="menuitem" onclick={() => run(() => actions.moveTo(ids))}><FolderInput size={14} />Move to…</button>
  {#if app.categories.length}
    <hr />
    <div class="hdr label">Category</div>
    {#each [{ name: '' }, ...app.categories] as c}
      <button role="menuitem" onclick={() => run(() => actions.setCategory(ids, c.name))}
        >{#if ts.every((t) => t.category === c.name)}<Check size={14} />{:else}<Tag size={14} />{/if}{c.name ||
          'None'}</button
      >
    {/each}
  {/if}
  <hr />
  <button
    role="menuitem"
    onclick={() =>
      run(() => {
        view.removeData = false;
        view.dialog = 'remove';
      })}><Trash2 size={14} />Remove<kbd>Del</kbd></button
  >
  <button
    role="menuitem"
    class="danger"
    onclick={() =>
      run(() => {
        view.removeData = true;
        view.dialog = 'remove';
      })}><FileX size={14} />Remove and delete files</button
  >
</div>

<style>
  .menu {
    position: fixed;
    z-index: 30;
    min-width: 220px;
    padding: var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r-lg);
    background: var(--raised);
    box-shadow: var(--shadow-pop);
    outline: none;
  }
  .hdr {
    padding: 6px var(--s2) 4px;
  }
  button {
    display: flex;
    align-items: center;
    gap: var(--s2);
    width: 100%;
    height: 30px;
    padding: 0 var(--s2);
    border: 0;
    border-radius: var(--r);
    background: none;
    text-align: left;
    cursor: pointer;
    outline: none;
  }
  button:hover,
  button:focus-visible {
    background: var(--raised-2);
  }
  button.danger {
    color: var(--danger);
  }
  kbd {
    margin-left: auto;
  }
  hr {
    border: 0;
    border-top: 1px solid var(--border);
    margin: var(--s1) 0;
  }
</style>
