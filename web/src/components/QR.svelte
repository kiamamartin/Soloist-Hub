<script lang="ts">
  import { create } from "qrcode";

  let { text, label }: { text: string; label: string } = $props();

  // Drawn as one SVG path: no data: image and no {@html}.
  const code = $derived.by(() => {
    const { modules } = create(text);
    let path = "";
    for (let y = 0; y < modules.size; y++)
      for (let x = 0; x < modules.size; x++)
        if (modules.get(y, x)) path += `M${x} ${y}h1v1h-1z`;
    return { path, size: modules.size };
  });
</script>

<svg
  viewBox="-3 -3 {code.size + 6} {code.size + 6}"
  role="img"
  aria-label={label}
  shape-rendering="crispEdges"
>
  <rect x="-3" y="-3" width="100%" height="100%" fill="#fff" />
  <path d={code.path} fill="#000" />
</svg>

<style>
  svg {
    width: 200px;
    max-width: 100%;
    border-radius: 12px;
  }
</style>
