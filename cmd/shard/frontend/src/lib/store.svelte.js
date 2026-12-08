import { EventsOn } from '../../wailsjs/runtime/runtime.js';
import * as api from '../../wailsjs/go/main/App.js';

/** Latest snapshot from the backend (pushed once a second). */
export const app = $state({
  loaded: false,
  torrents: [],
  down: 0,
  up: 0,
  dhtNodes: 0,
  port: 0,
  downLimit: 0,
  upLimit: 0,
  nat: null, // { method, externalIP, externalPort, err } or null when off
  askFiles: true, // show the file choice before downloading (a setting)
  startPaused: false,
  categories: [], // [{ name, dir }]
  altSpeed: false, // alternative limits in force
  altManual: false,
  bind: null, // { adapter, ip, state } when bound to an adapter
  blockRanges: 0,
  blocked: 0,
  history: { down: [], up: [] },
});

export const view = $state({
  filter: 'all',
  category: null, // null = any, '' = none, else a category name
  palette: false,
  search: '',
  sort: { key: 'addedAt', dir: -1 },
  selected: [], // ids
  anchor: null, // shift-click range start
  focus: null, // id shown in the drawer
  drawerTab: 'files',
  drawerHeight: Number(localStorage.getItem('shard.drawerHeight')) || 300,
  dialog: null, // 'remove' | 'magnet' | 'settings'
  removeData: false,
  menu: null, // { x, y }
  dragging: false,
});

/** Torrents waiting for the add dialog: { src } for a file or magnet, { id } for a magnet whose files arrived. */
/** Keeps the settings the frontend acts on in step with settings.json. */
export function applySettings(s) {
  app.askFiles = s.askFiles;
  app.startPaused = s.startPaused;
  app.categories = s.categories ?? [];
  if (view.category && !app.categories.some((c) => c.name === view.category)) view.category = null;
}

export const addQueue = $state([]);
const askedFiles = new Set(); // ids already offered the file choice this session

export const toasts = $state([]);
let toastId = 0;

export function toast(kind, text) {
  const id = ++toastId;
  toasts.push({ id, kind, text });
  if (toasts.length > 4) toasts.shift();
  setTimeout(
    () => {
      const i = toasts.findIndex((t) => t.id === id);
      if (i >= 0) toasts.splice(i, 1);
    },
    kind === 'error' ? 7000 : 3500,
  );
}

export function startEvents() {
  EventsOn('tick', (t) => {
    app.torrents = t.torrents;
    app.down = t.down;
    app.up = t.up;
    app.dhtNodes = t.dhtNodes;
    app.port = t.port;
    app.downLimit = t.downLimit;
    app.upLimit = t.upLimit;
    app.nat = t.nat;
    app.altSpeed = t.altSpeed;
    app.altManual = t.altManual;
    app.bind = t.bind;
    app.blockRanges = t.blockRanges;
    app.blocked = t.blocked;
    for (const r of t.torrents) {
      if (r.needsFiles && !askedFiles.has(r.id)) {
        askedFiles.add(r.id);
        addQueue.push({ id: r.id });
      }
    }
    app.history = t.history;
    app.loaded = true;
    const ids = new Set(t.torrents.map((r) => r.id));
    if (view.selected.some((id) => !ids.has(id))) view.selected = view.selected.filter((id) => ids.has(id));
    if (view.focus && !ids.has(view.focus)) view.focus = view.selected[0] ?? null;
  });
  EventsOn('notify', (n) => toast(n.kind, n.text));
  EventsOn('add-request', (src) => actions.queueAdd([src]));
  api.GetSettings().then(applySettings);
}

// ---- filtering & sorting ----

export const FILTERS = [
  { id: 'all', label: 'All', test: () => true },
  { id: 'active', label: 'Downloading', test: (t) => ['downloading', 'metadata', 'checking'].includes(t.state) },
  { id: 'seeding', label: 'Seeding', test: (t) => t.state === 'seeding' },
  { id: 'paused', label: 'Paused', test: (t) => t.state === 'paused' && !t.finished },
  { id: 'done', label: 'Done', test: (t) => t.completedAt > 0 },
  { id: 'error', label: 'Errors', test: (t) => t.state === 'error' },
];

