export const TICKS_PER_SECOND = 10_000_000;

export function ticksToSeconds(ticks) {
  if (!ticks || ticks <= 0) return 0;
  return Math.floor(ticks / TICKS_PER_SECOND);
}

export function secondsToTicks(seconds) {
  if (!seconds || seconds <= 0) return 0;
  return Math.floor(seconds * TICKS_PER_SECOND);
}

export function formatDurationSeconds(sec) {
  if (!sec || sec <= 0) return '0:00';
  const total = Math.floor(sec);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) {
    return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
  }
  return `${m}:${String(s).padStart(2, '0')}`;
}

export function formatDurationTicks(ticks) {
  return formatDurationSeconds(ticksToSeconds(ticks));
}

export function formatDate(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return String(iso);
  return d.toLocaleString();
}

export function formatBytes(bytes) {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let val = bytes;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`;
}

export function formatBitrate(bps) {
  if (!bps || bps <= 0) return 'Unlimited';
  if (bps >= 1_000_000) return `${(bps / 1_000_000).toFixed(1)} Mbps`;
  if (bps >= 1_000) return `${Math.round(bps / 1_000)} kbps`;
  return `${bps} bps`;
}

export function defaultPermissions() {
  return {
    allow_direct_play: true,
    allow_transcoding: true,
    allow_download: true,
    max_bitrate: 0,
    all_libraries: true
  };
}
