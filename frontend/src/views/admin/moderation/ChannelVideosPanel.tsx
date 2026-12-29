import React, { useState } from 'react';
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  CheckSquare,
  Square,
  ExternalLink,
  AlertTriangle,
  Loader2,
  Ban,
  ArrowLeft,
} from 'lucide-react';
import type { AdminVideoItem } from '../../../types';
import type { ChannelGroup } from './moderationGrouping';
import { isPendingVideo } from './moderationGrouping';
import { VideoThumbnail } from '../../../components/common/VideoThumbnail';
import { formatDuration } from '../../../utils/formatters';
import { formatRelativeTime } from '../../../utils/thumbnail';

interface ChannelVideosPanelProps {
  channel: ChannelGroup | null;
  videos: AdminVideoItem[];
  isAllChannelsView: boolean;
  selectedVideoId: string | null;
  selectedBulkIds: Set<string>;
  isBulkProcessing: boolean;
  showMobileBack?: boolean;
  onMobileBack?: () => void;
  onSelectVideo: (video: AdminVideoItem) => void;
  onToggleBulk: (videoId: string) => void;
  onToggleAllPending: (pendingIds: string[]) => void;
  onApproveChannelPending: (channel: ChannelGroup) => void;
  onJumpToCreator?: (userId: string) => void;
}

function StatusBadge({ status }: { status?: string }) {
  if (status === 'approved') {
    return <span className="w-2 h-2 rounded-full bg-emerald-500 shrink-0" title="Approved" />;
  }
  if (status === 'rejected') {
    return <span className="w-2 h-2 rounded-full bg-red-500 shrink-0" title="Rejected" />;
  }
  return <span className="w-2 h-2 rounded-full bg-amber-400 shrink-0" title="Pending Review" />;
}

