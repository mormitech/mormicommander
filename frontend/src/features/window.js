// The window and the app: quit (Alt+F4, asks while files are still being copied), minimize, maximize, About, website,
// text size, panels side by side or on top of each other.

import { command } from '../core/registry.js';
import { addKeyHandler } from '../core/keyboard.js';
import { go, on as onGo, errText } from '../core/go.js';
import { messageDialog } from '../core/dialogs.js';
import { syncSplitter, applySplit } from '../core/splitter.js';

const SITE = 'https://github.com/mormitech/mormicommander';

command({
  name: 'cm_Exit', menuKey: true, label: 'Quit',
  run: async (app) => {
    const busy = await go.Jobs.Running().catch(() => false);
    if (busy) {
      const b = await messageDialog({ Title: 'Quit mormiCommander?', Message: 'Files are still being copied, moved or deleted. Quit anyway? The job stops where it is.', Buttons: ['Quit', 'Cancel'], DefaultButton: 'Cancel', Kind: 'quit' });
      if (b !== 'Quit') return false;
    }
    await app.flushSession?.().catch(() => {}); // (the last change of the session is still waiting a moment: #131)
    await go.App.Quit();
    return true;
  },
});
command({ name: 'cm_Minimize', label: 'Minimize', run: () => go.App.Minimize() });
command({ name: 'cm_Maximize', label: 'Maximize', run: () => go.App.ToggleMaximize() });
command({ name: 'cm_Restore', label: 'Restore window size', run: () => go.App.ToggleMaximize() });
command({ name: 'cm_About', label: 'About mormiCommander', run: () => go.App.ShowAbout() });
command({ name: 'cm_VisitHomepage', label: 'Website', run: () => go.App.OpenURL(SITE) });
command({ name: 'cm_ReportProblem', label: 'Report a problem', run: () => go.App.OpenURL(`${SITE}/issues`) });
// Check for updates (F-454): only when the user chooses it, the app asks GitHub for the latest release (Go:
// feature_update.go; nothing goes online by itself, the zero-network rule). A newer version is downloaded, checked
// against the release's checksums and installed only on a second choice; the app then quits and the new version starts.
let updating = false;
const RELEASES = `${SITE}/releases/latest`;
const updateDialog = (o) => messageDialog({ Title: 'Check for updates', Kind: 'check-updates', ...o });
async function offerPage(message, page = RELEASES) {
  const b = await updateDialog({ Message: message, Buttons: ['Open the releases page', 'Close'], DefaultButton: 'Close' });
  if (b === 'Open the releases page') go.App.OpenURL(page);
}
export async function checkForUpdates(app) {
  if (updating) return false;
  app.flash?.('Checking for updates…');
  let info;
  try {
    info = await go.Updater.Check();
  } catch (e) {
    await offerPage(`Could not check for updates: ${errText(e)}`);
    return false;
  }
  if (!info) return false;
  if (!info.Newer) {
    await updateDialog({ Message: `mormiCommander ${info.Current} is the latest version.`, Buttons: ['OK'] });
    return true;
  }
  const page = info.Page || RELEASES;
  const avail = `mormiCommander ${info.Latest} is available (you have ${info.Current}).`;
  if (!info.CanInstall) {
    await offerPage(`${avail}\n${info.Why} Download it from the releases page.`, page);
    return true;
  }
  const b = await updateDialog({
    Title: 'Update available',
    Message: `${avail}\nDownload and install it now? mormiCommander quits and starts again with the new version.`,
    Buttons: ['Install and restart', 'Release notes', 'Not now'], DefaultButton: 'Install and restart', CancelButton: 'Not now',
  });
  if (b === 'Release notes') go.App.OpenURL(page);
  if (b !== 'Install and restart') return true;
  if (await go.Jobs.Running().catch(() => false)) {
    await updateDialog({ Message: 'Files are still being copied, moved or deleted. Install the update when they are done.', Buttons: ['OK'] });
    return false;
  }
  updating = true;
  const off = onGo('update-progress', (done, total) => app.flash?.(total > 0
    ? `Downloading the update… ${Math.floor((done * 100) / total)}%`
    : `Downloading the update… ${(done / 1048576).toFixed(1)} MB`));
  try {
    await go.Updater.Install();
  } catch (e) {
    off();
    updating = false;
    await offerPage(`The update could not be installed: ${errText(e)}`, page);
    return false;
  }
  off();
  app.flash?.('Restarting with the new version…');
  await app.flushSession?.().catch(() => {});
  await go.App.Quit();
  return true;
}
command({ name: 'cm_CheckForUpdates', label: 'Check for updates', run: (app) => checkForUpdates(app) });

