<script>
  // Native <dialog>: focus trap, Esc and backdrop come from the platform.
  let { onclose, width = 440, children, label } = $props();
  let dlg = $state();
  $effect(() => {
    dlg.showModal();
  });
</script>

<dialog
  bind:this={dlg}
  aria-label={label}
  style:width="{width}px"
  {onclose}
  onpointerdown={(e) => e.target === dlg && dlg.close()}
>
  {@render children()}
</dialog>
