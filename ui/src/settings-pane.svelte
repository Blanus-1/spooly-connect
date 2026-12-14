<!--
  Einstellungen › Erweiterungen › Spooly: verbinden, Code bestätigen, Status
  und Trennen. Der Code kommt nur aus der Antwort auf "Verbinden", der Status
  verrät ihn nicht.
-->
<script lang="ts">
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Button,
    ConfirmDialog,
    CopyButton,
    KeyValueList,
    SettingsPane,
    Spinner,
  } from '@prusa/connect-ui/primitives';
  import {
    describeFault,
    formatList,
    formatNumber,
    formatRelative,
  } from '@prusa/connect-ui/i18n';
  import QRCode from 'qrcode';

  import type { Status } from './api';
  import { heldDaten } from './daten.svelte';
    import { heldHost } from './host';
  import ExtLink from './ext-link.svelte';
  import Icon from './icon.svelte';
  import { spoolyHref } from './spooly-link';

  const t = heldHost().t;
  const daten = heldDaten();

  const status = $derived(daten.status.value);
  const account = $derived(daten.account.value);
  let shown = $state.raw<Status | undefined>(undefined);
  let busy = $state(false);
  let fault = $state.raw<unknown>(undefined);
  let qr = $state('');
  let now = $state(Date.now());

  // Solange ein Code wartet, fragen wir öfter nach, sonst gelegentlich.
  $effect(() => {
    const ms = daten.status.value?.state === 'waiting' ? 3000 : 10000;

    return daten.status.poll(ms);
  });

  // Das Konto lesen wir erst, wenn gekoppelt ist.
  $effect(() => {
    if (status?.state === 'paired') void daten.account.load();
  });

  // Seite neu geöffnet, während ein Code wartet: den Code holt dieselbe Route
  // noch einmal, sie legt dabei keinen zweiten an.
  $effect(() => {
    if (status?.state === 'waiting' && shown?.code === undefined) {
      void daten.routes.pair().then((s) => (shown = s), () => undefined);
    }
    if (status && status.state !== 'waiting') shown = undefined;
  });

  $effect(() => {
    const link = shown?.code_url;
    if (!link) {
      qr = '';

      return;
    }
    let current = true;
    void QRCode.toString(link, {
      type: 'svg',
      margin: 1,
      errorCorrectionLevel: 'M',
    }).then((svg) => {
      if (current) qr = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
    });

    return () => {
      current = false;
    };
  });

  $effect(() => {
    if (status?.state !== 'waiting') return;
    const timer = setInterval(() => (now = Date.now()), 1000);

    return () => clearInterval(timer);
  });

  const left = $derived(
    shown?.code_until ? Math.max(0, shown.code_until - Math.floor(now / 1000)) : 0,
  );
  const clock = $derived(
    `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`,
  );

  const act = async (run: () => Promise<Status>): Promise<void> => {
    busy = true;
    fault = undefined;
    try {
      const next = await run();
      shown = next.state === 'waiting' ? next : undefined;
      daten.status.value = next;
    } catch (thrown) {
      fault = thrown;
    } finally {
      busy = false;
    }
  };

  const ago = (unix: number): string => {
    const s = Math.round(unix - Date.now() / 1000);
    if (Math.abs(s) < 60) return formatRelative(s, 'second');
    if (Math.abs(s) < 3600) return formatRelative(Math.round(s / 60), 'minute');
    if (Math.abs(s) < 86400) return formatRelative(Math.round(s / 3600), 'hour');

    return formatRelative(Math.round(s / 86400), 'day');
  };

  const rows = $derived.by(() => {
    if (!status) return [];
    const names = status.printers.map((p) => p.name);

    return [
      {
        id: 'account',
        label: t('settings.account'),
        value: account
          ? `${account.email_hint} · ${t(`settings.plan.${account.plan}`)}`
          : '',
      },
      {
        id: 'printers',
        label: t('settings.printers'),
        value:
          names.length === 0
            ? ''
            : `${formatNumber(names.length)}: ${formatList(names, 'unit')}`,
      },
      {
        id: 'contact',
        label: t('settings.lastContact'),
        value: status.last_contact ? ago(status.last_contact) : '',
      },
      {
        id: 'queue',
        label: t('settings.queue'),
        value:
          status.buffer === 0
            ? t('settings.queueNone')
            : t('settings.queueCount', { count: status.buffer }),
      },
    ];
  });

  const failure = $derived(
    status?.code_error ? t(`settings.error.${status.code_error}`) : undefined,
  );
  const stale = $derived(
    status?.state === 'paired' &&
      status.printers.length > 0 &&
      status.last_contact !== undefined &&
      Date.now() / 1000 - status.last_contact > 600,
  );
  const notices = $derived(
    (status?.printers ?? []).filter((p) => p.notice !== undefined && p.notice !== ''),
  );
</script>

