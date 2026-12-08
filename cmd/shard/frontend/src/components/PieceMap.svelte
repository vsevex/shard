<script>
  // Each cell summarizes a run of pieces: 0–200 = share verified, 255 = in flight.
  let { pieces = [], total = 0, cells = $bindable(0) } = $props();

  const CELL = 8,
    GAP = 2;
  let canvas = $state();
  let w = $state(0),
    h = $state(0);

  let cols = $derived(Math.max(1, Math.floor((w + GAP) / (CELL + GAP))));
  let rows = $derived(Math.max(1, Math.floor((h + GAP) / (CELL + GAP))));
  $effect(() => {
    cells = total ? Math.min(total, cols * rows) : 0;
  });

  let have = $derived(pieces.reduce((n, c) => n + (c === 255 ? 0 : c), 0));
  let pending = $derived(pieces.filter((c) => c === 255).length);

  $effect(() => {
    if (!canvas) return;
    const dpr = window.devicePixelRatio || 1;
    const usedRows = Math.ceil(pieces.length / cols) || 1;
    canvas.width = cols * (CELL + GAP) * dpr;
    canvas.height = usedRows * (CELL + GAP) * dpr;
    canvas.style.width = cols * (CELL + GAP) + 'px';
    canvas.style.height = usedRows * (CELL + GAP) + 'px';
    const ctx = canvas.getContext('2d');
    ctx.scale(dpr, dpr);
    pieces.forEach((c, i) => {
      const x = (i % cols) * (CELL + GAP),
        y = Math.floor(i / cols) * (CELL + GAP);
      if (c === 255) ctx.fillStyle = '#e6a457';
      else if (c === 0) ctx.fillStyle = '#24252a';
      else ctx.fillStyle = `rgb(95 207 177 / ${(0.3 + (0.7 * c) / 200).toFixed(2)})`;
      ctx.beginPath();
      ctx.roundRect(x, y, CELL, CELL, 2);
      ctx.fill();
    });
  });
</script>

<div class="wrap">
  <div class="legend">
    <span><i class="sw have"></i>verified</span>
    <span><i class="sw part"></i>partly</span>
    <span><i class="sw pend"></i>downloading</span>
    <span><i class="sw none"></i>missing</span>
    <span class="mono muted right">
      {#if total && pieces.length}
        {total} pieces{pieces.length < total ? ` · 1 cell ≈ ${Math.round(total / pieces.length)}` : ''}{pending
          ? ` · ${pending} in flight`
          : ''}
      {/if}
    </span>
  </div>
  <div class="grid" bind:clientWidth={w} bind:clientHeight={h}>
    {#if !total}
      <p class="muted">Piece map appears once metadata has arrived.</p>
    {:else}
      <canvas
        bind:this={canvas}
        aria-label="Piece map: {Math.round((have / 200 / Math.max(1, pieces.length)) * 100)}% verified"
      ></canvas>
    {/if}
  </div>
</div>

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    height: 100%;
    padding: var(--s3) var(--s4);
    gap: var(--s3);
  }
  .legend {
    display: flex;
    gap: var(--s4);
    font-size: 11px;
    color: var(--muted);
    align-items: center;
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .right {
    margin-left: auto;
  }
  .sw {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 2px;
  }
  .have {
    background: #5fcfb1;
  }
  .part {
    background: rgb(95 207 177 / 0.45);
  }
  .pend {
    background: #e6a457;
  }
  .none {
    background: #24252a;
  }
  .grid {
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }
  canvas {
    display: block;
  }
  p {
    margin: 0;
  }
</style>
