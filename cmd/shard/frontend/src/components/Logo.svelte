<script>
  let { size = 18 } = $props();
</script>

<!-- A faceted shard: two teal facets (download) and one amber facet (upload). -->
<svg width={size} height={size} viewBox="0 0 32 32" aria-hidden="true">
  <polygon points="16,2 5,14 15,16" fill="#8fe3cc" />
  <polygon points="16,2 27,11 15,16" fill="#e6a457" />
  <polygon points="5,14 15,16 27,11 18,30" fill="#5fcfb1" />
</svg>
