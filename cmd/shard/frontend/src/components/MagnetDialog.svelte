<script>
  import Modal from './Modal.svelte';
  import { view, actions, toast } from '../lib/store.svelte.js';

  let text = $state('');
  let count = $derived((text.match(/magnet:\?[^\s"'<>]+/gi) ?? []).length);
  let close = () => (view.dialog = null);

  async function add() {
    if (!count) return toast('error', 'No magnet link found');
    const t = text;
    close();
    await actions.addMagnets(t);
  }
</script>

<Modal onclose={close} label="Add magnet links" width={520}>
  <div class="dialog-body">
    <h2 class="dialog-title">Add magnet links</h2>
    <!-- svelte-ignore a11y_autofocus -->
    <textarea
      class="input mono"
      rows="4"
      bind:value={text}
      autofocus
      spellcheck="false"
      placeholder="magnet:?xt=urn:btih:…  (one or more, any separator)"
      aria-label="Magnet links"
      onkeydown={(e) => e.key === 'Enter' && e.ctrlKey && add()}
    ></textarea>
    <p class="hint muted">
      {count
        ? `${count} link${count > 1 ? 's' : ''} found`
        : 'Tip: Ctrl+V anywhere in the window adds copied magnet links directly.'}
    </p>
  </div>
  <div class="dialog-actions">
    <button class="btn" onclick={close}>Cancel</button>
    <button class="btn primary" disabled={!count} onclick={add}>Add{count > 1 ? ` ${count}` : ''}</button>
  </div>
</Modal>

<style>
  textarea {
    width: 100%;
    font-size: 12px;
    word-break: break-all;
  }
  .hint {
    margin: 0;
    font-size: 12px;
  }
</style>
