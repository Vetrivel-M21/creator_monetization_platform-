import type { AdminUserAuditItem, AdminVideoItem } from '../../../types';
import { toAbsoluteMediaUrl } from '../../../utils/thumbnail';

export type ModerationStatusFilter = 'pending' | 'all' | 'approved' | 'rejected';
export type ModerationFormatFilter = 'all' | 'landscape' | 'short';
export type ModerationTranscodeFilter = 'all' | 'ready' | 'processing' | 'failed';
export type ModerationSort = 'most_pending' | 'oldest_pending' | 'newest' | 'channel_az';
export type ModerationViewMode = 'channel' | 'flat';

export interface ModerationFilters {
  status: ModerationStatusFilter;
  search: string;
  category: string;
  format: ModerationFormatFilter;
  transcode: ModerationTranscodeFilter;
  sort: ModerationSort;
}

export interface MilestoneInfo {
  label: string;
  current: number;
  target: number;
  remaining: number;
  percent: number;
  rewardPaid: boolean;
}

export interface ChannelGroup {
  channelKey: string;
  userId: string;
  channelName: string;
  creatorName: string;
  channelLogo: string;
  creatorEmail: string;
  tier: string;
  accountStatus: string;
  isKYCVerified: boolean;
  allVideos: AdminVideoItem[];
  filteredVideos: AdminVideoItem[];
  pendingCount: number;
  approvedCount: number;
  rejectedCount: number;
  filteredPendingCount: number;
  filteredApprovedCount: number;
  filteredRejectedCount: number;
  oldestPendingMs: number;
  newestUploadMs: number;
  milestone: MilestoneInfo;
}

export function isPendingVideo(v: AdminVideoItem): boolean {
  return v.status === 'pending_review' || v.status === 'pending';
}

export function getVideoTimestamp(v: AdminVideoItem): number {
  const raw = v.created_at || v.createdAt || '';
  if (!raw) return 0;
  const ms = new Date(raw).getTime();
  return Number.isFinite(ms) ? ms : 0;
}

export function getChannelKey(v: AdminVideoItem): string {
  const uid = (v.user_id || v.creatorId || '').trim();
  if (uid) return uid;
  return `name:${(v.channel_name || v.creator_name || 'unknown').toLowerCase()}`;
}

export function matchesFilters(v: AdminVideoItem, f: ModerationFilters): boolean {
  if (f.status === 'pending' && !isPendingVideo(v)) return false;
  if (f.status === 'approved' && v.status !== 'approved') return false;
  if (f.status === 'rejected' && v.status !== 'rejected') return false;

  if (f.category !== 'all' && (v.category || '').toLowerCase() !== f.category.toLowerCase()) {
    return false;
  }

  const videoType = (v.video_type || 'landscape').toLowerCase();
  if (f.format === 'short' && videoType !== 'short') return false;
  if (f.format === 'landscape' && videoType === 'short') return false;

  const transcode = (v.transcode_status || 'ready').toLowerCase();
  if (f.transcode === 'ready' && transcode !== 'ready') return false;
  if (f.transcode === 'processing' && transcode !== 'processing' && transcode !== 'pending') return false;
  if (f.transcode === 'failed' && transcode !== 'failed') return false;

  const q = f.search.trim().toLowerCase();
  if (q) {
    const haystack = [
      v.title,
      v.channel_name,
      v.creator_name,
      v.creator_email,
      v.category,
      v.id,
      v.reject_reason,
    ]
      .filter(Boolean)
      .join(' ')
      .toLowerCase();
    if (!haystack.includes(q)) return false;
  }

  return true;
}

export function computeMilestone(approvedCount: number, user?: AdminUserAuditItem): MilestoneInfo {
  const count = user?.approved_videos ?? approvedCount;
  const silverPaid = Boolean(user?.silver_reward_paid);
  const goldPaid = Boolean(user?.gold_reward_paid);
  const diamondPaid = Boolean(user?.diamond_reward_paid);

  if (!silverPaid && count < 50) {
    return {
      label: 'Silver',
      current: count,
      target: 50,
      remaining: Math.max(0, 50 - count),
      percent: Math.min(100, Math.round((count / 50) * 100)),
      rewardPaid: false,
    };
  }
  if (!silverPaid) {
    return {
      label: 'Silver',
      current: count,
      target: 50,
      remaining: 0,
      percent: 100,
      rewardPaid: false,
    };
  }
  if (!goldPaid) {
    return {
      label: 'Gold',
      current: count,
      target: 125,
      remaining: Math.max(0, 125 - count),
      percent: Math.min(100, Math.round((count / 125) * 100)),
      rewardPaid: false,
    };
  }
  if (!diamondPaid) {
    return {
      label: 'Diamond',
      current: count,
      target: 250,
      remaining: Math.max(0, 250 - count),
      percent: Math.min(100, Math.round((count / 250) * 100)),
      rewardPaid: false,
    };
  }
  return {
    label: 'Diamond',
    current: count,
    target: 250,
    remaining: 0,
    percent: 100,
    rewardPaid: true,
  };
}

