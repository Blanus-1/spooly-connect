<!-- Ein Link nach spooly.eu. Connect öffnet ihn selbst im Browser. -->
<script lang="ts">
  import type { Snippet } from 'svelte';

  import Icon from './icon.svelte';

  let { href, children }: { href: string; children: Snippet } = $props();
</script>

<a
  {href}
  target="_blank"
  rel="noreferrer"
  class="inline-flex items-center gap-1.5 rounded-sm text-sm font-medium text-link underline-offset-4 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-touch-target"
>
  {@render children()}
  <Icon name="ext" class="size-3.5" />
</a>