export const ChannelVideosPanel: React.FC<ChannelVideosPanelProps> = ({
  channel,
  videos,
  isAllChannelsView,
  selectedVideoId,
  selectedBulkIds,
  isBulkProcessing,
  showMobileBack = false,
  onMobileBack,
  onSelectVideo,
  onToggleBulk,
  onToggleAllPending,
  onApproveChannelPending,
  onJumpToCreator,
}) => {
  const [expandedSections, setExpandedSections] = useState<Record<string, boolean>>({
    pending: true,
    approved: false,
    rejected: true,
  });

  const toggleSection = (key: string) => {
    setExpandedSections((prev) => ({ ...prev, [key]: !prev[key] }));
  };

  const pendingVideos = videos.filter(isPendingVideo);
  const approvedVideos = videos.filter((v) => v.status === 'approved');
  const rejectedVideos = videos.filter((v) => v.status === 'rejected');

  const pendingIds = pendingVideos.map((v) => v.id);
  const allPendingChecked =
    pendingIds.length > 0 && pendingIds.every((id) => selectedBulkIds.has(id));

  const renderVideoRow = (video: AdminVideoItem) => {
    const isSelected = selectedVideoId === video.id;
    const isPending = isPendingVideo(video);
    const isChecked = selectedBulkIds.has(video.id);
    const isShort = (video.video_type || '').toLowerCase() === 'short';
    const transcode = (video.transcode_status || 'ready').toLowerCase();

    return (
      <div
        key={video.id}
        onClick={() => onSelectVideo(video)}
        className={`px-3.5 py-3 flex items-start gap-2.5 transition-colors cursor-pointer text-left ${
          isSelected
            ? 'bg-[#EFF6FF] shadow-[inset_3px_0_0_#2563EB]'
            : 'hover:bg-[#F8FAFC]'
        }`}
      >
        {isPending ? (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onToggleBulk(video.id);
            }}
            aria-label={`Select ${video.title}`}
            className="pt-1 text-slate-300 hover:text-[#2563EB] cursor-pointer shrink-0"
          >
            {isChecked ? (
              <CheckSquare size={15} className="text-[#2563EB]" />
            ) : (
              <Square size={15} />
            )}
          </button>
        ) : (
          <div className="w-[15px] shrink-0" />
        )}

        {/* Crisp thumbnail with automatic MP4 first-frame fallback */}
        <div
          className={`relative rounded-lg overflow-hidden bg-slate-900 shrink-0 ${
            isShort ? 'w-11 h-[62px]' : 'w-[104px] aspect-video'
          }`}
        >
          <VideoThumbnail video={video} className="w-full h-full object-cover" />
          <span className="absolute bottom-1 right-1 px-1 py-0.2 rounded bg-black/80 text-[9px] text-white font-mono leading-tight">
            {formatDuration(video.durationMinutes || video.duration_minutes || 0)}
          </span>
        </div>

        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex items-start justify-between gap-2">
            <h4 className="text-[13px] font-semibold text-[#0F172A] line-clamp-2 leading-snug">
              {video.title}
            </h4>
            <div className="pt-1.5 shrink-0">
              <StatusBadge status={video.status} />
            </div>
          </div>

          <div className="flex items-center gap-1.5 flex-wrap text-[11px] text-[#64748B]">
            {isAllChannelsView && (
              <>
                <span className="font-medium text-[#334155] truncate max-w-[120px]">
                  {video.channel_name || video.creator_name}
                </span>
                <span className="text-slate-300">·</span>
              </>
            )}
            <span className="capitalize">{video.category || 'General'}</span>
            {isShort && (
              <>
                <span className="text-slate-300">·</span>
                <span className="text-purple-700 font-medium">Short</span>
              </>
            )}
            <span className="text-slate-300">·</span>
            <span className="text-[#94A3B8]">
              {formatRelativeTime(video.created_at || video.createdAt)}
            </span>
          </div>

          {(transcode === 'processing' || transcode === 'pending') && (
            <div className="inline-flex items-center gap-1 text-[10px] font-medium text-blue-700">
              <Loader2 size={10} className="animate-spin" /> Transcoding
            </div>
          )}
          {transcode === 'failed' && (
            <div className="inline-flex items-center gap-1 text-[10px] font-medium text-red-600">
              <AlertTriangle size={10} /> Transcode failed
            </div>
          )}
          {video.status === 'rejected' && video.reject_reason && (
            <p className="text-[10px] text-red-600 line-clamp-1">
              Reason: {video.reject_reason}
            </p>
          )}
        </div>
      </div>
    );
  };

  const renderSection = (
    key: 'pending' | 'approved' | 'rejected',
    label: string,
    items: AdminVideoItem[],
    dotClass: string,
    forceOpen: boolean
  ) => {
    if (items.length === 0) return null;
    const isOpen = forceOpen || expandedSections[key];
    return (
      <div className="border-t border-[#E2E8F0] first:border-t-0">
        <button
          type="button"
          onClick={() => toggleSection(key)}
          className="w-full px-3.5 py-2 bg-[#F8FAFC] hover:bg-[#F1F5F9] flex items-center justify-between gap-2 text-left cursor-pointer transition-colors"
        >
          <div className="flex items-center gap-2 min-w-0">
            {isOpen ? (
              <ChevronDown size={13} className="text-[#64748B] shrink-0" />
            ) : (
              <ChevronRight size={13} className="text-[#64748B] shrink-0" />
            )}
            <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${dotClass}`} />
            <span className="text-[11px] font-bold text-[#334155] truncate">{label}</span>
            <span className="text-[11px] font-mono text-[#64748B] shrink-0">({items.length})</span>
          </div>
          {key === 'pending' && (
            <span
              onClick={(e) => {
                e.stopPropagation();
                onToggleAllPending(pendingIds);
              }}
              className="text-[11px] font-medium text-[#2563EB] hover:underline whitespace-nowrap shrink-0 flex items-center gap-1"
            >
              {allPendingChecked ? <CheckSquare size={12} /> : <Square size={12} />}
              {allPendingChecked ? 'Clear' : 'Select all'}
            </span>
          )}
        </button>
        {isOpen && <div className="divide-y divide-[#F1F5F9]">{items.map(renderVideoRow)}</div>}
      </div>
    );
  };

  const onlyOneGroup =
    [pendingVideos.length > 0, approvedVideos.length > 0, rejectedVideos.length > 0].filter(Boolean).length === 1;

  return (
    <div className="h-full flex flex-col bg-white border-r border-[#E2E8F0]">
      {showMobileBack && onMobileBack && (
        <button
          type="button"
          onClick={onMobileBack}
          className="px-4 py-2.5 border-b border-[#E2E8F0] bg-[#F8FAFC] flex items-center gap-1.5 text-xs font-semibold text-[#2563EB] cursor-pointer shrink-0"
        >
          <ArrowLeft size={14} />
          <span>All Channels</span>
        </button>
      )}

      {/* Clean 2-Row Channel Header (Guaranteed Zero Overlap at Every Width) */}
      {channel && !isAllChannelsView ? (
        <div className="px-4 py-3 border-b border-[#E2E8F0] bg-white space-y-2.5 shrink-0">
          {/* Row 1: Identity + Creator link */}
          <div className="flex items-center justify-between gap-3">
            <div className="flex items-center gap-2.5 min-w-0">
              <div className="w-9 h-9 rounded-full bg-slate-100 border border-[#E2E8F0] overflow-hidden flex items-center justify-center text-xs font-bold text-[#334155] shrink-0">
                {channel.channelLogo ? (
                  <img src={channel.channelLogo} alt={channel.channelName} className="w-full h-full object-cover" />
                ) : (
                  <span>{(channel.channelName[0] || 'C').toUpperCase()}</span>
                )}
              </div>
              <div className="min-w-0">
                <h3 className="text-[13px] font-bold text-[#0F172A] truncate leading-tight">
                  {channel.channelName}
                </h3>
                <div className="flex items-center gap-1.5 text-[11px] text-[#64748B] truncate mt-0.5">
                  <span className="capitalize">{channel.tier}</span>
                  <span className="text-slate-300">·</span>
                  <span className={channel.isKYCVerified ? 'text-emerald-700 font-medium' : 'text-[#64748B]'}>
                    {channel.isKYCVerified ? 'KYC verified' : 'KYC pending'}
                  </span>
                  {channel.accountStatus === 'suspended' && (
                    <>
                      <span className="text-slate-300">·</span>
                      <span className="inline-flex items-center gap-0.5 text-red-600 font-semibold">
                        <Ban size={10} /> Blocked
                      </span>
                    </>
                  )}
                </div>
              </div>
            </div>

            {onJumpToCreator && channel.userId && (
              <button
                type="button"
                onClick={() => onJumpToCreator(channel.userId)}
                className="px-2 py-1 rounded-lg hover:bg-[#F1F5F9] text-[11px] font-medium text-[#64748B] hover:text-[#2563EB] flex items-center gap-1 cursor-pointer shrink-0 whitespace-nowrap"
              >
                <span>Creator</span>
                <ExternalLink size={11} />
              </button>
            )}
          </div>

          {/* Row 2: Quota bar (left) + Approve All CTA (right, never collides) */}
          <div className="flex items-center justify-between gap-3">
            <div className="flex-1 min-w-0 space-y-1">
              <div className="flex items-center justify-between gap-2 text-[10px] text-[#64748B]">
                <span className="truncate font-medium">
                  {channel.milestone.label}: {channel.milestone.current}/{channel.milestone.target}
                </span>
                <span className="font-mono shrink-0">
                  {channel.milestone.rewardPaid ? 'Paid' : `${channel.milestone.percent}%`}
                </span>
              </div>
              <div className="h-1.5 w-full rounded-full bg-slate-100 overflow-hidden">
                <div
                  className="h-full bg-[#2563EB] rounded-full transition-all"
                  style={{ width: `${channel.milestone.percent}%` }}
                />
              </div>
            </div>

            {channel.pendingCount > 0 && (
              <button
                type="button"
                disabled={isBulkProcessing}
                onClick={() => onApproveChannelPending(channel)}
                className="px-2.5 py-1.5 rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white text-[11px] font-semibold flex items-center gap-1 cursor-pointer disabled:opacity-50 shrink-0 whitespace-nowrap"
              >
                <CheckCircle2 size={12} />
                <span>Approve {channel.pendingCount}</span>
              </button>
            )}
          </div>
        </div>
      ) : (
        <div className="px-3.5 h-10 border-b border-[#E2E8F0] bg-[#F8FAFC] flex items-center justify-between text-xs shrink-0">
          <span className="text-[11px] font-bold uppercase tracking-wider text-[#64748B]">
            All Videos ({videos.length})
          </span>
          {pendingVideos.length > 0 && (
            <button
              type="button"
              onClick={() => onToggleAllPending(pendingIds)}
              className="text-[11px] font-medium text-[#2563EB] hover:underline flex items-center gap-1 cursor-pointer whitespace-nowrap"
            >
              {allPendingChecked ? <CheckSquare size={12} /> : <Square size={12} />}
              {allPendingChecked ? 'Clear' : 'Select all pending'}
            </button>
          )}
        </div>
      )}

      {/* Scrollable Video List */}
      <div className="flex-1 overflow-y-auto">
        {videos.length === 0 ? (
          <div className="p-10 text-center text-xs text-[#64748B]">
            No videos match the current filter in this channel.
          </div>
        ) : isAllChannelsView && onlyOneGroup ? (
          <div className="divide-y divide-[#F1F5F9]">
            {videos.map(renderVideoRow)}
          </div>
        ) : (
          <>
            {renderSection('pending', 'Pending Review', pendingVideos, 'bg-amber-400', onlyOneGroup)}
            {renderSection('approved', 'Approved', approvedVideos, 'bg-emerald-500', onlyOneGroup)}
            {renderSection('rejected', 'Rejected', rejectedVideos, 'bg-red-500', onlyOneGroup)}
          </>
        )}
      </div>
    </div>
  );
};
