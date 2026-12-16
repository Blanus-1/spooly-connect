<!--
  Auf der Seite eines Drucks: welche Spulen Spooly dafür gebucht hat, mit den
  Gramm je Spule (gemessen, geplant laut Datei oder bisher) und mit Pro mit den
  Kosten. Kennt Spooly den Druck nicht, bleibt die Fläche leer und Connect
  blendet sie samt Titel aus.
-->
<script lang="ts">
  import { ROW_LINK, LINKED_ROW } from '@prusa/connect-ui/primitives';

  import type { JobSpool } from './api';
  import { heldDaten } from './daten.svelte';
  import { grams, money } from './format';
  import { heldHost } from './host';
  import ExtLink from './ext-link.svelte';
  import { spoolyHref } from './spooly-link';
  import SpoolMark from './spool-mark.svelte';

  let { jobId }: { jobId: string } = $props();

  const t = heldHost().t;
  const daten = heldDaten();

  $effect(() => {
    daten.jobs.want(jobId);
  });
  $effect(() => {
    void daten.account.ensure(60_000);
  });
  $effect(() => {
    void daten.status.ensure(60_000);
  });

  const job = $derived(daten.jobs.cells[jobId]);
  const spools = $derived(job?.spools ?? []);
  const plan = $derived(daten.account.value?.plan);
  const priced = $derived(plan !== undefined && plan !== 'free');
  const free = $derived(plan === 'free');
  const approx = $derived(job?.state === 'estimated' ? '≈ ' : '');

  // Solange der Druck läuft, ändert sich die Zahl.
  $effect(() => {
    if (job?.state !== 'running') return;
    const timer = setInterval(() => daten.jobs.refresh(jobId), 15_000);

    return () => clearInterval(timer);
  });

  const amount = (s: JobSpool): string => {
    const g = grams(s.grams);
    if (job?.state === 'estimated') return `≈ ${g}`;

    return job?.state === 'running' ? t('job.sofarGrams', { grams: g }) : g;
  };

  const source = (): string => {
    if (job?.state === 'estimated') return t('job.source.planned');

    return job?.state === 'running' ? t('job.source.running') : t('job.source.measured');
  };

  const meta = (s: JobSpool): string => [s.material, source()].filter(Boolean).join(' · ');

  const sumGrams = $derived(spools.reduce((a, s) => a + s.grams, 0));
  const missing = $derived(
    spools.filter((s) => (s.cost === null || s.cost === undefined) && s.number !== null),
  );
  const sumCost = $derived(spools.reduce((a, s) => a + (s.cost ?? 0), 0));
  const hasCost = $derived(spools.some((s) => s.cost !== null && s.cost !== undefined));

  const foot = $derived.by(() => {
    if (job?.state === 'estimated') return t('job.foot.planned');
    if (job?.state === 'running') return t('job.foot.running');

    return priced ? t('job.foot.measuredPro') : t('job.foot.measured');
  });

  const printHref = $derived(
    spoolyHref(
      daten,
      job?.print_id ? `/print-jobs?highlight=${encodeURIComponent(job.print_id)}` : '/print-jobs',
    ),
  );
  const link = 'text-xs font-medium text-link underline-offset-4 hover:underline';
</script>

{#if job && job.state !== 'unknown'}
  <div class="flex flex-col gap-3 py-1">
    {#if job.state === 'open'}
      <p class="text-sm">{t('job.openText')}</p>
      <div><ExtLink href={printHref}>{t('job.assign')}</ExtLink></div>
    {:else}
      <div>
        {#each spools as s, i (s.id ?? i)}
          <div
            class={[
              'flex items-center gap-3 border-b border-border px-1 py-2.5 last:border-b-0 pointer-coarse:min-h-touch-target',
              s.id && [LINKED_ROW, 'hover:bg-accent'],
            ]}
          >
            <SpoolMark color={s.color} size={28} />
            <span class="flex min-w-0 flex-1 flex-col gap-0.5">
              <span class="text-sm leading-snug font-medium wrap-anywhere">
                <svelte:element
                  this={s.id ? 'a' : 'span'}
                  href={s.id ? spoolyHref(daten, `/inventory/${encodeURIComponent(s.id)}`) : undefined}
                  target={s.id ? '_blank' : undefined}
                  rel={s.id ? 'noreferrer' : undefined}
                  class={[s.id && ROW_LINK, 'outline-none']}
                >
                  {#if s.number !== null}<span class="font-semibold text-spool-id tabular-nums"
                      >#{s.number}</span
                    >{' '}{/if}{s.title}
                </svelte:element>
              </span>
              <span class="text-xs text-muted-foreground">{meta(s)}</span>
              {#if priced && s.id && (s.cost === null || s.cost === undefined)}
                <a
                  href={spoolyHref(daten, `/inventory/${encodeURIComponent(s.id)}`)}
                  target="_blank"
                  rel="noreferrer"
                  class={['relative z-10 w-fit', link]}>{t('job.setPrice')}</a
                >
              {/if}
            </span>
            <span class="flex shrink-0 flex-col items-end text-end">
              <span class="text-base font-medium whitespace-nowrap tabular-nums">{amount(s)}</span>
              {#if priced}
                {#if s.cost !== null && s.cost !== undefined}
                  <span class="text-xs whitespace-nowrap tabular-nums text-muted-foreground"
                    >{approx}{money(s.cost, job.currency)}</span
                  >
                {:else if s.id}
                  <span class="text-xs font-semibold text-warning-text dark:text-warning"
                    >{t('job.priceMissing')}</span
                  >
                {/if}
              {/if}
            </span>
          </div>
        {/each}
        {#if spools.length > 1}
          <div class="flex items-center gap-3 border-t border-border px-1 pt-2.5">
            <span class="flex-1 text-sm font-semibold">{t('job.total')}</span>
            <span class="flex shrink-0 flex-col items-end text-end">
              <span class="text-base font-semibold whitespace-nowrap tabular-nums"
                >{approx}{grams(sumGrams)}</span
              >
              {#if priced && (hasCost || missing.length > 0)}
                <span class="text-xs whitespace-nowrap tabular-nums text-muted-foreground">
                  {#if hasCost}{approx}{money(sumCost, job.currency)}{/if}
                  {#if missing.length > 0}{t('job.without', {
                      spools: missing.map((s) => `#${s.number}`).join(', '),
                    })}{/if}
                </span>
              {/if}
            </span>
          </div>
        {/if}
      </div>

      {#if free}
        <p class="text-sm text-muted-foreground">
          {t('job.freeText')}
          <a
            href={spoolyHref(daten, '/pricing')}
            target="_blank"
            rel="noreferrer"
            class="font-medium text-link underline-offset-4 hover:underline">{t('job.tryPro')}</a
          >
        </p>
      {/if}
      <p class="text-xs text-muted-foreground">{foot}</p>
      <div><ExtLink href={printHref}>{t('job.view')}</ExtLink></div>
    {/if}
  </div>
{/if}
