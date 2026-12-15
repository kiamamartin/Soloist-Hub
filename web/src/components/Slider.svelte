<script lang="ts">
  // A native range input dressed as a quiet bar.
  let {
    value,
    max,
    label,
    text,
    step = 1,
    tick,
    disabled = false,
    oninput,
    onchange,
  }: {
    value: number;
    max: number;
    label: string;
    text: string;
    step?: number;
    /** Marks a limit on the bar */
    tick?: number | undefined;
    disabled?: boolean;
    oninput?: (v: number) => void;
    onchange?: (v: number) => void;
  } = $props();

  const percent = (v: number) => `${max > 0 ? (v / max) * 100 : 0}%`;
</script>

<div class="slider" style:--at={percent(value)}>
  <input
    type="range"
    min="0"
    {max}
    {step}
    {value}
    {disabled}
    aria-label={label}
    aria-valuetext={text}
    oninput={(e) => oninput?.(e.currentTarget.valueAsNumber)}
    onchange={(e) => onchange?.(e.currentTarget.valueAsNumber)}
  />
  {#if tick !== undefined && tick < max}
    <span class="tick" style:left={percent(tick)} title="Limit: {tick}"></span>
  {/if}
</div>

<style>
  .slider {
    position: relative;
    flex: 1;
    min-width: 0;
    height: 28px;
  }
  input {
    appearance: none;
    position: absolute;
    inset: 0;
    margin: 0;
    padding: 0;
    width: 100%;
    min-height: 0;
    height: 28px;
    border: 0;
    border-radius: 8px;
    background: none;
    cursor: pointer;
  }
  input:disabled {
    cursor: default;
    opacity: 0.6;
  }
  input::-webkit-slider-runnable-track {
    height: 7px;
    border-radius: 4px;
    background: linear-gradient(
      to right,
      var(--fg-0) var(--at),
      rgb(255 255 255 / 0.25) var(--at)
    );
  }
  input::-moz-range-track {
    height: 7px;
    border-radius: 4px;
    background: rgb(255 255 255 / 0.25);
  }
  input::-moz-range-progress {
    height: 7px;
    border-radius: 4px;
    background: var(--fg-0);
  }
  input::-webkit-slider-thumb {
    appearance: none;
    width: 15px;
    height: 15px;
    margin-top: -4px;
    border-radius: 50%;
    background: var(--fg-0);
    box-shadow: 0 1px 4px rgb(0 0 0 / 0.5);
    opacity: 0;
    transition: opacity 0.15s;
  }
  input::-moz-range-thumb {
    width: 15px;
    height: 15px;
    border: 0;
    border-radius: 50%;
    background: var(--fg-0);
    opacity: 0;
  }
  .slider:hover input:enabled::-webkit-slider-thumb,
  input:focus-visible::-webkit-slider-thumb {
    opacity: 1;
  }
  .slider:hover input:enabled::-moz-range-thumb,
  input:focus-visible::-moz-range-thumb {
    opacity: 1;
  }
  .tick {
    position: absolute;
    top: 6px;
    width: 2px;
    height: 16px;
    border-radius: 1px;
    background: var(--spotlight);
    pointer-events: none;
  }
</style>
