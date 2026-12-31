import React, { useState, useEffect, useMemo, useRef } from 'react';
import {
  Search,
  CheckCircle2,
  XCircle,
  RotateCcw,
  LayoutGrid,
  List,
  AlertTriangle,
  Coins,
  X,
  SlidersHorizontal,
  HelpCircle,
  PanelLeftOpen,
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

  const [isFiltersOpen, setIsFiltersOpen] = useState(false);
  const [isShortcutsOpen, setIsShortcutsOpen] = useState(false);
  const [isRailCollapsed, setIsRailCollapsed] = useState(false);
  const filtersRef = useRef<HTMLDivElement | null>(null);
  const shortcutsRef = useRef<HTMLDivElement | null>(null);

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
    const onOutsideClick = (e: MouseEvent) => {
      if (isFiltersOpen && filtersRef.current && !filtersRef.current.contains(e.target as Node)) {
        setIsFiltersOpen(false);
      }
      if (isShortcutsOpen && shortcutsRef.current && !shortcutsRef.current.contains(e.target as Node)) {
        setIsShortcutsOpen(false);
      }
    };
    document.addEventListener('mousedown', onOutsideClick);
    return () => document.removeEventListener('mousedown', onOutsideClick);
  }, [isFiltersOpen, isShortcutsOpen]);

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

  const activeAdvancedFilterCount = useMemo(() => {
    let n = 0;
    if (filters.category !== 'all') n++;
    if (filters.format !== 'all') n++;
    if (filters.transcode !== 'all') n++;
    if (filters.sort !== 'most_pending') n++;
    return n;
  }, [filters]);

  const channelGroups = useMemo(
    () => buildChannelGroups(videos, auditUsers, filters),
    [videos, auditUsers, filters]
  );

  const flatFilteredVideos = useMemo(
    () => sortVideosForModeration(videos.filter((v) => matchesFilters(v, filters)), filters.sort),
    [videos, filters]
  );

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

  // Keyboard shortcuts
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (target && (['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName) || target.isContentEditable)) {
        return;
      }
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      if (rejectTargetVideo || isBulkRejectOpen || isBulkProcessing) return;

      const key = e.key.toLowerCase();
      if (key === '[' || key === ']') {
        if (viewMode !== 'channel' || channelGroups.length === 0) return;
        e.preventDefault();
        const idx = channelGroups.findIndex((c) => c.channelKey === activeChannelKey);
        const nextIdx =
          key === ']'
            ? (idx + 1) % channelGroups.length
            : idx <= 0
            ? channelGroups.length - 1
            : idx - 1;
        setSelectedChannelKey(channelGroups[nextIdx].channelKey);
        setSelectedVideoId(null);
        return;
      }

      if (displayedVideos.length === 0) return;
      const currentIdx = activeVideo ? displayedVideos.findIndex((v) => v.id === activeVideo.id) : 0;

      if (key === 'j') {
        e.preventDefault();
        if (currentIdx < displayedVideos.length - 1) setSelectedVideoId(displayedVideos[currentIdx + 1].id);
      } else if (key === 'k') {
        e.preventDefault();
        if (currentIdx > 0) setSelectedVideoId(displayedVideos[currentIdx - 1].id);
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
    <div className="flex-1 min-h-0 flex flex-col overflow-hidden bg-white">
      {/* Single-Row Sleek Control Bar */}
      <div className="px-4 py-2.5 bg-white border-b border-[#E2E8F0] flex flex-wrap items-center justify-between gap-2.5 shrink-0">
        {/* Left: Status Segmented Tabs */}
        <div className="flex items-center gap-1 flex-wrap">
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
              className={`px-2.5 py-1 rounded-lg text-xs font-medium transition-colors cursor-pointer whitespace-nowrap ${
                filters.status === s.id
                  ? 'bg-[#EFF6FF] text-[#1D4ED8] font-semibold'
                  : 'text-[#64748B] hover:text-[#0F172A] hover:bg-[#F8FAFC]'
              }`}
            >
              {s.label}{' '}
              <span className={filters.status === s.id ? 'text-[#2563EB] font-mono' : 'text-[#94A3B8] font-mono'}>
                {s.count}
              </span>
            </button>
          ))}
        </div>

        {/* Right: Search + View Toggle + Filters Popover + Shortcuts Popover */}
        <div className="flex items-center gap-2 flex-1 sm:flex-initial justify-end min-w-0">
          <div className="relative flex-1 sm:flex-initial sm:w-52 lg:w-60 min-w-[140px]">
            <Search size={13} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-[#94A3B8]" />
            <input
              type="text"
              value={filters.search}
              onChange={(e) => setFilters((f) => ({ ...f, search: e.target.value }))}
              placeholder="Search channel or title..."
              className="w-full pl-8 pr-3 py-1.5 rounded-lg bg-[#F8FAFC] border border-[#E2E8F0] text-xs text-[#0F172A] placeholder:text-[#94A3B8] focus:bg-white focus:outline-none focus:border-[#2563EB]"
            />
          </div>

          <div className="hidden sm:inline-flex rounded-lg bg-[#F8FAFC] border border-[#E2E8F0] p-0.5 shrink-0">
            <button
              type="button"
              onClick={() => setViewMode('channel')}
              className={`px-2 py-1 rounded-md text-[11px] font-medium flex items-center gap-1 cursor-pointer transition-colors ${
                viewMode === 'channel'
                  ? 'bg-white text-[#1D4ED8] shadow-xs font-semibold'
                  : 'text-[#64748B] hover:text-[#0F172A]'
              }`}
              title="Group videos by channel"
            >
              <LayoutGrid size={12} /> Channels
            </button>
            <button
              type="button"
              onClick={() => setViewMode('flat')}
              className={`px-2 py-1 rounded-md text-[11px] font-medium flex items-center gap-1 cursor-pointer transition-colors ${
                viewMode === 'flat'
                  ? 'bg-white text-[#1D4ED8] shadow-xs font-semibold'
                  : 'text-[#64748B] hover:text-[#0F172A]'
              }`}
              title="Show all videos in one flat list"
            >
              <List size={12} /> Flat
            </button>
          </div>

          {/* Filters Popover */}
          <div className="relative shrink-0" ref={filtersRef}>
            <button
              type="button"
              onClick={() => setIsFiltersOpen((o) => !o)}
              className={`px-2.5 py-1.5 rounded-lg border text-xs font-medium flex items-center gap-1.5 cursor-pointer transition-colors ${
                activeAdvancedFilterCount > 0 || isFiltersOpen
                  ? 'bg-[#EFF6FF] border-[#BFDBFE] text-[#1D4ED8]'
                  : 'bg-white border-[#E2E8F0] text-[#475569] hover:bg-[#F8FAFC]'
              }`}
            >
              <SlidersHorizontal size={13} />
              <span className="hidden sm:inline">Filters</span>
              {activeAdvancedFilterCount > 0 && (
                <span className="px-1.5 py-0.2 rounded-full bg-[#2563EB] text-white text-[10px] font-bold">
                  {activeAdvancedFilterCount}
                </span>
              )}
            </button>

            {isFiltersOpen && (
              <div className="absolute right-0 top-full mt-1.5 w-64 rounded-xl bg-white border border-[#E2E8F0] shadow-xl p-3.5 space-y-3 z-30">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-bold text-[#0F172A]">Filters & Sort</span>
                  {activeAdvancedFilterCount > 0 && (
                    <button
                      type="button"
                      onClick={() =>
                        setFilters((f) => ({
                          ...f,
                          category: 'all',
                          format: 'all',
                          transcode: 'all',
                          sort: 'most_pending',
                        }))
                      }
                      className="text-[11px] font-medium text-[#2563EB] hover:underline cursor-pointer"
                    >
                      Reset
                    </button>
                  )}
                </div>

                <div className="space-y-1">
                  <label className="text-[11px] font-medium text-[#64748B]">Category</label>
                  <select
                    value={filters.category}
                    onChange={(e) => setFilters((f) => ({ ...f, category: e.target.value }))}
                    className="w-full px-2.5 py-1.5 rounded-lg bg-[#F8FAFC] border border-[#E2E8F0] text-xs text-[#0F172A] focus:outline-none focus:border-[#2563EB]"
                  >
                    <option value="all">All Categories</option>
                    {categoryOptions.map((c) => (
                      <option key={c} value={c}>
                        {c}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="space-y-1">
                  <label className="text-[11px] font-medium text-[#64748B]">Format</label>
                  <select
                    value={filters.format}
                    onChange={(e) =>
                      setFilters((f) => ({ ...f, format: e.target.value as ModerationFormatFilter }))
                    }
                    className="w-full px-2.5 py-1.5 rounded-lg bg-[#F8FAFC] border border-[#E2E8F0] text-xs text-[#0F172A] focus:outline-none focus:border-[#2563EB]"
                  >
                    <option value="all">All Formats</option>
                    <option value="landscape">Landscape (16:9)</option>
                    <option value="short">Shorts (9:16)</option>
                  </select>
                </div>

                <div className="space-y-1">
                  <label className="text-[11px] font-medium text-[#64748B]">Processing Status</label>
                  <select
                    value={filters.transcode}
                    onChange={(e) =>
                      setFilters((f) => ({ ...f, transcode: e.target.value as ModerationTranscodeFilter }))
                    }
                    className="w-full px-2.5 py-1.5 rounded-lg bg-[#F8FAFC] border border-[#E2E8F0] text-xs text-[#0F172A] focus:outline-none focus:border-[#2563EB]"
                  >
                    <option value="all">Any Status</option>
                    <option value="ready">Ready</option>
                    <option value="processing">Processing</option>
                    <option value="failed">Transcode Failed</option>
                  </select>
                </div>

                <div className="space-y-1">
                  <label className="text-[11px] font-medium text-[#64748B]">Sort Order</label>
                  <select
                    value={filters.sort}
                    onChange={(e) => setFilters((f) => ({ ...f, sort: e.target.value as ModerationSort }))}
                    className="w-full px-2.5 py-1.5 rounded-lg bg-[#F8FAFC] border border-[#E2E8F0] text-xs text-[#0F172A] focus:outline-none focus:border-[#2563EB]"
                  >
                    <option value="most_pending">Most Pending First</option>
                    <option value="oldest_pending">Oldest Waiting First</option>
                    <option value="newest">Newest Upload First</option>
                    <option value="channel_az">Channel A–Z</option>
                  </select>
                </div>
              </div>
            )}
          </div>

          {/* Shortcuts Popover (replaces tall banner) */}
          <div className="relative hidden lg:block shrink-0" ref={shortcutsRef}>
            <button
              type="button"
              onClick={() => setIsShortcutsOpen((o) => !o)}
              className="p-1.5 rounded-lg border border-[#E2E8F0] text-[#64748B] hover:text-[#0F172A] hover:bg-[#F8FAFC] cursor-pointer"
              title="Keyboard shortcuts"
              aria-label="Keyboard shortcuts"
            >
              <HelpCircle size={15} />
            </button>

            {isShortcutsOpen && (
              <div className="absolute right-0 top-full mt-1.5 w-52 rounded-xl bg-white border border-[#E2E8F0] shadow-xl p-3 space-y-2 z-30 text-xs">
                <p className="font-bold text-[#0F172A] text-[11px]">Keyboard Shortcuts</p>
                {[
                  { keys: 'J / K', desc: 'Next / previous video' },
                  { keys: '[ / ]', desc: 'Previous / next channel' },
                  { keys: 'A', desc: 'Approve current video' },
                  { keys: 'R', desc: 'Reject current video' },
                ].map((s) => (
                  <div key={s.keys} className="flex items-center justify-between gap-2 text-[11px]">
                    <span className="text-[#64748B]">{s.desc}</span>
                    <kbd className="px-1.5 py-0.5 rounded bg-[#F8FAFC] border border-[#E2E8F0] font-mono text-[10px] text-[#334155]">
                      {s.keys}
                    </kbd>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Undo Toast Strip */}
      {undoToast && (
        <div className="px-4 py-2 bg-[#EFF6FF] border-b border-[#BFDBFE] text-xs text-[#0F172A] flex items-center justify-between gap-2 shrink-0">
          <div className="flex items-center gap-2 font-medium min-w-0">
            <CheckCircle2 size={14} className="text-[#2563EB] shrink-0" />
            <span className="truncate">
              "{undoToast.videoTitle}" {undoToast.actionLabel}. Undo ({undoToast.secondsLeft}s)
            </span>
          </div>
          <button
            type="button"
            onClick={handleUndo}
            className="px-2.5 py-1 rounded-lg bg-white hover:bg-blue-100 text-[#2563EB] border border-[#BFDBFE] font-semibold text-xs flex items-center gap-1 cursor-pointer shrink-0"
          >
            <RotateCcw size={11} /> Undo
          </button>
        </div>
      )}

      {/* Status Alert Strip */}
      {banner && !undoToast && (
        <div
          className={`px-4 py-2 border-b text-xs flex items-center justify-between gap-2 font-medium shrink-0 ${
            banner.type === 'success'
              ? 'bg-emerald-50 border-emerald-200 text-emerald-800'
              : banner.type === 'warning'
              ? 'bg-amber-50 border-amber-200 text-amber-800'
              : 'bg-blue-50 border-blue-200 text-blue-800'
          }`}
        >
          <div className="flex items-center gap-2 min-w-0">
            {banner.type === 'success' ? (
              <CheckCircle2 size={14} className="text-emerald-600 shrink-0" />
            ) : banner.type === 'warning' ? (
              <AlertTriangle size={14} className="text-amber-600 shrink-0" />
            ) : (
              <Coins size={14} className="text-[#2563EB] shrink-0" />
            )}
            <span className="truncate">{banner.text}</span>
          </div>
          <button
            type="button"
            onClick={() => setBanner(null)}
            className="p-0.5 text-slate-400 hover:text-slate-700 cursor-pointer shrink-0"
          >
            <X size={13} />
          </button>
        </div>
      )}

      {/* Bulk Selection Strip */}
      {selectedBulkIds.size > 0 && (
        <div className="px-4 py-2 bg-[#EFF6FF] border-b border-[#BFDBFE] flex flex-wrap items-center justify-between gap-2 text-xs shrink-0">
          <span className="font-semibold text-[#1D4ED8]">
            {selectedBulkIds.size} pending video{selectedBulkIds.size > 1 ? 's' : ''} selected
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={isBulkProcessing}
              onClick={() => setSelectedBulkIds(new Set())}
              className="px-2 py-1 text-[#475569] hover:text-[#0F172A] font-medium cursor-pointer"
            >
              Clear
            </button>
            <button
              type="button"
              disabled={isBulkProcessing}
              onClick={() => setIsBulkRejectOpen(true)}
              className="px-2.5 py-1 rounded-lg bg-red-600 hover:bg-red-700 text-white font-semibold flex items-center gap-1 cursor-pointer disabled:opacity-50"
            >
              <XCircle size={12} /> Reject Selected
            </button>
            <button
              type="button"
              disabled={isBulkProcessing}
              onClick={() => runBulkAction(Array.from(selectedBulkIds), 'approve')}
              className="px-2.5 py-1 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white font-semibold flex items-center gap-1 cursor-pointer disabled:opacity-50"
            >
              <CheckCircle2 size={12} /> Approve Selected
            </button>
          </div>
        </div>
      )}

      {/* Main Content Area */}
      {flatFilteredVideos.length === 0 ? (
        <div className="flex-1 flex flex-col items-center justify-center p-10 text-center text-xs text-[#64748B] space-y-2.5 bg-[#F8FAFC]">
          <CheckCircle2 size={32} className="text-emerald-600 opacity-75" />
          <p className="font-bold text-[#0F172A] text-sm">
            {filters.status === 'pending' && counts.pending === 0
              ? 'All caught up! No videos waiting for approval.'
              : 'No videos match your current filters.'}
          </p>
          <p className="text-xs text-[#64748B] max-w-sm">
            Switch to <strong>All</strong> or clear filters to browse approved and rejected videos by channel.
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
              className="mt-1 px-4 py-1.5 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white text-xs font-semibold cursor-pointer"
            >
              Show All Channels ({counts.all})
            </button>
          )}
        </div>
      ) : (
        <>
          {/* Mobile / Small Tablet Drill-Down (< lg) */}
          <div className="lg:hidden flex-1 min-h-0 overflow-y-auto bg-[#F8FAFC]">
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

          {/* Desktop Split Workspace (lg+) */}
          <div className="hidden lg:flex flex-1 min-h-0 flex-col overflow-hidden">
            {/* Laptop (1024–1359px): horizontal Channel Pill Strip keeps 2-pane split wide & spacious */}
            {viewMode === 'channel' && (
              <div className="min-[1360px]:hidden">
                <ChannelDirectoryRail
                  variant="strip"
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

            <div className="flex-1 min-h-0 flex overflow-hidden">
              {/* Wide Desktop (>= 1360px): collapsible left Channel Rail */}
              {viewMode === 'channel' && !isRailCollapsed && (
                <div className="hidden min-[1360px]:block w-[236px] min-w-[236px] h-full shrink-0">
                  <ChannelDirectoryRail
                    channels={channelGroups}
                    selectedChannelKey={activeChannelKey}
                    totalFilteredVideos={flatFilteredVideos.length}
                    totalFilteredPending={totalFilteredPending}
                    onCollapse={() => setIsRailCollapsed(true)}
                    onSelectChannel={(key) => {
                      setSelectedChannelKey(key);
                      setSelectedVideoId(null);
                    }}
                  />
                </div>
              )}

              {/* Re-open button when rail collapsed on >= 1360px */}
              {viewMode === 'channel' && isRailCollapsed && (
                <div className="hidden min-[1360px]:flex flex-col items-center py-2.5 w-10 border-r border-[#E2E8F0] bg-[#F8FAFC] shrink-0">
                  <button
                    type="button"
                    onClick={() => setIsRailCollapsed(false)}
                    title="Expand channels panel"
                    className="p-1.5 rounded-lg text-[#64748B] hover:text-[#0F172A] hover:bg-white cursor-pointer"
                  >
                    <PanelLeftOpen size={15} />
                  </button>
                </div>
              )}

              {/* Center Video Queue Pane (generous fixed width — never cramped!) */}
              <div className="w-[360px] min-w-[330px] max-w-[400px] h-full shrink-0">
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

              {/* Right Full-Height Video Review Inspector */}
              <div className="flex-1 min-w-0 h-full overflow-hidden">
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
