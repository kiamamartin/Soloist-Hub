<script lang="ts">
  import { toasts } from "../lib/toast.svelte";
</script>

<div class="toasts" role="status" aria-live="polite">
  {#each toasts.list as toast (toast.id)}
    <p class:bad={toast.bad}>{toast.text}</p>
  {/each}
</div>

<style>
  .toasts {
    position: fixed;
    z-index: 20;
    top: 16px;
    left: 50%;
    translate: -50% 0;
    display: grid;
    gap: 8px;
    width: max-content;
    max-width: calc(100vw - 32px);
    pointer-events: none;
  }
  p {
    padding: 10px 18px;
    border: 1px solid var(--hairline);
    border-radius: 22px;
    background: rgb(40 40 45 / 0.95);
    font-weight: 600;
    text-align: center;
    animation: drop 0.25s var(--ease);
  }
  .bad {
    border-color: var(--danger);
  }
  @keyframes drop {
    from {
      opacity: 0;
      transform: translateY(-12px);
    }
  }
</style>