export function visibleTorrents() {
  const f = FILTERS.find((x) => x.id === view.filter) ?? FILTERS[0];
  const q = view.search.trim().toLowerCase();
  const { key, dir } = view.sort;
  return app.torrents
    .filter(
      (t) =>
        f.test(t) &&
        (view.category === null || t.category === view.category) &&
        (!q || t.name.toLowerCase().includes(q)),
    )
    .sort((a, b) => {
      const x = a[key],
        y = b[key];
      if (typeof x === 'string') return dir * x.localeCompare(y);
      return dir * ((x ?? 0) - (y ?? 0)) || b.addedAt - a.addedAt;
    });
}

// ---- actions (errors become toasts) ----

async function guard(p) {
  try {
    return await p;
  } catch (e) {
    toast('error', String(e?.message ?? e));
  }
}

export const actions = {
  pause: (ids) => guard(api.Pause(ids)),
  resume: (ids) => guard(api.Resume(ids)),
  recheck: (ids) => guard(api.Recheck(ids)),
  openFolder: (id) => guard(api.OpenFolder(id)),
  async openFiles() {
    const paths = await guard(api.PickTorrentFiles());
    if (paths?.length) actions.addFiles(paths);
  },
  addFiles(paths) {
    const torrents = paths.filter((p) => /\.torrent$/i.test(p));
    const other = paths.length - torrents.length;
    if (other) toast('error', `${other} dropped file${other > 1 ? 's are' : ' is'} not a .torrent`);
    actions.queueAdd(torrents);
  },
  async addMagnets(text) {
    const links = text.match(/magnet:\?[^\s"'<>]+/gi) ?? [];
    actions.queueAdd(links);
    return links.length;
  },
  /** Adds torrent files and magnets: through the add dialog when file choice is on. */
  async queueAdd(srcs) {
    for (const src of srcs) {
      const magnet = /^magnet:/i.test(src);
      if (app.askFiles && !magnet) {
        addQueue.push({ src });
        continue;
      }
      if (app.askFiles) {
        // A magnet has no file list yet. It starts fetching it (and nothing
        // else) right away while the dialog asks for the folder, then the files.
        const r = await guard(api.Add({ source: src, dir: '', files: null, start: true, selectFiles: true }));
        if (r) {
          askedFiles.add(r.id);
          addQueue.push({ id: r.id, fresh: true });
        }
        continue;
      }
      const r = await guard(
        api.Add({ source: src, dir: '', files: null, start: !app.startPaused, selectFiles: false }),
      );
      if (r) toast('info', 'Added: ' + r.name);
    }
  },
  setCategory: (ids, name) => guard(api.SetCategory(ids, name)),
  async moveTo(ids) {
    const first = app.torrents.find((t) => t.id === ids[0]);
    const dir = await guard(api.PickDirectory(first?.saveDir ?? ''));
    if (dir) await guard(api.MoveTorrents(ids, dir));
  },
  play: (id, file) => guard(api.PlayFile(id, file)),
  async copyStreamURL(id, file) {
    const u = await guard(api.StreamURL(id, file));
    if (u) {
      await navigator.clipboard.writeText(u);
      toast('info', 'Stream address copied');
    }
  },
  toggleAltSpeed: () => guard(api.SetAltSpeed(!app.altManual)),
  chooseFiles(id) {
    if (!addQueue.some((q) => q.id === id)) addQueue.push({ id });
  },
  async remove(ids, deleteData) {
    await guard(api.Remove(ids, deleteData));
    view.selected = view.selected.filter((id) => !ids.includes(id));
  },
  async copyMagnet(id) {
    const m = await guard(api.Magnet(id));
    if (m) {
      await navigator.clipboard.writeText(m);
      toast('info', 'Magnet link copied');
    }
  },
  /** Pause if any selected torrent is running, otherwise resume them all. */
  toggle(ids) {
    const ts = app.torrents.filter((t) => ids.includes(t.id));
    const running = ts.some((t) => t.state !== 'paused' && t.state !== 'error');
    return running ? actions.pause(ids) : actions.resume(ids);
  },
};

export { api };
