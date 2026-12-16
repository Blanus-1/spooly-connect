// Screenshots der Spooly-Oberfläche in Connect: je 1440 und 390 px, hell und
// dunkel. Läuft nur in der CI (Workflow nightly.yml) gegen den laufenden Server.
// Umgebung: CONNECT_URL, NS (Namensraum des Moduls), USER_NAME, PASS, OUT.
const fs = require('node:fs');
const path = require('node:path');
const pw = require('playwright');

const base = process.env.CONNECT_URL;
const ns = process.env.NS;
const out = process.env.OUT || 'screens';
fs.mkdirSync(out, { recursive: true });

const groessen = [
  { name: '1440', viewport: { width: 1440, height: 900 }, mobil: false },
  { name: '390', viewport: { width: 390, height: 844 }, mobil: true },
];
const themen = ['light', 'dark'];
const bericht = [];

// Alle Drucker aus der Antwort von /api/v1/devices, egal wie sie verpackt ist.
function drucker(baum, liste = []) {
  if (Array.isArray(baum)) baum.forEach((x) => drucker(x, liste));
  else if (baum && typeof baum === 'object') {
    if (baum.kind === 'printer' && baum.id) liste.push(baum);
    else Object.values(baum).forEach((x) => drucker(x, liste));
  }
  return liste;
}

async function seite(page, name, pfad, warteText) {
  const eintrag = { name, pfad, fehler: [] };
  const fehler = (m) => eintrag.fehler.push(m);
  const onConsole = (m) => m.type() === 'error' && fehler('console: ' + m.text());
  const onPage = (e) => fehler('pageerror: ' + e.message);
  page.on('console', onConsole);
  page.on('pageerror', onPage);
  try {
    await page.goto(base + pfad, { waitUntil: 'domcontentloaded' });
    if (warteText) {
      await page
        .getByText(warteText)
        .first()
        .waitFor({ timeout: 20000 })
        .catch(() => fehler('Text fehlt: ' + warteText));
    }
    // Das Bündel lädt nach und die Daten kommen vom Modul.
    await page.waitForTimeout(3000);
    eintrag.text = (await page.locator('body').innerText()).slice(0, 4000);
    await page.screenshot({ path: path.join(out, `${name}.png`) });
  } catch (e) {
    fehler('Ausnahme: ' + e.message);
  } finally {
    page.off('console', onConsole);
    page.off('pageerror', onPage);
  }
  bericht.push(eintrag);
}

(async () => {
  const browser = await pw.chromium.launch();
  for (const g of groessen) {
    for (const thema of themen) {
      const context = await browser.newContext({
        viewport: g.viewport,
        isMobile: g.mobil,
        hasTouch: g.mobil,
        colorScheme: thema,
        locale: 'en-US',
      });
      await context.addInitScript((t) => localStorage.setItem('theme', t), thema);
      const login = await context.request.post(base + '/api/v1/auth/login', {
        data: { username: process.env.USER_NAME, password: process.env.PASS },
      });
      if (!login.ok()) throw new Error('Login: ' + login.status());

      const antwort = await context.request.get(base + '/api/v1/devices');
      const liste = drucker(await antwort.json());
      const core = liste.find((d) => /core/i.test(d.model || '')) || liste[0];
      const mmu = liste.find((d) => d !== core);

      const page = await context.newPage();
      const k = `${thema}-${g.name}`;
      await seite(page, `${k}-einstellungen`, `/settings/extensions/${ns}/${ns}.connect`, /Connect(ed)? to Spooly/);
      if (core) await seite(page, `${k}-drucker-core`, `/printers/${core.id}/${ns}.spooly`, '#48');
      if (mmu) await seite(page, `${k}-drucker-mmu`, `/printers/${mmu.id}/${ns}.spooly`);
      await seite(page, `${k}-jobs`, '/jobs', 'tangle');
      await seite(page, `${k}-seite`, `/m/${ns}/spooly`, '#48');
      await context.close();
    }
  }
  await browser.close();
  fs.writeFileSync(path.join(out, 'bericht.json'), JSON.stringify(bericht, null, 2));
  const fehlend = bericht.filter((b) => !fs.existsSync(path.join(out, `${b.name}.png`)));
  if (fehlend.length) throw new Error('Ohne Screenshot: ' + fehlend.map((b) => b.name).join(', '));
  console.log(`${bericht.length} Screenshots, Meldungen bei ${bericht.filter((b) => b.fehler.length).length}`);
})().catch((e) => {
  console.error(e);
  process.exit(1);
});
