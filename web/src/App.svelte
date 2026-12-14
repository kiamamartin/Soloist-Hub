<script lang="ts">
  // M0 placeholder. The real Stage view lands in M4 (docs/ui.md §4.1);
  // the empty-state copy below is already the documented one.
  const stageEmpty =
    "The stage is empty. Start something from any Spotify app.";
</script>

<main class="stage">
  <div class="spotlight" aria-hidden="true"></div>
  <h1>soloist-hub</h1>
  <p>{stageEmpty}</p>
</main>

<style>
  .stage {
    min-height: 100vh;
    display: grid;
    place-content: center;
    text-align: center;
    gap: 0.5rem;
    padding: 1rem;
  }
  .spotlight {
    width: 3rem;
    height: 3rem;
    margin: 0 auto;
    border-radius: 50%;
    background: var(--spotlight);
    opacity: 0.12;
  }
  h1 {
    margin: 0;
    font-size: 2rem;
  }
  p {
    margin: 0;
    color: var(--fg-1);
  }
</style>
