const UNITS = ['B', 'KB', 'MB', 'GB', 'TB'];
const num1 = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1, minimumFractionDigits: 1 });
const num0 = new Intl.NumberFormat(undefined, { maximumFractionDigits: 0 });
const num2 = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2, minimumFractionDigits: 2 });

/** Sizes in binary units, labelled the way people read them (1.4 GB). */
export function bytes(n) {
  if (!n || n < 0) return '0 B';
  let i = 0;
  while (n >= 1024 && i < UNITS.length - 1) {
    n /= 1024;
    i++;
  }
  return `${i === 0 || n >= 100 ? num0.format(n) : num1.format(n)} ${UNITS[i]}`;
}

/** Transfer rate; empty below 1 KB/s so idle columns stay quiet. */
export function rate(n) {
  if (!n || n < 1024) return '';
  return bytes(n) + '/s';
}

export function rateAlways(n) {
  return n < 1024 ? '0 KB/s' : bytes(n) + '/s';
}

export function pct(p) {
  if (p >= 1) return '100%';
  return num1.format(Math.floor(p * 1000) / 10) + '%';
}

export function ratio(r) {
  return num2.format(r || 0);
}

export function eta(s) {
  if (s == null || s < 0) return '';
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, '0')}s`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h}h ${String(m % 60).padStart(2, '0')}m`;
  return `${Math.floor(h / 24)}d ${h % 24}h`;
}

export function duration(s) {
  if (!s) return '0m';
  const d = Math.floor(s / 86400),
    h = Math.floor((s % 86400) / 3600),
    m = Math.floor((s % 3600) / 60);
  return [d && `${d}d`, h && `${h}h`, `${m}m`].filter(Boolean).join(' ');
}

const dateFmt = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
export function date(ms) {
  return ms ? dateFmt.format(new Date(ms)) : '–';
}

const rel = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' });
export function until(ms) {
  if (!ms) return '';
  const s = Math.round((ms - Date.now()) / 1000);
  if (s <= 0) return 'now';
  if (s < 60) return rel.format(s, 'second');
  return rel.format(Math.round(s / 60), 'minute');
}

/** What a row should say in its state column. */
export function stateLabel(t) {
  if (t.err && t.state === 'error') return 'Error';
  if (t.needsFiles) return 'Choose files';
  if (t.state === 'paused') return t.finished ? 'Finished' : t.completedAt ? 'Paused · done' : 'Paused';
  return (
    {
      metadata: 'Fetching metadata',
      checking: 'Checking',
      downloading: 'Downloading',
      seeding: 'Seeding',
    }[t.state] ?? t.state
  );
}
