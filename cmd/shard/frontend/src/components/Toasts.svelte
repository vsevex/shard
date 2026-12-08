<script>
  import { CircleCheck, Info, TriangleAlert, X } from '@lucide/svelte';
  import { toasts } from '../lib/store.svelte.js';
</script>

<div class="stack" role="status" aria-live="polite">
  {#each toasts as t (t.id)}
    <div class="toast {t.kind}">
      {#if t.kind === 'error'}<TriangleAlert size={15} />{:else if t.kind === 'done'}<CircleCheck
          size={15}
        />{:else}<Info size={15} />{/if}
      <span class="text">{t.text}</span>
      <button class="icon-btn" aria-label="Dismiss" onclick={() => toasts.splice(toasts.indexOf(t), 1)}
        ><X size={13} /></button
      >
    </div>
  {/each}
</div>

<style>
  .stack {
    position: fixed;
    right: var(--s4);
    bottom: 40px;
    z-index: 40;
    display: grid;
    gap: var(--s2);
    width: 340px;
    pointer-events: none;
  }
  .toast {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s2) var(--s2) var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r-lg);
    background: var(--raised);
    box-shadow: var(--shadow-pop);
    pointer-events: auto;
    animation: in 160ms var(--ease);
  }
  @keyframes in {
    from {
      opacity: 0;
      transform: translateY(4px);
    }
  }
  .toast :global(svg:first-child) {
    flex-shrink: 0;
    color: var(--muted);
  }
  .toast.done :global(svg:first-child) {
    color: var(--down);
  }
  .toast.error {
    border-color: rgb(229 100 106 / 0.4);
  }
  .toast.error :global(svg:first-child) {
    color: var(--danger);
  }
  .text {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
    font-size: 12px;
  }
  .icon-btn {
    width: 22px;
    height: 22px;
  }
</style>