<div class="flex flex-col gap-4">
  {#if fault}
    {@const text = describeFault(fault)}
    <Alert variant="destructive">
      <Icon name="alert" />
      <AlertTitle>{text.title}</AlertTitle>
      {#if text.detail}<AlertDescription>{text.detail}</AlertDescription>{/if}
    </Alert>
  {/if}

  {#if status === undefined}
    {#if daten.status.fault}
      <Alert variant="destructive">
        <Icon name="alert" />
        <AlertTitle>{describeFault(daten.status.fault).title}</AlertTitle>
      </Alert>
    {:else}
      <div class="flex items-center gap-2 text-sm text-muted-foreground">
        <Spinner />
        {t('common.loading')}
      </div>
    {/if}
  {:else if status.state === 'waiting'}
    <SettingsPane title={t('settings.confirmTitle')}>
      <div
        class="flex max-w-3xl flex-col gap-3.5 px-panel-padding-mobile py-section-gap @lg/pane:px-panel-padding"
      >
        <p class="text-sm">{t('settings.codeIntro')}</p>
        {#if shown?.code}
          <div class="flex flex-wrap items-center gap-x-6 gap-y-4">
            <div class="flex items-center gap-2">
              <span
                class="text-3xl font-semibold tracking-wider tabular-nums"
                aria-label={shown.code.split('').join(' ')}>{shown.code}</span
              >
              <CopyButton value={shown.code} label={t('settings.copyCode')} />
            </div>
            {#if qr}
              <img
                src={qr}
                alt={t('settings.qrAlt')}
                class="size-32 rounded-sm bg-white"
              />
            {/if}
          </div>
          <p class="text-sm">
            {t('settings.codeWhere')}
            <ExtLink href={spoolyHref(daten, '/koppeln')}>spooly.eu/koppeln</ExtLink>
          </p>
          <p class="inline-flex items-center gap-2 text-sm text-muted-foreground">
            <Spinner />
            <span>
              {left > 0
                ? t('settings.waiting', { time: clock })
                : t('settings.expiredHint')}
            </span>
          </p>
        {:else}
          <div class="flex items-center gap-2 text-sm text-muted-foreground">
            <Spinner />
            {t('common.loading')}
          </div>
        {/if}
      </div>
      {#snippet actions()}
        <Button variant="secondary" disabled={busy} onclick={() => act(daten.routes.disconnect)}>
          {t('common.cancel')}
        </Button>
        {#if shown?.code_url}
          <Button child={link} />
        {/if}
      {/snippet}
    </SettingsPane>
  {:else if status.state === 'paired'}
    {#if status.buffer > 0 && notices.length === 0 && stale}
      <Alert variant="warning">
        <Icon name="alert" />
        <AlertTitle>{t('settings.offlineTitle')}</AlertTitle>
        <AlertDescription>
          {t('settings.offlineText', { count: status.buffer })}
        </AlertDescription>
      </Alert>
    {/if}
    {#each notices as printer (printer.name)}
      <Alert variant="info">
        <Icon name="info" />
        <AlertTitle>{printer.name}</AlertTitle>
        <AlertDescription>{printer.notice}</AlertDescription>
      </Alert>
    {/each}
    <SettingsPane title={t('settings.pairedTitle')}>
      {#snippet headerEnd()}
        <span
          class={[
            'inline-flex items-center gap-1.5 text-sm font-medium',
            stale ? 'text-warning-text dark:text-warning' : 'text-success-text',
          ]}
        >
          <span class={['size-2 rounded-full', stale ? 'bg-warning' : 'bg-success']}></span>
          {stale ? t('settings.stateStale') : t('settings.stateOk')}
        </span>
      {/snippet}
      <div
        class="flex max-w-3xl flex-col gap-3.5 px-panel-padding-mobile py-section-gap @lg/pane:px-panel-padding"
      >
        <KeyValueList {rows} />
        {#if status.buffer > 0}
          <p class="text-sm text-muted-foreground">
            {t('settings.queueHint')}
          </p>
        {/if}
        <ExtLink href={spoolyHref(daten, '/inventory')}>{t('common.openInSpooly')}</ExtLink>
      </div>
    </SettingsPane>
    <SettingsPane title={t('settings.disconnectTitle')} description={t('settings.disconnectText')}>
      {#snippet actions()}
        <ConfirmDialog
          title={t('settings.disconnectConfirmTitle')}
          description={t('settings.disconnectConfirmText')}
          confirmLabel={t('settings.disconnect')}
          onConfirm={() => act(daten.routes.disconnect)}
        >
          {#snippet trigger({ props })}
            <Button {...props} variant="destructive" disabled={busy}>
              {t('settings.disconnect')}
            </Button>
          {/snippet}
        </ConfirmDialog>
      {/snippet}
    </SettingsPane>
  {:else}
    {#if status.state === 'reconnect'}
      <Alert variant="warning">
        <Icon name="alert" />
        <AlertTitle>{t('settings.reconnectTitle')}</AlertTitle>
        <AlertDescription>{t('settings.reconnectText')}</AlertDescription>
      </Alert>
    {/if}
    {#if failure}
      <Alert variant="warning">
        <Icon name="alert" />
        <AlertDescription>{failure}</AlertDescription>
      </Alert>
    {/if}
    <SettingsPane title={t('settings.connectTitle')}>
      <div
        class="flex max-w-3xl flex-col gap-3.5 px-panel-padding-mobile py-section-gap @lg/pane:px-panel-padding"
      >
        <p class="text-sm">{t('settings.intro1')}</p>
        <p class="text-sm">{t('settings.intro2')}</p>
        <p class="text-sm text-muted-foreground">{t('settings.intro3')}</p>
        <ExtLink href={spoolyHref(daten, '/')}>{t('settings.noAccount')}</ExtLink>
      </div>
      {#snippet actions()}
        <Button pending={busy} onclick={() => act(daten.routes.pair)}>
          {t('settings.connect')}
        </Button>
      {/snippet}
    </SettingsPane>
  {/if}
</div>

{#snippet link({ props }: { props: Record<string, unknown> })}
  <a
    {...props}
    href={shown?.code_url}
    target="_blank"
    rel="noreferrer"
  >
    {t('settings.confirmInSpooly')}
    <Icon name="ext" />
  </a>
{/snippet}
