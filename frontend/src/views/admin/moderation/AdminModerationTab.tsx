import React, { useState, useEffect, useMemo } from 'react';
import {
  Search,
  RefreshCw,
  CheckCircle2,
  XCircle,
  RotateCcw,
  LayoutGrid,
  List,
  AlertTriangle,
  Coins,
  X,
} from 'lucide-react';
import type { AdminVideoItem, AdminUserAuditItem, Category } from '../../../types';
import { adminService } from '../../../services/adminService';
import {
  buildChannelGroups,
  isPendingVideo,
  matchesFilters,
  sortVideosForModeration,
  type ChannelGroup,
  type ModerationFilters,
  type ModerationFormatFilter,
  type ModerationSort,
  type ModerationStatusFilter,
  type ModerationTranscodeFilter,
  type ModerationViewMode,
} from './moderationGrouping';
import { ChannelDirectoryRail } from './ChannelDirectoryRail';
import { ChannelVideosPanel } from './ChannelVideosPanel';
import { VideoReviewInspector } from './VideoReviewInspector';
import { RejectVideoModal } from './RejectVideoModal';

interface AdminModerationTabProps {
  videos: AdminVideoItem[];
  auditUsers: AdminUserAuditItem[];
  categories: Category[];
  isLoading: boolean;
  onRefresh: () => Promise<void>;
  onModerateSuccess: () => void;
  onJumpToCreator?: (userId: string) => void;
}

interface UndoState {
  videoId: string;
  videoTitle: string;
  previousStatus: 'pending' | 'approve' | 'reject';
  actionLabel: string;
  secondsLeft: number;
}

