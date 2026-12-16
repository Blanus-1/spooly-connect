<!--
  Die Seite "Spooly": alle Spulen mit Suche, Rest und Ort, der Hinweis auf die
  Übernahme aus Materials und die Wege nach Spooly für alles Tiefere.
-->
<script lang="ts">
  import { describeFault } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Button,
    Card,
    CardContent,
    EmptyState,
    FaultAlert,
    ListingSearch,
    PageHeader,
    Skeleton,
  } from '@prusa/connect-ui/primitives';

  import type { Spool } from './api';
  import { heldDaten } from './daten.svelte';
  import { isLowLevel, matches } from './format';
  import { heldHost } from './host';
  import ExtLink from './ext-link.svelte';
  import Icon from './icon.svelte';
  import { slotLabel } from './slot-label';
  import { spoolyHref } from './spooly-link';
  import SpoolRow from './spool-row.svelte';

  const host = heldHost();
  const t = host.t;
  const daten = heldDaten();

  let query = $state('');

  $effect(() => daten.status.poll(15_000));
  $effect(() => daten.placement.poll(15_000));
  $effect(() => {
    void daten.spools.load();
  });

  const paired = $derived(daten.status.value?.state === 'paired');
  const spools = $derived(daten.spools.value?.spools ?? []);

  // Gibt es Materials mit Spulen darin, zeigen wir den Hinweis. Dafür liest
  // nur der Prozess hier, an Spooly geht nichts, bevor jemand die Übernahme
  // öffnet. Nach einer Übernahme merkt sich die Seite das und schweigt.
  $effect(() => {
    if (!paired) return;
    void daten.materials.load();
  });
  const inMaterials = $derived(daten.materials.value?.available ? daten.materials.value.spools.length : 0);
  // Erst nach dem Laden des Speichers entscheiden, sonst blitzt das Angebot nach einer Übernahme kurz auf
  const offer = $derived(inMaterials > 0 && host.store.loaded && host.store.get('takeover-done') === undefined);

  // In welchem Drucker eine Spule steckt.
  const stuck = $derived.by(() => {
    const out = new Map<string, string>();
    for (const p of daten.placement.value?.printers ?? []) {
      for (const s of p.slots) {
        if (s.spool) out.set(s.spool.id, t('page.inPrinter', { where: `${p.name}, ${slotLabel(t, p, s.nr)}` }));
      }
    }

    return out;
  });

  const list = $derived(
    spools.filter((s) => matches(s, query)).toSorted((a, b) => (b.number ?? 0) - (a.number ?? 0)),
  );
  const lowCount = $derived(spools.filter((s) => isLowLevel(s.fill_level)).length);

  const meta = (s: Spool): string =>
    [s.material, s.brand, stuck.get(s.id) ?? (s.location || t('page.noLocation'))]
      .filter(Boolean)
      .join(' · ');

  const more = $derived([
    { path: '/stats', title: t('page.more.stats'), text: t('page.more.statsText') },
    { path: '/maintenance', title: t('page.more.maintenance'), text: t('page.more.maintenanceText') },
    { path: '/labels', title: t('page.more.labels'), text: t('page.more.labelsText') },
    { path: '/orders', title: t('page.more.orders'), text: t('page.more.ordersText') },
  ]);
</script>

{#snippet takeoverLink({ props }: { props: Record<string, unknown> })}
  <a {...props} href={host.pageHref('uebernahme')}>{t('page.takeoverButton')}</a>
{/snippet}

<div class="flex flex-col gap-5">
  <PageHeader title="Spooly">
    {#snippet actions()}
      <ExtLink href={spoolyHref(daten, '/inventory')}>{t('common.openInSpooly')}</ExtLink>
    {/snippet}
  </PageHeader>

  {#if daten.status.value && !paired}
    <Alert variant="info">
      <Icon name="info" />
      <AlertTitle>{t('reach.unpaired.title')}</AlertTitle>
      <AlertDescription>{t('reach.unpaired.text')}</AlertDescription>
    </Alert>
  {/if}

  {#if offer}
    <Alert variant="info">
      <Icon name="info" />
      <AlertTitle>{t('page.takeoverTitle', { count: inMaterials })}</AlertTitle>
      <AlertDescription>
        <span class="flex flex-col gap-2">
          {t('page.takeoverText')}
          <span><Button child={takeoverLink} /></span>
        </span>
      </AlertDescription>
    </Alert>
  {/if}

  {#if daten.spools.fault}
    <FaultAlert fault={describeFault(daten.spools.fault)} />
  {/if}

  {#if daten.spools.value === undefined && !daten.spools.fault && paired}
    <Skeleton class="h-48 w-full" />
  {:else if daten.spools.value !== undefined && spools.length === 0}
    <Card>
      <CardContent>
        <EmptyState heading={t('page.emptyTitle')} headingLevel="h2" description={t('page.emptyText')}>
          {#snippet action()}
            <div class="flex flex-wrap justify-center gap-2">
              {#if inMaterials > 0}<Button child={takeoverLink} />{/if}
              <ExtLink href={spoolyHref(daten, '/inventory')}>{t('page.createInSpooly')}</ExtLink>
            </div>
          {/snippet}
        </EmptyState>
      </CardContent>
    </Card>
  {:else if spools.length > 0}
    <Card>
      <CardContent class="flex flex-col gap-3 pt-6">
        <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
          <span class="text-2xl font-semibold tabular-nums">
            {t('page.spoolCount', { count: spools.length })}
          </span>
          {#if lowCount > 0}
            <span class="text-sm text-muted-foreground">{t('page.lowCount', { count: lowCount })}</span>
          {/if}
          <ListingSearch
            class="ms-auto w-full sm:max-w-sm"
            label={t('page.search')}
            placeholder={t('page.searchPlaceholder')}
            value={query}
            onValue={(value: string) => (query = value)}
          />
        </div>
        <div>
          {#each list as s (s.id)}
            <SpoolRow
              spool={s}
              meta={meta(s)}
              href={spoolyHref(daten, `/inventory/${encodeURIComponent(s.id)}`)}
            />
          {:else}
            <p class="py-6 text-center text-sm text-muted-foreground">{t('page.none')}</p>
          {/each}
        </div>
      </CardContent>
    </Card>
  {/if}

  <section class="flex flex-col gap-2">
    <h2 class="text-sm font-semibold">{t('page.more.title')}</h2>
    <div>
      {#each more as item (item.path)}
        <a
          href={spoolyHref(daten, item.path)}
          target="_blank"
          rel="noreferrer"
          class="flex items-center gap-3 border-b border-border px-2 py-2.5 outline-none last:border-b-0 hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset pointer-coarse:min-h-touch-target"
        >
          <span class="flex min-w-0 flex-1 flex-col gap-0.5">
            <span class="text-sm font-medium">{item.title}</span>
            <span class="text-xs text-muted-foreground">{item.text}</span>
          </span>
          <Icon name="ext" class="size-4 text-muted-foreground" />
        </a>
      {/each}
    </div>
  </section>
</div>
