<script>
  // RSS feeds: subscribe, browse items, and rules that download new items.
  import { Plus, RefreshCw, X, Download, Check } from '@lucide/svelte';
  import { EventsOn } from '../../wailsjs/runtime/runtime.js';
  import Modal from './Modal.svelte';
  import { view, api, toast, app, applySettings } from '../lib/store.svelte.js';
  import { bytes, date } from '../lib/format.js';

  let s = $state(null); // settings: feeds, feedRules, feedMinutes
  let feeds = $state([]); // fetched feeds
  let sel = $state(null); // selected feed URL
  let tab = $state('items');
  let newURL = $state('');
  let rule = $state(null); // rule being edited
  let ruleIndex = $state(-1);
  let matches = $state(null);
  let matchErr = $state('');
  let close = () => (view.dialog = null);

  api.GetSettings().then((v) => {
    v.feeds ??= [];
    v.feedRules ??= [];
    s = v;
    sel = v.feeds[0]?.url ?? null;
  });
  const load = () => api.Feeds().then((v) => (feeds = v ?? []));
  load();
  $effect(() => EventsOn('feeds', load));

  let current = $derived(feeds.find((f) => f.url === sel));

  async function persist() {
    try {
      await api.SaveSettings($state.snapshot(s));
      applySettings(s);
    } catch (e) {
      toast('error', String(e?.message ?? e));
    }
  }

  async function addFeed() {
    const url = newURL.trim();
    if (!/^https?:\/\//i.test(url)) return toast('error', 'Enter the feed’s http(s) address');
    if (s.feeds.some((f) => f.url === url)) return toast('error', 'Already subscribed');
    s.feeds.push({ url, enabled: true });
    newURL = '';
    sel = url;
    await persist();
    toast('info', 'Feed added; checking it now');
  }

  async function removeFeed(url) {
    s.feeds = s.feeds.filter((f) => f.url !== url);
    if (sel === url) sel = s.feeds[0]?.url ?? null;
    await persist();
  }

  async function download(item) {
    try {
      const name = await api.AddFeedItem(sel, item.guid, '');
      toast('info', 'Added: ' + name);
    } catch (e) {
      toast('error', String(e?.message ?? e));
    }
  }

  function editRule(i) {
    ruleIndex = i;
    rule =
      i < 0 ? { name: '', feed: '', include: '', exclude: '', category: '', enabled: true } : { ...s.feedRules[i] };
    matches = null;
  }

  // Preview what the rule would match in the fetched items.
  $effect(() => {
    if (!rule) return;
    const r = $state.snapshot(rule);
    const t = setTimeout(async () => {
      if (!r.include.trim()) return (matches = null);
      try {
        matches = (await api.CheckRule(r)) ?? [];
        matchErr = '';
      } catch (e) {
        matches = null;
        matchErr = String(e?.message ?? e);
      }
    }, 250);
    return () => clearTimeout(t);
  });

  async function saveRule() {
    if (!rule.include.trim()) return toast('error', 'The rule needs a pattern to match');
    if (matchErr) return toast('error', matchErr);
    rule.name = rule.name.trim() || rule.include.trim();
    if (ruleIndex < 0) s.feedRules.push({ ...rule });
    else s.feedRules[ruleIndex] = { ...rule };
    rule = null;
    await persist();
  }

  async function deleteRule(i) {
    s.feedRules.splice(i, 1);
    await persist();
  }

  const feedName = (url) => feeds.find((f) => f.url === url)?.title || url.replace(/^https?:\/\//, '');
</script>

<Modal onclose={close} label="RSS feeds" width={860}>
  {#if s}
    <div class="layout">
      <aside class="side">
        <h2 class="dialog-title">RSS</h2>
        <div class="feeds" role="listbox" aria-label="Feeds">
          {#each s.feeds as f (f.url)}
            {@const v = feeds.find((x) => x.url === f.url)}
            <div class="feed" class:on={sel === f.url}>
              <button class="pick" role="option" aria-selected={sel === f.url} onclick={() => (sel = f.url)}>
                <span class="name">{feedName(f.url)}</span>
                <span class="meta muted" class:err={v?.err}
                  >{v?.err ? 'error' : v?.items?.length ? `${v.items.length} items` : '…'}</span
                >
              </button>
              <button class="icon-btn danger" aria-label="Remove feed" onclick={() => removeFeed(f.url)}
                ><X size={14} /></button
              >
            </div>
          {:else}
            <p class="muted empty">No feeds yet.</p>
          {/each}
        </div>
        <form
          class="addfeed"
          onsubmit={(e) => {
            e.preventDefault();
            addFeed();
          }}
        >
          <input
            class="input mono"
            placeholder="https://…/rss"
            aria-label="Feed address"
            bind:value={newURL}
            spellcheck="false"
          />
          <button class="icon-btn" aria-label="Add feed"><Plus size={15} /></button>
        </form>
        <label class="field">
          <span>Check every (minutes)</span>
          <input class="input mono" type="number" min="5" step="5" bind:value={s.feedMinutes} onchange={persist} />
        </label>
      </aside>

      <section class="main">
        <div class="head">
          <div class="seg" role="tablist">
            <button
              role="tab"
              aria-selected={tab === 'items'}
              class:on={tab === 'items'}
              onclick={() => (tab = 'items')}>Items</button
            >
            <button
              role="tab"
              aria-selected={tab === 'rules'}
              class:on={tab === 'rules'}
              onclick={() => (tab = 'rules')}>Rules <span class="mono muted">{s.feedRules.length}</span></button
            >
          </div>
          <button class="btn ghost" onclick={() => api.RefreshFeeds()}><RefreshCw size={14} />Check now</button>
        </div>

        {#if tab === 'items'}
          {#if !current}
            <p class="placeholder muted">Add a feed on the left: an RSS or Atom address from your tracker.</p>
          {:else}
            {#if current.err}<p class="error">{current.err}</p>{/if}
            <div class="items">
              {#each current.items ?? [] as it (it.guid)}
                <div class="item">
                  <div class="ititle">
                    <span class="name" title={it.title}>{it.title}</span>
                    <span class="meta muted mono"
                      >{[it.size && bytes(it.size), it.published && date(it.published)]
                        .filter(Boolean)
                        .join(' · ')}</span
                    >
                  </div>
                  {#if it.added}
                    <span class="added muted"><Check size={14} />Added</span>
                  {:else}
                    <button class="btn small" onclick={() => download(it)}><Download size={14} />Download</button>
                  {/if}
                </div>
              {:else}
                <p class="placeholder muted">{current.checked ? 'This feed has no torrents.' : 'Checking…'}</p>
              {/each}
            </div>
          {/if}
        {:else if rule}
          <form
            class="rule"
            onsubmit={(e) => {
              e.preventDefault();
              saveRule();
            }}
          >
            <div class="pair">
              <label class="field"
                ><span>Name</span><input
                  class="input"
                  bind:value={rule.name}
                  placeholder="e.g. Debian releases"
                /></label
              >
              <label class="field">
                <span>Feed</span>
                <select class="input" bind:value={rule.feed}>
                  <option value="">Every feed</option>
                  {#each s.feeds as f}<option value={f.url}>{feedName(f.url)}</option>{/each}
                </select>
              </label>
            </div>
            <label class="field">
              <span>Title matches (regular expression, case-insensitive)</span>
              <input class="input mono" bind:value={rule.include} placeholder="debian.*netinst" spellcheck="false" />
            </label>
            <label class="field">
              <span>But not</span>
              <input class="input mono" bind:value={rule.exclude} placeholder="optional" spellcheck="false" />
            </label>
            <label class="field">
              <span>Category</span>
              <select class="input" bind:value={rule.category}>
                <option value="">None</option>
                {#each app.categories as c}<option value={c.name}>{c.name}</option>{/each}
              </select>
            </label>
            <p class="hint" class:error={matchErr}>
              {#if matchErr}{matchErr}{:else if matches}{matches.length} current item{matches.length === 1 ? '' : 's'} match{#if matches.length}:
                  {matches.slice(0, 3).join(' · ')}{matches.length > 3 ? ' …' : ''}{/if}{:else}<span class="muted"
                  >New items that match are downloaded automatically.</span
                >{/if}
            </p>
            <div class="actions">
              <button type="button" class="btn" onclick={() => (rule = null)}>Cancel</button>
              <button class="btn primary">Save rule</button>
            </div>
          </form>
        {:else}
          <div class="items">
            {#each s.feedRules as r, i}
              <div class="item">
                <label class="check">
                  <input type="checkbox" bind:checked={r.enabled} onchange={persist} aria-label="Enable {r.name}" />
                  <span class="ititle">
                    <span class="name">{r.name}</span>
                    <span class="meta muted mono"
                      >{r.include}{r.exclude ? ` − ${r.exclude}` : ''}{r.category ? ` → ${r.category}` : ''}</span
                    >
                  </span>
                </label>
                <div class="row">
                  <button class="btn ghost small" onclick={() => editRule(i)}>Edit</button>
                  <button class="icon-btn danger" aria-label="Delete rule {r.name}" onclick={() => deleteRule(i)}
                    ><X size={14} /></button
                  >
                </div>
              </div>
            {:else}
              <p class="placeholder muted">No rules. A rule downloads new feed items whose title matches.</p>
            {/each}
          </div>
          <div><button class="btn" onclick={() => editRule(-1)}><Plus size={14} />New rule</button></div>
        {/if}
      </section>
    </div>
    <div class="dialog-actions">
      <button class="btn" onclick={close}>Close</button>
    </div>
  {/if}
</Modal>

<style>
  .layout {
    display: grid;
    grid-template-columns: 250px 1fr;
    height: min(66vh, 580px);
  }
  .side {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr) auto auto;
    gap: var(--s3);
    padding: var(--s6) var(--s4);
    border-right: 1px solid var(--border);
    min-height: 0;
  }
  .feeds {
    overflow-y: auto;
    display: grid;
    align-content: start;
    gap: 2px;
  }
  .feed {
    display: flex;
    align-items: center;
    border-radius: var(--r);
  }
  .feed.on {
    background: var(--raised-2);
  }
  .feed:hover:not(.on) {
    background: var(--raised);
  }
  .pick {
    flex: 1;
    min-width: 0;
    display: grid;
    gap: 2px;
    padding: 6px var(--s2);
    border: 0;
    background: none;
    text-align: left;
    cursor: pointer;
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .meta {
    font-size: 11px;
  }
  .meta.err,
  .error {
    color: var(--danger);
  }
  .empty {
    margin: 0;
    font-size: 13px;
  }
  .addfeed {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .addfeed .input {
    flex: 1;
    min-width: 0;
  }
  .field {
    display: grid;
    gap: 6px;
    font-size: 12px;
    color: var(--muted);
  }
  .main {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr) auto;
    gap: var(--s3);
    padding: var(--s6);
    min-height: 0;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .seg {
    display: flex;
    gap: 2px;
    padding: 2px;
    border: 1px solid var(--border);
    border-radius: var(--r);
  }
  .seg button {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    height: 26px;
    padding: 0 var(--s3);
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .seg button.on {
    background: var(--raised-2);
    color: var(--text);
  }
  .items {
    overflow-y: auto;
    display: grid;
    align-content: start;
    border: 1px solid var(--border);
    border-radius: var(--r);
    background: var(--bg);
  }
  .item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s3);
    min-height: 44px;
    padding: var(--s1) var(--s3);
    border-bottom: 1px solid var(--border);
  }
  .item:last-child {
    border-bottom: 0;
  }
  .ititle {
    display: grid;
    gap: 2px;
    min-width: 0;
  }
  .item .check {
    min-width: 0;
  }
  .added {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: 12px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .small {
    height: 26px;
    font-size: 12px;
  }
  .placeholder {
    margin: 0;
    padding: var(--s4);
    font-size: 13px;
  }
  .rule {
    display: grid;
    align-content: start;
    gap: var(--s3);
    overflow-y: auto;
  }
  .pair {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--s3);
  }
  .hint {
    margin: 0;
    font-size: 12px;
    overflow-wrap: anywhere;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--s2);
  }
</style>
