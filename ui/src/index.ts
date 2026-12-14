// Der Einstieg des Bündels: Connect ruft die Funktion auf, die hier exportiert
// wird, und gibt ihr das Host-Objekt. Jeder Eintrag unten steht auch unter
// ui.contributes in module.yaml, sonst lehnt Connect das Modul ab.
import { defineModule } from '@prusa/connect-ui/slots';

import { holdDaten } from './daten.svelte';
import DeviceTab from './device-tab.svelte';
import { holdHost } from './host';
import JobCell from './job-cell.svelte';
import SettingsPane from './settings-pane.svelte';
import SpoolyPage from './spooly-page.svelte';
import './styles.css';
import TakeoverPage from './takeover-page.svelte';

export default defineModule((host) => {
  holdHost(host);
  holdDaten(host);

  host.register.page('spooly', SpoolyPage);
  host.register.page('uebernahme', TakeoverPage);
  host.register.settings('connect', SettingsPane);
  host.register.deviceTab('spooly', DeviceTab);
  host.register.jobColumn('grams', JobCell);
});