export const AdminModerationTab: React.FC<AdminModerationTabProps> = ({
  videos,
  auditUsers,
  categories,
  isLoading,
  onRefresh,
  onModerateSuccess,
  onJumpToCreator,
}) => {
  const [viewMode, setViewMode] = useState<ModerationViewMode>('channel');
  const [filters, setFilters] = useState<ModerationFilters>({
    status: 'pending',
    search: '',
    category: 'all',
    format: 'all',
    transcode: 'all',
    sort: 'most_pending',
  });

  const [selectedChannelKey, setSelectedChannelKey] = useState<string | null>(null);
  const [selectedVideoId, setSelectedVideoId] = useState<string | null>(null);
  const [mobileStep, setMobileStep] = useState<'channels' | 'videos'>('channels');
  const [isMobileInspectorOpen, setIsMobileInspectorOpen] = useState(false);

  const [selectedBulkIds, setSelectedBulkIds] = useState<Set<string>>(new Set());
  const [processingId, setProcessingId] = useState<string | null>(null);
  const [isBulkProcessing, setIsBulkProcessing] = useState(false);

  const [rejectTargetVideo, setRejectTargetVideo] = useState<AdminVideoItem | null>(null);
  const [isBulkRejectOpen, setIsBulkRejectOpen] = useState(false);

  const [undoToast, setUndoToast] = useState<UndoState | null>(null);
  const [banner, setBanner] = useState<{ type: 'success' | 'warning' | 'info'; text: string } | null>(null);

  const showBanner = (type: 'success' | 'warning' | 'info', text: string) => {
    setBanner({ type, text });
  };

  useEffect(() => {
    if (!undoToast) return;
    const timer = setInterval(() => {
      setUndoToast((prev) => {
        if (!prev || prev.secondsLeft <= 1) return null;
        return { ...prev, secondsLeft: prev.secondsLeft - 1 };
      });
    }, 1000);
    return () => clearInterval(timer);
  }, [undoToast]);

  // Aggregate status counts across all videos
  const counts = useMemo(() => {
    let pending = 0;
    let approved = 0;
    let rejected = 0;
    for (const v of videos) {
      if (isPendingVideo(v)) pending++;
      else if (v.status === 'approved') approved++;
      else if (v.status === 'rejected') rejected++;
    }
    return { all: videos.length, pending, approved, rejected };
  }, [videos]);

  const channelGroups = useMemo(
    () => buildChannelGroups(videos, auditUsers, filters),
    [videos, auditUsers, filters]
  );

  const flatFilteredVideos = useMemo(
    () => sortVideosForModeration(videos.filter((v) => matchesFilters(v, filters)), filters.sort),
    [videos, filters]
  );

  // Keep selected channel valid as filters or queue change
  const activeChannelKey = useMemo(() => {
    if (viewMode === 'flat') return '__ALL__';
    if (selectedChannelKey === '__ALL__') return '__ALL__';
    if (selectedChannelKey && channelGroups.some((c) => c.channelKey === selectedChannelKey)) {
      return selectedChannelKey;
    }
    return channelGroups[0]?.channelKey ?? null;
  }, [viewMode, selectedChannelKey, channelGroups]);

  const activeChannel: ChannelGroup | null =
    activeChannelKey && activeChannelKey !== '__ALL__'
      ? channelGroups.find((c) => c.channelKey === activeChannelKey) || null
      : null;

  const displayedVideos: AdminVideoItem[] =
    activeChannelKey === '__ALL__'
      ? flatFilteredVideos
      : activeChannel?.filteredVideos || [];

  const activeVideo: AdminVideoItem | null = useMemo(() => {
    if (selectedVideoId) {
      const match = displayedVideos.find((v) => v.id === selectedVideoId);
      if (match) return match;
    }
    return displayedVideos[0] || null;
  }, [selectedVideoId, displayedVideos]);

  const activeVideoChannel: ChannelGroup | null = useMemo(() => {
    if (!activeVideo) return activeChannel;
    const uid = activeVideo.user_id || activeVideo.creatorId || '';
    return channelGroups.find((c) => c.userId && c.userId === uid) || activeChannel;
  }, [activeVideo, activeChannel, channelGroups]);

  // Clear stale bulk checkboxes for videos no longer pending
  useEffect(() => {
    setSelectedBulkIds((prev) => {
      if (prev.size === 0) return prev;
      const validPending = new Set(videos.filter(isPendingVideo).map((v) => v.id));
      const next = new Set<string>();
      prev.forEach((id) => {
        if (validPending.has(id)) next.add(id);
      });
      return next.size === prev.size ? prev : next;
    });
  }, [videos]);

  const categoryOptions = useMemo(() => {
    const names = new Set<string>();
    categories.forEach((c) => {
      if (c.name) names.add(c.name);
      if (c.slug) names.add(c.slug);
    });
    videos.forEach((v) => {
      if (v.category) names.add(v.category);
    });
    return Array.from(names).sort((a, b) => a.localeCompare(b));
  }, [categories, videos]);

  const previousActionFromVideo = (v: AdminVideoItem): 'pending' | 'approve' | 'reject' => {
    if (v.status === 'approved') return 'approve';
    if (v.status === 'rejected') return 'reject';
    return 'pending';
  };

  const handleSingleModerate = async (
    video: AdminVideoItem,
    action: 'approve' | 'reject' | 'pending',
    reason?: string
  ) => {
    const prevAction = previousActionFromVideo(video);
    try {
      setProcessingId(video.id);
      const res = await adminService.moderateVideo(video.id, action, reason);
      await onRefresh();
      onModerateSuccess();

      if (action === 'approve') {
        setUndoToast({
          videoId: video.id,
          videoTitle: video.title,
          previousStatus: prevAction,
          actionLabel: 'approved',
          secondsLeft: 8,
        });
        if (res?.milestone_awarded) {
          showBanner(
            'success',
            `Milestone unlocked! ₹${res.milestone_amount?.toLocaleString()} credited to ${video.channel_name || video.creator_name}.`
          );
        } else {
          showBanner('info', res?.message || `Approved "${video.title}".`);
        }
      } else if (action === 'reject') {
        setUndoToast({
          videoId: video.id,
          videoTitle: video.title,
          previousStatus: prevAction,
          actionLabel: 'rejected',
          secondsLeft: 8,
        });
        showBanner('warning', reason ? `Rejected "${video.title}": ${reason}` : `Rejected "${video.title}".`);
      } else {
        setUndoToast(null);
        showBanner('info', `Moved "${video.title}" back to Pending Review.`);
      }
    } catch (err: any) {
      showBanner('warning', err?.message || 'Failed to update video status.');
    } finally {
      setProcessingId(null);
    }
  };

  const handleUndo = async () => {
    if (!undoToast) return;
    const target = undoToast;
    setUndoToast(null);
    try {
      setProcessingId(target.videoId);
      await adminService.moderateVideo(target.videoId, target.previousStatus);
      await onRefresh();
      onModerateSuccess();
      showBanner('info', `Undid action on "${target.videoTitle}".`);
    } catch {
      showBanner('warning', 'Failed to undo last action.');
    } finally {
      setProcessingId(null);
    }
  };

  const handleDeleteVideo = async (video: AdminVideoItem) => {
    try {
      setProcessingId(video.id);
      await adminService.deleteVideo(video.id);
      setIsMobileInspectorOpen(false);
      await onRefresh();
      onModerateSuccess();
      showBanner('info', `Deleted "${video.title}".`);
    } catch (err: any) {
      showBanner('warning', err?.message || 'Failed to delete video.');
    } finally {
      setProcessingId(null);
    }
  };

  const runBulkAction = async (ids: string[], action: 'approve' | 'reject', reason?: string) => {
    if (ids.length === 0 || isBulkProcessing) return;
    setIsBulkProcessing(true);
    let succeeded = 0;
    const failedTitles: string[] = [];
    let milestoneMessage: string | null = null;

    for (const id of ids) {
      try {
        const res = await adminService.moderateVideo(id, action, reason);
        succeeded++;
        if (res?.milestone_awarded) {
          milestoneMessage = `Milestone unlocked! ₹${res.milestone_amount?.toLocaleString()} credited.`;
        }
      } catch {
        const vid = videos.find((v) => v.id === id);
        failedTitles.push(vid?.title || id);
      }
    }

    await onRefresh();
    onModerateSuccess();
    setSelectedBulkIds(new Set());
    setIsBulkProcessing(false);

    if (failedTitles.length > 0) {
      showBanner(
        'warning',
        `${action === 'approve' ? 'Approved' : 'Rejected'} ${succeeded}/${ids.length}. Failed: ${failedTitles.slice(0, 2).join(', ')}${failedTitles.length > 2 ? '…' : ''}`
      );
    } else {
      showBanner(
        action === 'approve' ? 'success' : 'warning',
        milestoneMessage
          ? `${succeeded} videos approved. ${milestoneMessage}`
          : `${action === 'approve' ? 'Approved' : 'Rejected'} ${succeeded} video${succeeded > 1 ? 's' : ''}.`
      );
    }
  };

  const handleApproveChannelPending = (channel: ChannelGroup) => {
    const pendingIds = channel.allVideos.filter(isPendingVideo).map((v) => v.id);
    if (pendingIds.length === 0) return;
    const willHitMilestone =
      !channel.milestone.rewardPaid &&
      channel.milestone.remaining > 0 &&
      pendingIds.length >= channel.milestone.remaining;
    const warning = willHitMilestone
      ? `\n\nNote: This will reach the ${channel.milestone.label} target (${channel.milestone.target} videos).`
      : '';
    if (!window.confirm(`Approve all ${pendingIds.length} pending video${pendingIds.length > 1 ? 's' : ''} in "${channel.channelName}"?${warning}`)) {
      return;
    }
    runBulkAction(pendingIds, 'approve');
  };

  const handleToggleBulk = (id: string) => {
    setSelectedBulkIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const handleToggleAllPending = (pendingIds: string[]) => {
    setSelectedBulkIds((prev) => {
      const allSelected = pendingIds.length > 0 && pendingIds.every((id) => prev.has(id));
      const next = new Set(prev);
      if (allSelected) {
        pendingIds.forEach((id) => next.delete(id));
      } else {
        pendingIds.forEach((id) => next.add(id));
      }
      return next;
    });
  };

  // Keyboard shortcuts: J/K video nav, A approve, R reject, [/] channel nav
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (target && (['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName) || target.isContentEditable)) {
        return;
      }
      if (rejectTargetVideo || isBulkRejectOpen) return;

      const key = e.key.toLowerCase();
      if (key === '[' || key === ']') {
        if (viewMode !== 'channel' || channelGroups.length === 0) return;
        e.preventDefault();
        const idx = channelGroups.findIndex((c) => c.channelKey === activeChannelKey);
        const nextIdx = key === ']'
          ? (idx + 1) % channelGroups.length
          : (idx <= 0 ? channelGroups.length - 1 : idx - 1);
        setSelectedChannelKey(channelGroups[nextIdx].channelKey);
        setSelectedVideoId(null);
        return;
      }

      if (displayedVideos.length === 0) return;
      const currentIdx = activeVideo
        ? displayedVideos.findIndex((v) => v.id === activeVideo.id)
        : 0;

      if (key === 'j') {
        e.preventDefault();
        if (currentIdx < displayedVideos.length - 1) {
          setSelectedVideoId(displayedVideos[currentIdx + 1].id);
        }
      } else if (key === 'k') {
        e.preventDefault();
        if (currentIdx > 0) {
          setSelectedVideoId(displayedVideos[currentIdx - 1].id);
        }
      } else if (key === 'a' && activeVideo && activeVideo.status !== 'approved' && processingId !== activeVideo.id) {
        e.preventDefault();
        handleSingleModerate(activeVideo, 'approve');
      } else if (key === 'r' && activeVideo && activeVideo.status !== 'rejected' && processingId !== activeVideo.id) {
        e.preventDefault();
        setRejectTargetVideo(activeVideo);
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    viewMode,
    channelGroups,
    activeChannelKey,
    displayedVideos,
    activeVideo,
    processingId,
    rejectTargetVideo,
    isBulkRejectOpen,
  ]);

  const totalFilteredPending = flatFilteredVideos.filter(isPendingVideo).length;

  return (
    <div className="space-y-3.5">
      {/* Undo Toast */}
      {undoToast && (
        <div className="p-3 rounded-2xl bg-blue-50 border border-blue-200 text-xs text-[#0F172A] flex items-center justify-between gap-2 shadow-xs">
          <div className="flex items-center gap-2 font-medium min-w-0">
            <CheckCircle2 size={15} className="text-[#2563EB] shrink-0" />
            <span className="truncate">
              "{undoToast.videoTitle}" {undoToast.actionLabel}. Undo available ({undoToast.secondsLeft}s).
            </span>
          </div>
          <button
            type="button"
            onClick={handleUndo}
            className="px-3 py-1 rounded-xl bg-white hover:bg-blue-100 text-[#2563EB] border border-blue-200 font-bold text-xs flex items-center gap-1 cursor-pointer shrink-0"
          >
            <RotateCcw size={12} /> Undo
          </button>
        </div>
      )}

      {/* Status Alert Banner */}
      {banner && !undoToast && (
        <div
          className={`p-3 rounded-2xl border text-xs flex items-center justify-between gap-2 shadow-xs font-medium ${
            banner.type === 'success'
              ? 'bg-emerald-50 border-emerald-200 text-emerald-800'
              : banner.type === 'warning'
              ? 'bg-amber-50 border-amber-200 text-amber-800'
              : 'bg-blue-50 border-blue-200 text-blue-800'
          }`}
        >
          <div className="flex items-center gap-2 min-w-0">
            {banner.type === 'success' ? (
              <CheckCircle2 size={15} className="text-emerald-600 shrink-0" />
            ) : banner.type === 'warning' ? (
              <AlertTriangle size={15} className="text-amber-600 shrink-0" />
            ) : (
              <Coins size={15} className="text-[#2563EB] shrink-0" />
            )}
            <span>{banner.text}</span>
          </div>
          <button
            type="button"
            onClick={() => setBanner(null)}
            className="p-0.5 text-slate-400 hover:text-slate-700 cursor-pointer shrink-0"
          >
            <X size={14} />
          </button>
        </div>
      )}

      {/* Filter & View Toolbar */}
      <div className="p-3.5 rounded-2xl bg-white border border-[#DCE7F6] shadow-xs space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          {/* Status Filter Chips */}
          <div className="flex items-center gap-1.5 flex-wrap">
            {(
              [
                { id: 'pending', label: 'Pending', count: counts.pending },
                { id: 'all', label: 'All', count: counts.all },
                { id: 'approved', label: 'Approved', count: counts.approved },
                { id: 'rejected', label: 'Rejected', count: counts.rejected },
              ] as { id: ModerationStatusFilter; label: string; count: number }[]
            ).map((s) => (
              <button
                key={s.id}
                type="button"
                onClick={() => {
                  setFilters((f) => ({ ...f, status: s.id }));
                  setSelectedVideoId(null);
                }}
                className={`px-3 py-1 rounded-full text-xs font-semibold transition-all cursor-pointer ${
                  filters.status === s.id
                    ? 'bg-[#2563EB] text-white shadow-xs'
                    : 'bg-[#F8FAFC] text-[#64748B] hover:bg-[#E2E8F0] border border-[#DCE7F6]'
                }`}
              >
                {s.label} ({s.count})
              </button>
            ))}
          </div>

          {/* View Mode Toggle + Refresh */}
          <div className="flex items-center gap-2">
            <div className="inline-flex rounded-xl bg-[#F8FAFC] border border-[#DCE7F6] p-0.5">
              <button
                type="button"
                onClick={() => setViewMode('channel')}
                className={`px-2.5 py-1 rounded-lg text-[11px] font-semibold flex items-center gap-1 cursor-pointer transition-colors ${
                  viewMode === 'channel'
                    ? 'bg-white text-[#2563EB] shadow-xs'
                    : 'text-[#64748B] hover:text-[#0F172A]'
                }`}
              >
                <LayoutGrid size={12} /> Channel-Wise
              </button>
              <button
                type="button"
                onClick={() => setViewMode('flat')}
                className={`px-2.5 py-1 rounded-lg text-[11px] font-semibold flex items-center gap-1 cursor-pointer transition-colors ${
                  viewMode === 'flat'
                    ? 'bg-white text-[#2563EB] shadow-xs'
                    : 'text-[#64748B] hover:text-[#0F172A]'
                }`}
              >
                <List size={12} /> Flat Queue
              </button>
            </div>

            <button
              type="button"
              onClick={onRefresh}
              disabled={isLoading}
              className="px-2.5 py-1.5 rounded-xl bg-white hover:bg-[#F8FAFC] border border-[#DCE7F6] text-xs font-semibold text-[#64748B] hover:text-[#0F172A] flex items-center gap-1.5 cursor-pointer"
            >
              <RefreshCw size={13} className={isLoading ? 'animate-spin' : ''} />
              <span className="hidden sm:inline">Refresh</span>
            </button>
          </div>
        </div>

        {/* Search + Dropdown Filters */}
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-2">
          <div className="relative lg:col-span-2">
            <Search size={13} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
            <input
              type="text"
              value={filters.search}
              onChange={(e) => setFilters((f) => ({ ...f, search: e.target.value }))}
              placeholder="Search channel, title, email, ID..."
              className="w-full pl-8 pr-3 py-1.5 rounded-xl bg-[#F8FAFC] border border-[#DCE7F6] text-xs text-[#0F172A] focus:outline-none focus:border-[#2563EB]"
            />
          </div>

          <select
            value={filters.category}
            onChange={(e) => setFilters((f) => ({ ...f, category: e.target.value }))}
            className="px-2.5 py-1.5 rounded-xl bg-[#F8FAFC] border border-[#DCE7F6] text-xs text-[#0F172A] focus:outline-none focus:border-[#2563EB]"
          >
            <option value="all">All Categories</option>
            {categoryOptions.map((c) => (
              <option key={c} value={c}>{c}</option>
            ))}
          </select>

          <div className="grid grid-cols-2 gap-2">
            <select
              value={filters.format}
              onChange={(e) => setFilters((f) => ({ ...f, format: e.target.value as ModerationFormatFilter }))}
              className="px-2 py-1.5 rounded-xl bg-[#F8FAFC] border border-[#DCE7F6] text-xs text-[#0F172A] focus:outline-none focus:border-[#2563EB]"
            >
              <option value="all">All Formats</option>
              <option value="landscape">Landscape</option>
              <option value="short">Shorts</option>
            </select>

            <select
              value={filters.transcode}
              onChange={(e) => setFilters((f) => ({ ...f, transcode: e.target.value as ModerationTranscodeFilter }))}
              className="px-2 py-1.5 rounded-xl bg-[#F8FAFC] border border-[#DCE7F6] text-xs text-[#0F172A] focus:outline-none focus:border-[#2563EB]"
            >
              <option value="all">Any Status</option>
              <option value="ready">Ready</option>
              <option value="processing">Processing</option>
              <option value="failed">Failed</option>
            </select>
          </div>

          <select
            value={filters.sort}
            onChange={(e) => setFilters((f) => ({ ...f, sort: e.target.value as ModerationSort }))}
            className="px-2.5 py-1.5 rounded-xl bg-[#F8FAFC] border border-[#DCE7F6] text-xs text-[#0F172A] focus:outline-none focus:border-[#2563EB]"
          >
            <option value="most_pending">Sort: Most Pending</option>
            <option value="oldest_pending">Sort: Oldest Waiting</option>
            <option value="newest">Sort: Newest Upload</option>
            <option value="channel_az">Sort: Channel A–Z</option>
          </select>
        </div>
      </div>

      {/* Bulk Selection Bar */}
      {selectedBulkIds.size > 0 && (
        <div className="px-4 py-2.5 rounded-2xl bg-[#E0EDFF] border border-[#BFDBFE] flex flex-wrap items-center justify-between gap-2 text-xs">
          <span className="font-bold text-[#1D4ED8]">
            {selectedBulkIds.size} pending video{selectedBulkIds.size > 1 ? 's' : ''} selected
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={isBulkProcessing}
              onClick={() => setSelectedBulkIds(new Set())}
              className="px-2.5 py-1 rounded-xl text-[#475569] hover:text-[#0F172A] font-semibold cursor-pointer"
            >
              Clear
            </button>
            <button
              type="button"
              disabled={isBulkProcessing}
              onClick={() => setIsBulkRejectOpen(true)}
              className="px-3 py-1.5 rounded-xl bg-red-600 hover:bg-red-700 text-white font-semibold flex items-center gap-1 cursor-pointer disabled:opacity-50"
            >
              <XCircle size={13} /> Reject Selected
            </button>
            <button
              type="button"
              disabled={isBulkProcessing}
              onClick={() => runBulkAction(Array.from(selectedBulkIds), 'approve')}
              className="px-3 py-1.5 rounded-xl bg-[#2563EB] hover:bg-[#1D4ED8] text-white font-semibold flex items-center gap-1 cursor-pointer disabled:opacity-50"
            >
              <CheckCircle2 size={13} /> Approve Selected
            </button>
          </div>
        </div>
      )}

      {/* Shortcuts Hint Bar (Desktop) */}
      <div className="hidden lg:flex px-3 py-1.5 rounded-xl bg-blue-50/70 border border-blue-100 items-center justify-between text-[11px] text-[#475569]">
        <span className="flex items-center gap-1.5">
          <span className="font-semibold text-[#0F172A]">Shortcuts:</span>
          <kbd className="px-1.5 py-0.5 rounded bg-white border border-blue-200 text-[10px] font-mono text-[#2563EB]">J</kbd>/
          <kbd className="px-1.5 py-0.5 rounded bg-white border border-blue-200 text-[10px] font-mono text-[#2563EB]">K</kbd>
          <span>video</span>
          <span className="text-slate-300">·</span>
          <kbd className="px-1.5 py-0.5 rounded bg-white border border-blue-200 text-[10px] font-mono text-[#2563EB]">[</kbd>/
          <kbd className="px-1.5 py-0.5 rounded bg-white border border-blue-200 text-[10px] font-mono text-[#2563EB]">]</kbd>
          <span>channel</span>
          <span className="text-slate-300">·</span>
          <kbd className="px-1.5 py-0.5 rounded bg-white border border-blue-200 text-[10px] font-mono text-[#2563EB]">A</kbd>
          <span>approve</span>
          <span className="text-slate-300">·</span>
          <kbd className="px-1.5 py-0.5 rounded bg-white border border-blue-200 text-[10px] font-mono text-red-600">R</kbd>
          <span>reject</span>
        </span>
        <span className="text-[10px] font-mono text-[#64748B]">
          {channelGroups.length} channel{channelGroups.length !== 1 ? 's' : ''} · {flatFilteredVideos.length} videos
        </span>
      </div>

      {/* Empty State */}
      {flatFilteredVideos.length === 0 ? (
        <div className="p-12 text-center rounded-2xl bg-white border border-[#DCE7F6] text-xs text-[#64748B] space-y-2.5 shadow-xs">
          <CheckCircle2 size={30} className="mx-auto text-emerald-600 opacity-70" />
          <p className="font-bold text-[#0F172A] text-sm">
            {filters.status === 'pending' && counts.pending === 0
              ? 'All caught up! No videos waiting for approval.'
              : 'No videos match your current filters.'}
          </p>
          <p className="text-[11px] text-[#64748B]">
            Switch to <strong>All</strong> or clear search/filter options to browse approved and rejected videos by channel.
          </p>
          {filters.status !== 'all' && (
            <button
              type="button"
              onClick={() =>
                setFilters({
                  status: 'all',
                  search: '',
                  category: 'all',
                  format: 'all',
                  transcode: 'all',
                  sort: 'most_pending',
                })
              }
              className="mt-1 px-4 py-1.5 rounded-full bg-[#2563EB] text-white text-xs font-semibold cursor-pointer"
            >
              Show All Channels ({counts.all})
            </button>
          )}
        </div>
      ) : (
        <>
          {/* Mobile Drill-Down Flow (< lg) */}
          <div className="lg:hidden space-y-3">
            {viewMode === 'channel' && mobileStep === 'channels' ? (
              <ChannelDirectoryRail
                variant="cards"
                channels={channelGroups}
                selectedChannelKey={activeChannelKey}
                totalFilteredVideos={flatFilteredVideos.length}
                totalFilteredPending={totalFilteredPending}
                onSelectChannel={(key) => {
                  setSelectedChannelKey(key);
                  setSelectedVideoId(null);
                  setMobileStep('videos');
                }}
              />
            ) : (
              <ChannelVideosPanel
                channel={activeChannel}
                videos={displayedVideos}
                isAllChannelsView={activeChannelKey === '__ALL__'}
                selectedVideoId={activeVideo?.id || null}
                selectedBulkIds={selectedBulkIds}
                isBulkProcessing={isBulkProcessing}
                showMobileBack={viewMode === 'channel'}
                onMobileBack={() => setMobileStep('channels')}
                onSelectVideo={(video) => {
                  setSelectedVideoId(video.id);
                  setIsMobileInspectorOpen(true);
                }}
                onToggleBulk={handleToggleBulk}
                onToggleAllPending={handleToggleAllPending}
                onApproveChannelPending={handleApproveChannelPending}
                onJumpToCreator={onJumpToCreator}
              />
            )}
          </div>

          {/* Desktop 3-Column (Channel-Wise) / 2-Column (Flat) Workspace (lg+) */}
          <div className="hidden lg:grid grid-cols-12 gap-4 items-start">
            {viewMode === 'channel' && (
              <div className="col-span-3">
                <ChannelDirectoryRail
                  channels={channelGroups}
                  selectedChannelKey={activeChannelKey}
                  totalFilteredVideos={flatFilteredVideos.length}
                  totalFilteredPending={totalFilteredPending}
                  onSelectChannel={(key) => {
                    setSelectedChannelKey(key);
                    setSelectedVideoId(null);
                  }}
                />
              </div>
            )}

            <div className={viewMode === 'channel' ? 'col-span-4' : 'col-span-5'}>
              <ChannelVideosPanel
                channel={activeChannel}
                videos={displayedVideos}
                isAllChannelsView={activeChannelKey === '__ALL__'}
                selectedVideoId={activeVideo?.id || null}
                selectedBulkIds={selectedBulkIds}
                isBulkProcessing={isBulkProcessing}
                onSelectVideo={(video) => setSelectedVideoId(video.id)}
                onToggleBulk={handleToggleBulk}
                onToggleAllPending={handleToggleAllPending}
                onApproveChannelPending={handleApproveChannelPending}
                onJumpToCreator={onJumpToCreator}
              />
            </div>

            <div className={viewMode === 'channel' ? 'col-span-5' : 'col-span-7'}>
              <VideoReviewInspector
                video={activeVideo}
                channel={activeVideoChannel}
                processingId={processingId}
                onApprove={(v) => handleSingleModerate(v, 'approve')}
                onOpenReject={(v) => setRejectTargetVideo(v)}
                onResetPending={(v) => handleSingleModerate(v, 'pending')}
                onDelete={handleDeleteVideo}
              />
            </div>
          </div>

          {/* Mobile Bottom-Sheet Video Review Inspector */}
          {isMobileInspectorOpen && (
            <VideoReviewInspector
              isMobileSheet
              video={activeVideo}
              channel={activeVideoChannel}
              processingId={processingId}
              onCloseMobile={() => setIsMobileInspectorOpen(false)}
              onApprove={(v) => {
                setIsMobileInspectorOpen(false);
                handleSingleModerate(v, 'approve');
              }}
              onOpenReject={(v) => {
                setIsMobileInspectorOpen(false);
                setRejectTargetVideo(v);
              }}
              onResetPending={(v) => {
                setIsMobileInspectorOpen(false);
                handleSingleModerate(v, 'pending');
              }}
              onDelete={handleDeleteVideo}
            />
          )}
        </>
      )}

      {/* Single / Bulk Reject Dialog */}
      <RejectVideoModal
        video={rejectTargetVideo}
        bulkCount={isBulkRejectOpen ? selectedBulkIds.size : 0}
        isSubmitting={Boolean(processingId) || isBulkProcessing}
        onCancel={() => {
          setRejectTargetVideo(null);
          setIsBulkRejectOpen(false);
        }}
        onConfirm={async (reason) => {
          if (rejectTargetVideo) {
            const target = rejectTargetVideo;
            setRejectTargetVideo(null);
            await handleSingleModerate(target, 'reject', reason);
          } else if (isBulkRejectOpen) {
            setIsBulkRejectOpen(false);
            await runBulkAction(Array.from(selectedBulkIds), 'reject', reason);
          }
        }}
      />
    </div>
  );
};
