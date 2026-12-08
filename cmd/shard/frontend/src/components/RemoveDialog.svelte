<script>
  import Modal from './Modal.svelte';
  import { app, view, actions } from '../lib/store.svelte.js';

  let ids = [...view.selected];
  let ts = app.torrents.filter((t) => ids.includes(t.id));
  let close = () => (view.dialog = null);

  async function confirm() {
    close();
    await actions.remove(ids, view.removeData);
  }
</script>

<Modal onclose={close} label="Remove torrents">
  <form
    class="dialog-body"
    method="dialog"
    onsubmit={(e) => {
      e.preventDefault();
      confirm();
    }}
  >
    <h2 class="dialog-title">Remove {ts.length === 1 ? 'torrent' : `${ts.length} torrents`}?</h2>
    {#if ts.length === 1}
      <p class="name">{ts[0].name}</p>
    {:else}
      <ul>
        {#each ts.slice(0, 5) as t}<li>{t.name}</li>{/each}{#if ts.length > 5}<li class="muted">
            and {ts.length - 5} more
          </li>{/if}
      </ul>
    {/if}
    <label class="check">
      <input type="checkbox" bind:checked={view.removeData} />
      <span>Also delete the downloaded files</span>
    </label>
    {#if view.removeData}<p class="warn danger">Files are deleted permanently, not moved to the Recycle Bin.</p>{/if}
  </form>
  <div class="dialog-actions">
    <!-- svelte-ignore a11y_autofocus -->
    <button class="btn" onclick={close} autofocus>Cancel</button>
    <button class="btn" class:danger={view.removeData} class:primary={!view.removeData} onclick={confirm}>
      {view.removeData ? 'Remove and delete' : 'Remove'}
    </button>
  </div>
</Modal>

<style>
  .name,
  ul {
    margin: 0;
    overflow-wrap: anywhere;
    color: var(--muted);
  }
  ul {
    padding-left: var(--s4);
    display: grid;
    gap: 2px;
  }
  .check {
    display: flex;
    gap: var(--s2);
    align-items: center;
    cursor: pointer;
  }
  .check input {
    accent-color: var(--danger);
    width: 15px;
    height: 15px;
    margin: 0;
  }
  .warn {
    margin: 0;
    font-size: 12px;
  }
</style>
