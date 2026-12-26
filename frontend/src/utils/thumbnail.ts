const API_HOST = 'https://entertainment.aurapictures.online';

export function toAbsoluteMediaUrl(url: string | undefined | null): string {
  if (!url || url.trim() === '') return '';
  const trimmed = url.trim();
  const isHttpsPage = typeof window !== 'undefined' && window.location.protocol === 'https:';
  if (trimmed.startsWith('http://') || trimmed.startsWith('https://')) {
    return isHttpsPage ? trimmed.replace(/^http:\/\//, 'https://') : trimmed;
  }
  const base =
    typeof window !== 'undefined' && window.location.hostname === 'localhost'
      ? window.location.origin
      : API_HOST;
  return base + (trimmed.startsWith('/') ? trimmed : '/' + trimmed);
}

export function formatRelativeTime(dateString: string | undefined | null): string {
  if (!dateString) return 'recently';
  try {
    const then = new Date(dateString).getTime();
    const now = Date.now();
    const diffMs = now - then;
    if (isNaN(diffMs) || diffMs < 0) return 'just now';

    const diffMins = Math.floor(diffMs / 60000);
    if (diffMins < 1) return 'just now';
    if (diffMins < 60) return `${diffMins}m ago`;

    const diffHours = Math.floor(diffMins / 60);
    if (diffHours < 24) return `${diffHours}h ago`;

    const diffDays = Math.floor(diffHours / 24);
    if (diffDays === 1) return 'yesterday';
    if (diffDays < 30) return `${diffDays}d ago`;

    return new Date(dateString).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  } catch {
    return 'recently';
  }
}
