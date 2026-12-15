<script lang="ts">
  let { size = 24 }: { size?: number } = $props();
</script>

<!-- The spot over the stage -->
<svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
  <circle cx="12" cy="9.5" r="5" fill="var(--spotlight)" />
  <path
    d="M3 20h18"
    stroke="currentColor"
    stroke-width="2"
    stroke-linecap="round"
  />
</svg>
