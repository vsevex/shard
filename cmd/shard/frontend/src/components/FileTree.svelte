<script>
  // Folder tree of a torrent's files with tri-state checkboxes.
  import { ChevronRight, Folder, File } from '@lucide/svelte';
  import { bytes } from '../lib/format.js';

  /** files: [{ path, size }]; checked: bool per file (bindable). */
  let { files, checked = $bindable(), filter = '' } = $props();

  // Build the tree once per file list.
  let root = $derived.by(() => {
    const top = { name: '', path: '', dirs: new Map(), files: [], all: [], size: 0 };
    files.forEach((f, i) => {
      const parts = f.path.split('/');
      let node = top;
      node.all.push(i);
      node.size += f.size;
      for (let d = 0; d < parts.length - 1; d++) {
        const path = parts.slice(0, d + 1).join('/');
        if (!node.dirs.has(parts[d]))
          node.dirs.set(parts[d], { name: parts[d], path, dirs: new Map(), files: [], all: [], size: 0 });
        node = node.dirs.get(parts[d]);
        node.all.push(i);
        node.size += f.size;
      }
      node.files.push(i);
    });
    return top;
  });

  // Small torrents open fully; big ones show the first two levels.
  let open = $state(new Set());
  $effect(() => {
    const big = files.length > 150;
    const s = new Set();
    (function walk(n, depth) {
      for (const d of n.dirs.values()) {
        if (!big || depth < 2) s.add(d.path);
        walk(d, depth + 1);
      }
    })(root, 0);
    open = s;
  });

  function toggleOpen(path) {
    const s = new Set(open);
    s.has(path) ? s.delete(path) : s.add(path);
    open = s;
  }

  function stateOf(n) {
    let on = 0;
    for (const i of n.all) if (checked[i]) on++;
    return on === 0 ? 'none' : on === n.all.length ? 'all' : 'some';
  }

  function setAll(idx, v) {
    const c = [...checked];
    for (const i of idx) c[i] = v;
    checked = c;
  }

  let q = $derived(filter.trim().toLowerCase());
  let matches = $derived(q ? files.map((f, i) => i).filter((i) => files[i].path.toLowerCase().includes(q)) : []);

  const dirsOf = (n) => [...n.dirs.values()].sort((a, b) => a.name.localeCompare(b.name));
  const baseName = (p) => p.slice(p.lastIndexOf('/') + 1);
</script>

{#snippet fileRow(i, depth, showPath)}
  <label class="row" style:--depth={depth}>
    <span class="chev"></span>
    <input type="checkbox" checked={checked[i]} onchange={(e) => setAll([i], e.currentTarget.checked)} />
    <File size={14} class="ico" />
    <span class="name" title={files[i].path}>
      {#if showPath && files[i].path.includes('/')}<span class="muted"
          >{files[i].path.slice(0, files[i].path.lastIndexOf('/') + 1)}</span
        >{/if}{baseName(files[i].path)}
    </span>
    <span class="size mono" class:off={!checked[i]}>{bytes(files[i].size)}</span>
  </label>
{/snippet}

{#snippet dir(n, depth)}
  {@const st = stateOf(n)}
  {@const isOpen = open.has(n.path)}
  <div class="row" style:--depth={depth}>
    <button
      type="button"
      class="chev"
      class:open={isOpen}
      aria-label="{isOpen ? 'Collapse' : 'Expand'} {n.name}"
      aria-expanded={isOpen}
      onclick={() => toggleOpen(n.path)}><ChevronRight size={14} /></button
    >
    <input
      type="checkbox"
      aria-label="Download {n.name}"
      checked={st === 'all'}
      indeterminate={st === 'some'}
      onchange={(e) => setAll(n.all, e.currentTarget.checked)}
    />
    <Folder size={14} class="ico dir" />
    <button type="button" class="name link" title={n.path} onclick={() => toggleOpen(n.path)}>{n.name}</button>
    <span class="size mono" class:off={st === 'none'}>{bytes(n.size)}</span>
  </div>
  {#if isOpen}
    {#each dirsOf(n) as d (d.path)}{@render dir(d, depth + 1)}{/each}
    {#each n.files as i (i)}{@render fileRow(i, depth + 1, false)}{/each}
  {/if}
{/snippet}

<div class="tree" role="group" aria-label="Files">
  {#if q}
    {#each matches as i (i)}{@render fileRow(i, 0, true)}{:else}<p class="none muted">
        No file matches “{filter}”.
      </p>{/each}
  {:else}
    {#each dirsOf(root) as d (d.path)}{@render dir(d, 0)}{/each}
    {#each root.files as i (i)}{@render fileRow(i, 0, false)}{/each}
  {/if}
</div>

<style>
  .tree {
    overflow: auto;
    min-height: 0;
    padding: var(--s1) 0;
  }
  .row {
    display: flex;
    align-items: center;
    gap: var(--s2);
    height: 28px;
    padding: 0 var(--s3) 0 calc(var(--s2) + var(--depth) * 18px);
    font-size: 13px;
    cursor: pointer;
  }
  .row:hover {
    background: var(--raised);
  }
  .chev {
    display: grid;
    place-items: center;
    flex: none;
    width: 18px;
    height: 18px;
    padding: 0;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .chev :global(svg) {
    transition: transform 120ms var(--ease);
  }
  .chev.open :global(svg) {
    transform: rotate(90deg);
  }
  .row input {
    flex: none;
    margin: 0;
    width: 15px;
    height: 15px;
    accent-color: var(--down);
  }
  .row :global(.ico) {
    flex: none;
    color: var(--muted);
  }
  .row :global(.ico.dir) {
    color: var(--up);
  }
  .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: left;
  }
  .link {
    padding: 0;
    border: 0;
    background: none;
    font: inherit;
    color: inherit;
    cursor: pointer;
  }
  .size {
    flex: none;
    font-size: 12px;
    color: var(--text);
  }
  .size.off {
    color: var(--muted);
    text-decoration: line-through;
  }
  .none {
    padding: var(--s3);
    margin: 0;
    font-size: 13px;
  }
</style>