export function sortVideosForModeration(videos: AdminVideoItem[], sort: ModerationSort): AdminVideoItem[] {
  const copy = [...videos];
  copy.sort((a, b) => {
    if (sort === 'newest') {
      return getVideoTimestamp(b) - getVideoTimestamp(a);
    }
    if (sort === 'channel_az') {
      const c = (a.channel_name || a.creator_name || '').localeCompare(b.channel_name || b.creator_name || '');
      if (c !== 0) return c;
    }
    // Default / oldest_pending / most_pending inside a channel: oldest waiting first
    const ta = getVideoTimestamp(a) || Number.MAX_SAFE_INTEGER;
    const tb = getVideoTimestamp(b) || Number.MAX_SAFE_INTEGER;
    return ta - tb;
  });
  return copy;
}

export function buildChannelGroups(
  allVideos: AdminVideoItem[],
  auditUsers: AdminUserAuditItem[],
  filters: ModerationFilters
): ChannelGroup[] {
  const usersById = new Map<string, AdminUserAuditItem>();
  for (const u of auditUsers) {
    usersById.set(u.id, u);
  }

  const buckets = new Map<string, { all: AdminVideoItem[]; filtered: AdminVideoItem[] }>();
  for (const v of allVideos) {
    const key = getChannelKey(v);
    let bucket = buckets.get(key);
    if (!bucket) {
      bucket = { all: [], filtered: [] };
      buckets.set(key, bucket);
    }
    bucket.all.push(v);
    if (matchesFilters(v, filters)) {
      bucket.filtered.push(v);
    }
  }

  const groups: ChannelGroup[] = [];
  for (const [channelKey, bucket] of buckets.entries()) {
    if (bucket.filtered.length === 0) continue;

    const sample = bucket.all[0];
    const userId = sample.user_id || sample.creatorId || '';
    const auditUser = userId ? usersById.get(userId) : undefined;

    let pendingCount = 0;
    let approvedCount = 0;
    let rejectedCount = 0;
    let oldestPendingMs = Number.MAX_SAFE_INTEGER;
    let newestUploadMs = 0;

    for (const v of bucket.all) {
      const ts = getVideoTimestamp(v);
      if (ts > newestUploadMs) newestUploadMs = ts;
      if (isPendingVideo(v)) {
        pendingCount++;
        if (ts > 0 && ts < oldestPendingMs) oldestPendingMs = ts;
      } else if (v.status === 'approved') {
        approvedCount++;
      } else if (v.status === 'rejected') {
        rejectedCount++;
      }
    }

    let filteredPendingCount = 0;
    let filteredApprovedCount = 0;
    let filteredRejectedCount = 0;
    for (const v of bucket.filtered) {
      if (isPendingVideo(v)) filteredPendingCount++;
      else if (v.status === 'approved') filteredApprovedCount++;
      else if (v.status === 'rejected') filteredRejectedCount++;
    }

    const channelName =
      (auditUser?.channel_name || '').trim() ||
      (sample.channel_name || '').trim() ||
      auditUser?.name ||
      sample.creator_name ||
      'Creator';

    const rawLogo = auditUser?.channel_logo || sample.channel_logo || '';

    groups.push({
      channelKey,
      userId,
      channelName,
      creatorName: auditUser?.name || sample.creator_name || 'Creator',
      channelLogo: toAbsoluteMediaUrl(rawLogo),
      creatorEmail: auditUser?.email || sample.creator_email || '',
      tier: (auditUser?.tier || sample.creator_tier || 'silver').toLowerCase(),
      accountStatus: auditUser?.account_status || sample.account_status || 'active',
      isKYCVerified: Boolean(auditUser?.is_kyc_verified ?? sample.is_kyc_verified ?? false),
      allVideos: bucket.all,
      filteredVideos: sortVideosForModeration(bucket.filtered, filters.sort),
      pendingCount,
      approvedCount,
      rejectedCount,
      filteredPendingCount,
      filteredApprovedCount,
      filteredRejectedCount,
      oldestPendingMs: oldestPendingMs === Number.MAX_SAFE_INTEGER ? 0 : oldestPendingMs,
      newestUploadMs,
      milestone: computeMilestone(approvedCount, auditUser),
    });
  }

  groups.sort((a, b) => {
    if (filters.sort === 'channel_az') {
      return a.channelName.localeCompare(b.channelName);
    }
    if (filters.sort === 'newest') {
      return b.newestUploadMs - a.newestUploadMs;
    }
    if (filters.sort === 'oldest_pending') {
      if (a.pendingCount > 0 && b.pendingCount === 0) return -1;
      if (b.pendingCount > 0 && a.pendingCount === 0) return 1;
      if (a.pendingCount > 0 && b.pendingCount > 0) {
        return (a.oldestPendingMs || Number.MAX_SAFE_INTEGER) - (b.oldestPendingMs || Number.MAX_SAFE_INTEGER);
      }
      return b.newestUploadMs - a.newestUploadMs;
    }
    // Default: most_pending first, then oldest pending, then channel name
    if (b.pendingCount !== a.pendingCount) return b.pendingCount - a.pendingCount;
    if (a.pendingCount > 0 && b.pendingCount > 0 && a.oldestPendingMs !== b.oldestPendingMs) {
      return (a.oldestPendingMs || Number.MAX_SAFE_INTEGER) - (b.oldestPendingMs || Number.MAX_SAFE_INTEGER);
    }
    return a.channelName.localeCompare(b.channelName);
  });

  return groups;
}
