<script>
  // Country flag for an ISO 3166 code, with the country name as tooltip.
  import * as flags from 'country-flag-icons/string/3x2';

  let { code } = $props();
  const names = new Intl.DisplayNames(['en'], { type: 'region' });
  let svg = $derived(code ? flags[code] : null);
  let name = $derived.by(() => {
    try {
      return code ? names.of(code) : '';
    } catch {
      return code;
    }
  });
</script>

{#if svg}
  <span class="flag" title={name} role="img" aria-label={name}>{@html svg}</span>
{:else if code}
  <span class="code mono" title={name}>{code}</span>
{/if}

<style>
  .flag {
    display: inline-flex;
    width: 18px;
    height: 12px;
    border-radius: 2px;
    overflow: hidden;
    vertical-align: middle;
    box-shadow: 0 0 0 1px rgb(255 255 255 / 0.08);
  }
  .flag :global(svg) {
    width: 100%;
    height: 100%;
  }
  .code {
    font-size: 11px;
    color: var(--muted);
  }
</style>
