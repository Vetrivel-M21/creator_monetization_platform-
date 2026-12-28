import React, { useState } from 'react';
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  CheckSquare,
  Square,
  ShieldCheck,
  ExternalLink,
  AlertTriangle,
  Loader2,
  Smartphone,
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

function StatusChip({ status }: { status?: string }) {
  if (status === 'approved') {
    return (
      <span className="px-2 py-0.5 rounded-full text-[10px] font-semibold bg-emerald-50 text-emerald-700 border border-emerald-200 shrink-0">
        Approved
      </span>
    );
  }
  if (status === 'rejected') {
    return (
      <span className="px-2 py-0.5 rounded-full text-[10px] font-semibold bg-red-50 text-red-700 border border-red-200 shrink-0">
        Rejected
      </span>
    );
  }
  return (
    <span className="px-2 py-0.5 rounded-full text-[10px] font-semibold bg-amber-50 text-amber-700 border border-amber-200 shrink-0">
      Pending
    </span>
  );
}

function TranscodeBadge({ status }: { status?: string }) {
  const s = (status || 'ready').toLowerCase();
  if (s === 'processing' || s === 'pending') {
    return (
      <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[9px] font-semibold bg-blue-50 text-blue-700 border border-blue-200">
        <Loader2 size={9} className="animate-spin" /> Processing
      </span>
    );
  }
  if (s === 'failed') {
    return (
      <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[9px] font-semibold bg-red-50 text-red-700 border border-red-200">
        <AlertTriangle size={9} /> Transcode Failed
      </span>
    );
  }
  return null;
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

    return (
      <div
        key={video.id}
        onClick={() => onSelectVideo(video)}
        className={`p-3 flex items-start gap-2.5 transition-colors cursor-pointer text-left ${
          isSelected
            ? 'bg-blue-50/80 border-l-4 border-[#2563EB]'
            : 'hover:bg-[#F8FAFC]'
        }`}
      >
        {/* Bulk checkbox scoped strictly to pending items */}
        {isPending ? (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onToggleBulk(video.id);
            }}
            aria-label={`Select ${video.title}`}
            className="pt-1 text-slate-400 hover:text-[#2563EB] cursor-pointer shrink-0"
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

        {/* Shared VideoThumbnail with automatic MP4 first-frame fallback */}
        <div
          className={`relative rounded-lg overflow-hidden bg-slate-900 shrink-0 border border-[#DCE7F6] ${
            isShort ? 'w-12 h-16' : 'w-20 sm:w-24 aspect-video'
          }`}
        >
          <VideoThumbnail video={video} className="w-full h-full object-cover" />
          <span className="absolute bottom-1 right-1 px-1 py-0.2 rounded bg-black/80 text-[9px] text-white font-mono">
            {formatDuration(video.durationMinutes || video.duration_minutes || 0)}
          </span>
        </div>

        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex items-start justify-between gap-2">
            <h4 className="text-xs font-bold text-[#0F172A] line-clamp-1 leading-snug">
              {video.title}
            </h4>
            <StatusChip status={video.status} />
          </div>

          <div className="flex items-center gap-1.5 flex-wrap text-[10px] text-[#64748B]">
            {isAllChannelsView && (
              <>
                <span className="font-semibold text-[#334155] truncate max-w-[130px]">
                  {video.channel_name || video.creator_name}
                </span>
                <span>•</span>
              </>
            )}
            <span className="capitalize">{video.category || 'general'}</span>
            {isShort && (
              <span className="inline-flex items-center gap-0.5 px-1.5 py-0.2 rounded bg-purple-50 text-purple-700 border border-purple-200 font-bold text-[9px]">
                <Smartphone size={8} /> SHORT
              </span>
            )}
            <TranscodeBadge status={video.transcode_status} />
            <span>•</span>
            <span className="font-mono">
              {isPending ? 'waiting ' : ''}
              {formatRelativeTime(video.created_at || video.createdAt)}
            </span>
          </div>

          {video.status === 'rejected' && video.reject_reason && (
            <p className="text-[10px] text-red-600 line-clamp-1 bg-red-50/60 px-2 py-0.5 rounded-md border border-red-100">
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
    badgeClass: string,
    forceOpen: boolean
  ) => {
    if (items.length === 0) return null;
    const isOpen = forceOpen || expandedSections[key];
    return (
      <div className="border-t border-[#F1F5F9] first:border-t-0">
        <button
          type="button"
          onClick={() => toggleSection(key)}
          className="w-full px-3.5 py-2 bg-[#F8FAFC] hover:bg-[#F1F5F9] flex items-center justify-between text-left cursor-pointer transition-colors"
        >
          <div className="flex items-center gap-2">
            {isOpen ? (
              <ChevronDown size={14} className="text-[#64748B]" />
            ) : (
              <ChevronRight size={14} className="text-[#64748B]" />
            )}
            <span className="text-[11px] font-bold text-[#0F172A]">{label}</span>
            <span className={`px-1.5 py-0.2 rounded-full text-[10px] font-bold border ${badgeClass}`}>
              {items.length}
            </span>
          </div>
          {key === 'pending' && (
            <span
              onClick={(e) => {
                e.stopPropagation();
                onToggleAllPending(pendingIds);
              }}
              className="text-[10px] font-semibold text-[#2563EB] hover:underline flex items-center gap-1"
            >
              {allPendingChecked ? <CheckSquare size={12} /> : <Square size={12} />}
              {allPendingChecked ? 'Unselect all' : 'Select all pending'}
            </span>
          )}
        </button>
        {isOpen && <div className="divide-y divide-[#F1F5F9]">{items.map(renderVideoRow)}</div>}
      </div>
    );
  };

  // Single-status filtered view shouldn't collapse the only visible group
  const onlyOneGroup =
    [pendingVideos.length > 0, approvedVideos.length > 0, rejectedVideos.length > 0].filter(Boolean).length === 1;

  return (
    <div className="rounded-2xl bg-white border border-[#DCE7F6] overflow-hidden shadow-xs flex flex-col max-h-[760px]">
      {showMobileBack && onMobileBack && (
        <button
          type="button"
          onClick={onMobileBack}
          className="px-3.5 py-2.5 border-b border-[#DCE7F6] bg-[#F8FAFC] flex items-center gap-1.5 text-xs font-semibold text-[#2563EB] cursor-pointer"
        >
          <ArrowLeft size={14} />
          <span>All Channels</span>
        </button>
      )}

      {/* Selected Channel Header Card */}
      {channel && !isAllChannelsView ? (
        <div className="p-4 border-b border-[#DCE7F6] bg-gradient-to-r from-[#F8FAFC] to-white space-y-3">
          <div className="flex items-start justify-between gap-3">
            <div className="flex items-center gap-3 min-w-0">
              <div className="w-11 h-11 rounded-2xl bg-[#E0EDFF] border border-[#BFDBFE] overflow-hidden flex items-center justify-center text-sm font-bold text-[#2563EB] shrink-0">
                {channel.channelLogo ? (
                  <img src={channel.channelLogo} alt={channel.channelName} className="w-full h-full object-cover" />
                ) : (
                  <span>{(channel.channelName[0] || 'C').toUpperCase()}</span>
                )}
              </div>
              <div className="min-w-0">
                <div className="flex items-center gap-1.5 flex-wrap">
                  <h3 className="text-sm font-bold text-[#0F172A] truncate">{channel.channelName}</h3>
                  <span className="px-1.5 py-0.2 rounded text-[9px] font-mono uppercase font-bold bg-slate-100 text-slate-700 border border-slate-200">
                    {channel.tier}
                  </span>
                  {channel.isKYCVerified ? (
                    <span className="inline-flex items-center gap-0.5 px-1.5 py-0.2 rounded-full text-[9px] font-semibold bg-emerald-50 text-emerald-700 border border-emerald-200">
                      <ShieldCheck size={10} /> KYC Verified
                    </span>
                  ) : (
                    <span className="px-1.5 py-0.2 rounded-full text-[9px] font-semibold bg-slate-50 text-slate-500 border border-slate-200">
                      KYC Pending
                    </span>
                  )}
                  {channel.accountStatus === 'suspended' && (
                    <span className="inline-flex items-center gap-0.5 px-1.5 py-0.2 rounded-full text-[9px] font-semibold bg-red-50 text-red-700 border border-red-200">
                      <Ban size={10} /> Suspended
                    </span>
                  )}
                </div>
                <p className="text-[11px] text-[#64748B] truncate mt-0.5">
                  {channel.creatorName}
                  {channel.creatorEmail ? ` · ${channel.creatorEmail}` : ''}
                </p>
              </div>
            </div>

            {onJumpToCreator && channel.userId && (
              <button
                type="button"
                onClick={() => onJumpToCreator(channel.userId)}
                className="px-2.5 py-1 rounded-xl bg-white hover:bg-[#F8FAFC] border border-[#DCE7F6] text-[10px] font-semibold text-[#64748B] hover:text-[#2563EB] flex items-center gap-1 cursor-pointer shrink-0"
              >
                <span>Creator</span>
                <ExternalLink size={10} />
              </button>
            )}
          </div>

          {/* Milestone progress + Channel quick approve */}
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
            <div className="flex-1 min-w-0 space-y-1">
              <div className="flex items-center justify-between text-[10px]">
                <span className="font-semibold text-[#334155]">
                  {channel.milestone.label} progress: {channel.milestone.current}/{channel.milestone.target}
                </span>
                <span className="font-mono text-[#64748B]">
                  {channel.milestone.rewardPaid
                    ? 'Paid'
                    : channel.milestone.remaining === 0
                    ? 'Target reached'
                    : `${channel.milestone.remaining} left`}
                </span>
              </div>
              <div className="h-1.5 w-full rounded-full bg-slate-200/80 overflow-hidden">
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
                className="px-3 py-1.5 rounded-xl bg-[#2563EB] hover:bg-[#1D4ED8] text-white text-[11px] font-semibold flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-50 shrink-0 shadow-xs"
              >
                <CheckCircle2 size={13} />
                <span>Approve {channel.pendingCount} Pending</span>
              </button>
            )}
          </div>
        </div>
      ) : (
        <div className="px-3.5 py-2.5 border-b border-[#F1F5F9] bg-[#F8FAFC] flex items-center justify-between text-xs text-[#64748B]">
          <span className="font-bold text-[#0F172A]">
            {isAllChannelsView ? 'All Channels Queue' : 'Videos'}
          </span>
          <span className="font-mono text-[11px]">
            {videos.length} video{videos.length !== 1 ? 's' : ''}
          </span>
        </div>
      )}

      {/* Scrollable Video Sections */}
      <div className="overflow-y-auto flex-1">
        {videos.length === 0 ? (
          <div className="p-10 text-center text-xs text-[#64748B]">
            No videos match the current filter in this channel.
          </div>
        ) : isAllChannelsView && onlyOneGroup ? (
          <div className="divide-y divide-[#F1F5F9]">
            {pendingVideos.length > 0 && (
              <div className="px-3.5 py-2 bg-[#F8FAFC] border-b border-[#F1F5F9] flex items-center justify-between">
                <span className="text-[11px] font-bold text-[#0F172A]">
                  Pending Review ({pendingVideos.length})
                </span>
                <button
                  type="button"
                  onClick={() => onToggleAllPending(pendingIds)}
                  className="text-[10px] font-semibold text-[#2563EB] hover:underline flex items-center gap-1 cursor-pointer"
                >
                  {allPendingChecked ? <CheckSquare size={12} /> : <Square size={12} />}
                  {allPendingChecked ? 'Unselect all' : 'Select all pending'}
                </button>
              </div>
            )}
            {videos.map(renderVideoRow)}
          </div>
        ) : (
          <>
            {renderSection(
              'pending',
              'Pending Review',
              pendingVideos,
              'bg-amber-50 text-amber-800 border-amber-300',
              onlyOneGroup
            )}
            {renderSection(
              'approved',
              'Approved',
              approvedVideos,
              'bg-emerald-50 text-emerald-700 border-emerald-200',
              onlyOneGroup
            )}
            {renderSection(
              'rejected',
              'Rejected',
              rejectedVideos,
              'bg-red-50 text-red-700 border-red-200',
              onlyOneGroup
            )}
          </>
        )}
      </div>
    </div>
  );
};
