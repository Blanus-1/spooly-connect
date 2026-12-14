<!--
  Die Spulenmarke: der Ring zeigt, wie voll die Spule ist, die Mitte hat die
  Farbe des Filaments. Die Spur färbt sich gelb oder rot, wenn wenig übrig ist.
  Die Filamentfarbe ist ein Datenwert und kommt als Attribut, nicht als Klasse.
-->
<script module lang="ts">
  // Jede Marke braucht eigene Namen für ihre Verläufe und Muster.
  let zaehler = 0;
</script>

<script lang="ts">
  let {
    color,
    percent = 100,
    size = 32,
    low = 'ok',
    finish = '',
    empty = false,
  }: {
    color?: string | undefined;
    percent?: number;
    size?: number;
    low?: 'ok' | 'low' | 'crit';
    finish?: string;
    empty?: boolean;
  } = $props();

  zaehler += 1;
  const nummer = zaehler;
  const gradient = `spooly-g${nummer}`;
  const muster = `spooly-m${nummer}`;

  const fill = $derived(/^#[0-9a-f]{6}$/i.test(color ?? '') ? (color as string) : '');
  const luma = $derived.by(() => {
    if (!fill) return 0.5;
    const n = parseInt(fill.slice(1), 16);
    return (0.299 * ((n >> 16) & 255) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255)) / 255;
  });
  const strich = $derived(size < 30 ? 6.5 : size < 60 ? 5 : 4.2);
  const radius = $derived(20 - strich / 2 - 0.35);
  const mitte = $derived(20 - strich - (size < 30 ? 1.4 : 2.1));
  const loch = $derived((Math.max(2.4, size * 0.085) * 40) / size);
  const anteil = $derived(Math.max(0, Math.min(100, percent)));
  const spur = $derived(
    low === 'crit' ? 'stroke-destructive/60' : low === 'low' ? 'stroke-warning/60' : 'stroke-secondary-hovered',
  );
</script>

<svg
  width={size}
  height={size}
  viewBox="0 0 40 40"
  class="shrink-0"
  aria-hidden="true"
>
  {#if empty || !fill}
    <circle
      cx="20"
      cy="20"
      r={radius}
      fill="none"
      stroke-width="1.5"
      stroke-dasharray="3 2.5"
      class="stroke-border"
    />
    <circle cx="20" cy="20" r={loch} fill="none" stroke-width="1.5" stroke-dasharray="2 1.5" class="stroke-border" />
  {:else}
    <defs>
      <linearGradient id={gradient} x1="0" y1="0" x2="1" y2="1">
        {#if finish === 'glossy'}
          <stop offset="0" stop-color="#fff" stop-opacity=".52" />
          <stop offset=".5" stop-color="#fff" stop-opacity="0" />
        {:else if finish === 'silk'}
          <stop offset="0" stop-color="#fff" stop-opacity="0" />
          <stop offset=".3" stop-color="#fff" stop-opacity=".42" />
          <stop offset=".55" stop-color="#fff" stop-opacity="0" />
          <stop offset=".8" stop-color="#fff" stop-opacity=".3" />
          <stop offset="1" stop-color="#fff" stop-opacity="0" />
        {/if}
      </linearGradient>
      <pattern id={muster} width="5" height="5" patternUnits="userSpaceOnUse">
        {#if finish === 'transparent'}
          <rect width="2.5" height="2.5" fill="#fff" fill-opacity=".22" />
          <rect x="2.5" y="2.5" width="2.5" height="2.5" fill="#fff" fill-opacity=".22" />
        {:else}
          <circle cx="1" cy="1" r=".5" fill="#fff" fill-opacity=".9" />
          <circle cx="3.6" cy="3.2" r=".4" fill="#fff" fill-opacity=".55" />
        {/if}
      </pattern>
    </defs>
    <g transform="rotate(-90 20 20)">
      <circle cx="20" cy="20" r={radius} fill="none" stroke-width={strich} class={spur} />
      <circle
        cx="20"
        cy="20"
        r={radius}
        fill="none"
        stroke={fill}
        stroke-width={strich}
        pathLength="100"
        stroke-dasharray="{anteil} 100"
      />
    </g>
    <circle cx="20" cy="20" r={mitte} fill={fill} fill-opacity={finish === 'transparent' ? 0.5 : 1} />
    {#if finish === 'glossy' || finish === 'silk'}
      <circle cx="20" cy="20" r={mitte} fill="url(#{gradient})" />
    {:else if finish === 'transparent' || finish === 'sparkle'}
      <circle cx="20" cy="20" r={mitte} fill="url(#{muster})" />
    {/if}
    <!-- Sehr dunkle und sehr helle Farben bekommen einen Rand, damit sie sich vom Grund lösen. -->
    {#if luma < 0.22}
      <circle cx="20" cy="20" r={mitte} fill="none" stroke-width="1.2" class="hidden stroke-white/35 dark:inline" />
    {:else if luma > 0.78}
      <circle cx="20" cy="20" r={mitte} fill="none" stroke-width="1.2" class="stroke-black/40 dark:hidden" />
    {/if}
    <circle cx="20" cy="20" r={loch} class="fill-card stroke-black/30" stroke-width=".8" />
  {/if}
</svg>
