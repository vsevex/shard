<script>
  // Area (download) + line (upload) over the last `span` seconds.
  let { down = [], up = [], span = 300, height = 120, axes = true } = $props();

  const W = 600;
  let max = $derived(niceMax(Math.max(16 * 1024, ...down, ...up)));

  function niceMax(v) {
    const p = 1024 ** Math.floor(Math.log(v) / Math.log(1024));
    const steps = [1, 2, 4, 5, 8, 10, 16, 20, 32, 50, 64, 100, 128, 200, 256, 500, 512, 1000, 1024];
    const s = steps.find((s) => s * p >= v) ?? 1024;
    return s * p;
  }

  function path(series, close) {
    if (!series.length) return '';
    const off = span - series.length;
    const pts = series.map(
      (v, i) => `${(((off + i) / (span - 1)) * W).toFixed(1)},${(height - (v / max) * (height - 2)).toFixed(1)}`,
    );
    let d = 'M' + pts.join('L');
    if (close) d += `L${W},${height}L${((off / (span - 1)) * W).toFixed(1)},${height}Z`;
    return d;
  }

  function fmt(n) {
    const u = ['B/s', 'KB/s', 'MB/s', 'GB/s'];
    let i = 0;
    while (n >= 1024 && i < u.length - 1) {
      n /= 1024;
      i++;
    }
    return `${Math.round(n)} ${u[i]}`;
  }
</script>

<div class="chart" class:axes style:height="{height}px">
  <svg
    viewBox="0 0 {W} {height}"
    preserveAspectRatio="none"
    role="img"
    aria-label="Transfer speed over the last {span / 60} minutes"
  >
    {#if axes}
      {#each [0.25, 0.5, 0.75] as g}
        <line x1="0" x2={W} y1={height * g} y2={height * g} class="grid" />
      {/each}
    {/if}
    <path d={path(down, true)} class="down-area" />
    <path d={path(down, false)} class="down-line" />
    <path d={path(up, false)} class="up-line" />
  </svg>
  {#if axes}
    <span class="y-max mono">{fmt(max)}</span>
    <span class="y-mid mono" style:top="{height / 2 - 8}px">{fmt(max / 2)}</span>
    <span class="x-start mono">−{span / 60} min</span>
    <span class="x-end mono">now</span>
  {/if}
</div>

<style>
  .chart {
    position: relative;
    width: 100%;
  }
  .chart.axes {
    padding-bottom: 18px;
    box-sizing: content-box;
  }
  svg {
    display: block;
    width: 100%;
    height: 100%;
    overflow: visible;
  }
  .grid {
    stroke: var(--border);
    stroke-width: 1;
    vector-effect: non-scaling-stroke;
    stroke-dasharray: 2 4;
  }
  .down-area {
    fill: var(--down-dim);
  }
  .down-line {
    fill: none;
    stroke: var(--down);
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
    stroke-linejoin: round;
  }
  .up-line {
    fill: none;
    stroke: var(--up);
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
    stroke-linejoin: round;
  }
  span {
    position: absolute;
    font-size: 11px;
    color: var(--muted);
  }
  .y-max {
    top: -2px;
    left: 6px;
  }
  .y-mid {
    left: 6px;
  }
  .x-start {
    bottom: 0;
    left: 0;
  }
  .x-end {
    bottom: 0;
    right: 0;
  }
</style>
