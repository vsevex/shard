<script>
  import { FileDown } from '@lucide/svelte';
</script>

<div class="overlay" aria-hidden="true">
  <div class="target">
    <FileDown size={28} strokeWidth={1.5} />
    <strong>Drop .torrent files to add them</strong>
    <span class="muted">They download to your default folder.</span>
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-items: center;
    padding: var(--s6);
    background: rgb(14 15 17 / 0.82);
    pointer-events: none;
    animation: fade 120ms var(--ease);
  }
  @keyframes fade {
    from {
      opacity: 0;
    }
  }
  .target {
    display: grid;
    justify-items: center;
    gap: var(--s2);
    width: 100%;
    height: 100%;
    align-content: center;
    border: 2px dashed rgb(95 207 177 / 0.6);
    border-radius: 14px;
    color: var(--down);
  }
  strong {
    color: var(--text);
    font-weight: 600;
    font-size: 15px;
  }
</style>