// Text size: the font of the panels, saved (F-101). The row height follows it.
// nextFontSize is the panel font size one step larger (d = 1) or smaller (d = -1), kept between 10 and 22 pixels.
export function nextFontSize(cur, d) {
  return Math.max(10, Math.min(22, (Number(cur) || 13) + d));
}
function zoom(app, d) {
  const px = nextFontSize(app.setting('fontSize', 13), d);
  app.setSetting('fontSize', px);
  applyFont(app, px);
}
function applyFont(app, px) {
  const root = document.documentElement.style;
  root.setProperty('--font', `${px}px -apple-system, "Segoe UI", system-ui, sans-serif`);
  root.setProperty('--mono', `${px - 1}px ui-monospace, "SF Mono", Menlo, Consolas, monospace`);
  root.setProperty('--row-h', `${Math.round(px * 1.55)}px`);
  for (const p of app.panels) { p.measure(); p.render(); p.ensureVisible(); }
}
command({ name: 'cm_ZoomIn', label: 'Larger text', run: (app) => zoom(app, 1) });
command({ name: 'cm_ZoomOut', label: 'Smaller text', run: (app) => zoom(app, -1) });

command({
  name: 'cm_HorizontalPanels', menuKey: true, label: 'Panels on top of each other', checked: () => document.getElementById('panels').classList.contains('horizontal'),
  run: (app) => {
    const on = document.getElementById('panels').classList.toggle('horizontal');
    app.setSetting('horizontal', on);
    syncSplitter();
    for (const p of app.panels) p.renderRows();
  },
});

// Panel sizes by command (F-009): cm_50Percent … cm_80Percent give the left (or top) panel that share, cm_20Percent …
// cm_40Percent the other way round. cm_100Percent shows the active panel alone, the whole width; again (or making the
// hidden panel active, with Tab) brings both back at the share they had.
function setShare(app, r) {
  endSolo(app);
  applySplit(r);
  app.saveSession();
  return true;
}
for (const n of [20, 30, 40, 50, 60, 70, 80]) {
  command({ name: `cm_${n}Percent`, label: `Panel sizes ${n}/${100 - n}`, checked: (app) => !solo && Math.abs((app.split ?? 0.5) - n / 100) < 0.005, run: (app) => setShare(app, n / 100) });
}
let solo = null; // the panel shown alone by cm_100Percent
function endSolo(app) {
  if (!solo) return;
  solo = null;
  document.getElementById('panels').classList.remove('mc-solo-left', 'mc-solo-right');
  for (const p of app.panels) p.renderRows();
}
command({
  name: 'cm_100Percent', menuKey: true, label: 'Active panel alone', menu: 'Show', menuAfter: 'cm_HorizontalPanels', checked: () => !!solo,
  run: (app) => {
    if (solo) { endSolo(app); return true; }
    solo = app.cur;
    document.getElementById('panels').classList.add(`mc-solo-${solo.side}`);
    solo.renderRows();
    return true;
  },
});

export function init(app) {
  app.on?.('active', (p) => { if (solo && p !== solo) endSolo(app); });
  // Options > Operation > Alt+F4 and the close button minimise (F-771): the key minimises; Files > Quit still quits
  addKeyHandler((ev, combo) => {
    if (combo !== 'Alt+F4' || app.config?.values?.['Operation.MinimizeOnClose'] !== '1') return false;
    app.run('cm_Minimize');
    return true;
  });
  const px = app.setting('fontSize', 13);
  if (px !== 13) applyFont(app, px);
  if (app.setting('horizontal', false)) document.getElementById('panels').classList.add('horizontal');
  syncSplitter();
}
