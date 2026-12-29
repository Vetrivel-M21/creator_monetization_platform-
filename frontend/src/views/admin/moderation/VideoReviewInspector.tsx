import React, { useState, useRef, useEffect } from 'react';
import {
  CheckCircle2,
  XCircle,
  Film,
  MoreVertical,
  RotateCcw,
  Trash2,
  AlertTriangle,
  Loader2,
  ShieldCheck,
  X,
  Award,
} from 'lucide-react';
import type { AdminVideoItem } from '../../../types';
import type { ChannelGroup } from './moderationGrouping';
import { isPendingVideo } from './moderationGrouping';
import { HLSPlayer } from '../../../components/player/HLSPlayer';
import { formatDuration } from '../../../utils/formatters';
import { toAbsoluteMediaUrl } from '../../../utils/thumbnail';

interface VideoReviewInspectorProps {
  video: AdminVideoItem | null;
  channel?: ChannelGroup | null;
  processingId: string | null;
  isMobileSheet?: boolean;
  onCloseMobile?: () => void;
  onApprove: (video: AdminVideoItem) => void;
  onOpenReject: (video: AdminVideoItem) => void;
  onResetPending: (video: AdminVideoItem) => void;
  onDelete: (video: AdminVideoItem) => void;
}

export const VideoReviewInspector: React.FC<VideoReviewInspectorProps> = ({
  video,
  channel,
  processingId,
  isMobileSheet = false,
  onCloseMobile,
  onApprove,
  onOpenReject,
  onResetPending,
  onDelete,
}) => {
  const [menuOpen, setMenuOpen] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const menuRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    setMenuOpen(false);
    setConfirmDelete(false);
  }, [video?.id]);

  useEffect(() => {
    if (!menuOpen) return;
    const handleClick = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    };
    document.addEventListener('mousedown', handleClick);
    return () => document.removeEventListener('mousedown', handleClick);
  }, [menuOpen]);

  if (!video) {
    return (
      <div className="h-full flex flex-col items-center justify-center bg-[#F8FAFC] p-12 text-center text-xs text-[#64748B]">
        <Film size={28} className="mb-2 text-slate-300" />
        <p className="font-medium text-[#334155]">No video selected</p>
        <p className="text-[11px] text-[#94A3B8] mt-0.5">Choose a video from the queue to review and moderate.</p>
      </div>
    );
  }

  const isBusy = processingId === video.id;
  const isShort = (video.video_type || '').toLowerCase() === 'short';
  const transcodeStatus = (video.transcode_status || 'ready').toLowerCase();
  const isProcessing = transcodeStatus === 'processing' || transcodeStatus === 'pending';
  const isTranscodeFailed = transcodeStatus === 'failed';
  const streamUrl = toAbsoluteMediaUrl(
    video.hlsUrl || video.hls_url || video.videoUrl || video.video_url || ''
  );
  const isHlsSource = streamUrl.includes('.m3u8') || streamUrl.includes('/playback/');
  const posterUrl = toAbsoluteMediaUrl(video.thumbnailUrl || video.thumbnail_url || '');
  const rawTimestamp = video.created_at || video.createdAt;
  const uploadedText = rawTimestamp ? new Date(rawTimestamp).toLocaleString() : 'Unknown';
  const isNearMilestone =
    isPendingVideo(video) &&
    channel &&
    !channel.milestone.rewardPaid &&
    channel.milestone.remaining > 0 &&
    channel.milestone.remaining <= 3;

  const statusText =
    video.status === 'approved'
      ? 'Approved'
      : video.status === 'rejected'
      ? 'Rejected'
      : 'Pending Review';

  const statusChipClass =
    video.status === 'approved'
      ? 'bg-emerald-50 text-emerald-700 border-emerald-200'
      : video.status === 'rejected'
      ? 'bg-red-50 text-red-700 border-red-200'
      : 'bg-amber-50 text-amber-800 border-amber-200';

  const bodyContent = (
    <div className="flex flex-col h-full min-h-0">
      {/* Mobile sheet header */}
      {isMobileSheet && (
        <div className="px-5 py-3.5 border-b border-[#E2E8F0] flex items-center justify-between gap-2 shrink-0">
          <div className="min-w-0">
            <span className="text-[11px] font-medium text-[#64748B]">
              {video.channel_name || video.creator_name}
            </span>
            <h3 className="text-sm font-bold text-[#0F172A] truncate">{video.title}</h3>
          </div>
          <button
            type="button"
            onClick={onCloseMobile}
            className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 hover:bg-slate-100 cursor-pointer shrink-0"
          >
            <X size={18} />
          </button>
        </div>
      )}

      {/* Scrollable Video + Metadata Content */}
      <div className="flex-1 min-h-0 overflow-y-auto px-5 py-4 space-y-4">
        {/* Clean Player Frame (Source badge moved cleanly below frame) */}
        <div className="w-full rounded-xl bg-slate-950 overflow-hidden flex items-center justify-center">
          {streamUrl ? (
            <div
              className={
                isShort
                  ? 'w-full max-w-[260px] aspect-[9/16] max-h-[380px] mx-auto'
                  : 'w-full aspect-video max-h-[380px]'
              }
            >
              <HLSPlayer
                src={streamUrl}
                poster={posterUrl}
                autoPlay={false}
                showSourceBadge={false}
                className="w-full h-full"
              />
            </div>
          ) : (
            <div className="w-full aspect-video max-h-[300px] flex flex-col items-center justify-center text-slate-400 gap-2">
              <Film size={32} className="opacity-40" />
              <span className="text-xs">No playable video stream found</span>
            </div>
          )}
        </div>

        {/* Status Alerts */}
        {isProcessing && (
          <div className="px-3 py-2 rounded-lg bg-blue-50 border border-blue-200 text-xs text-blue-800 flex items-center gap-2">
            <Loader2 size={14} className="animate-spin shrink-0 text-blue-600" />
            <span>Transcoding to HLS in progress. Preview may use the raw uploaded file until complete.</span>
          </div>
        )}
        {isTranscodeFailed && (
          <div className="px-3 py-2 rounded-lg bg-red-50 border border-red-200 text-xs text-red-700 flex items-center gap-2">
            <AlertTriangle size={14} className="shrink-0" />
            <span>HLS transcoding failed for this upload. Check playback before approving.</span>
          </div>
        )}
        {isNearMilestone && channel && (
          <div className="px-3 py-2 rounded-lg bg-amber-50 border border-amber-200 text-xs text-amber-900 flex items-center gap-2">
            <Award size={14} className="shrink-0 text-amber-600" />
            <span>
              <strong>Milestone impact:</strong> {channel.milestone.remaining} approval
              {channel.milestone.remaining > 1 ? 's' : ''} away from <strong>{channel.milestone.label}</strong>{' '}
              ({channel.milestone.current}/{channel.milestone.target}) · KYC {channel.isKYCVerified ? 'verified' : 'pending'}.
            </span>
          </div>
        )}
        {video.status === 'rejected' && video.reject_reason && (
          <div className="px-3 py-2 rounded-lg bg-red-50 border border-red-200 text-xs text-red-700">
            <span className="font-semibold">Rejection reason: </span>
            {video.reject_reason}
          </div>
        )}

        {/* Title & Structured Metadata */}
        <div className="space-y-2 pb-3 border-b border-[#E2E8F0]">
          <div className="flex items-center gap-2 flex-wrap">
            <span className={`px-2 py-0.5 rounded-full text-[10px] font-semibold border ${statusChipClass}`}>
              {statusText}
            </span>
            <span className="px-2 py-0.5 rounded-full text-[10px] font-medium bg-[#F1F5F9] text-[#475569]">
              {isShort ? 'Short · 9:16' : 'Landscape · 16:9'}
            </span>
            <span className="px-2 py-0.5 rounded-full text-[10px] font-medium bg-[#F1F5F9] text-[#475569]">
              {isHlsSource ? 'HLS Stream' : 'Direct MP4'}
            </span>
            <span className="text-[11px] font-mono text-[#64748B]">
              {formatDuration(video.durationMinutes || video.duration_minutes || 0)}
            </span>
          </div>

          <h2 className="text-base font-bold text-[#0F172A] leading-snug">{video.title}</h2>

          <div className="flex items-center gap-2 flex-wrap text-xs text-[#64748B]">
            <span className="font-semibold text-[#0F172A]">
              {video.channel_name || video.creator_name}
            </span>
            {video.is_kyc_verified && (
              <span className="inline-flex items-center gap-0.5 text-emerald-700 font-medium text-[11px]">
                <ShieldCheck size={12} /> KYC verified
              </span>
            )}
            <span className="text-slate-300">·</span>
            <span className="capitalize">{video.category || 'General'}</span>
            <span className="text-slate-300">·</span>
            <span>{uploadedText}</span>
          </div>
          <p className="text-[10px] font-mono text-[#94A3B8]">ID: {video.id}</p>
        </div>

        {/* Description */}
        <div className="space-y-1">
          <span className="text-[11px] font-semibold text-[#475569]">Description</span>
          <p className="text-xs text-[#475569] leading-relaxed whitespace-pre-wrap">
            {video.description || 'No description provided by creator.'}
          </p>
        </div>
      </div>

      {/* Sticky Bottom Decision Bar (Always Visible Above the Fold) */}
      <div className="px-5 py-3 border-t border-[#E2E8F0] bg-white flex items-center justify-between gap-2.5 shrink-0">
        <div className="relative" ref={menuRef}>
          <button
            type="button"
            disabled={isBusy}
            onClick={() => setMenuOpen((prev) => !prev)}
            className="px-2.5 py-2 rounded-lg border border-[#E2E8F0] text-xs font-medium text-[#475569] hover:text-[#0F172A] hover:bg-[#F8FAFC] flex items-center gap-1 cursor-pointer disabled:opacity-40"
            title="More actions"
          >
            <MoreVertical size={14} />
            <span className="hidden sm:inline">More</span>
          </button>

          {menuOpen && (
            <div className="absolute left-0 bottom-full mb-1.5 w-44 rounded-xl bg-white border border-[#E2E8F0] shadow-xl py-1 z-20">
              {!isPendingVideo(video) && (
                <button
                  type="button"
                  onClick={() => {
                    setMenuOpen(false);
                    onResetPending(video);
                  }}
                  className="w-full px-3 py-2 text-left text-xs font-medium text-[#0F172A] hover:bg-[#F8FAFC] flex items-center gap-2 cursor-pointer"
                >
                  <RotateCcw size={13} className="text-[#2563EB]" />
                  Move to Pending
                </button>
              )}
              <button
                type="button"
                onClick={() => {
                  setMenuOpen(false);
                  setConfirmDelete(true);
                }}
                className="w-full px-3 py-2 text-left text-xs font-medium text-red-600 hover:bg-red-50 flex items-center gap-2 cursor-pointer"
              >
                <Trash2 size={13} />
                Delete Permanently
              </button>
            </div>
          )}
        </div>

        <div className="flex items-center gap-2 flex-1 sm:flex-initial justify-end">
          <button
            type="button"
            onClick={() => onOpenReject(video)}
            disabled={isBusy || video.status === 'rejected'}
            className="flex-1 sm:flex-initial px-4 py-2 text-xs font-semibold rounded-lg border border-red-200 text-red-600 bg-white hover:bg-red-50 flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-40 transition-colors"
          >
            <XCircle size={14} />
            <span>Reject</span>
            <kbd className="hidden md:inline ml-0.5 px-1 py-0.2 rounded bg-red-50 text-[9px] font-mono text-red-500 border border-red-200">R</kbd>
          </button>
          <button
            type="button"
            onClick={() => onApprove(video)}
            disabled={isBusy || video.status === 'approved'}
            className="flex-1 sm:flex-initial px-4 py-2 text-xs font-semibold rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-40 transition-colors"
          >
            {isBusy ? <Loader2 size={14} className="animate-spin" /> : <CheckCircle2 size={14} />}
            <span>Approve</span>
            <kbd className="hidden md:inline ml-0.5 px-1 py-0.2 rounded bg-white/15 text-[9px] font-mono text-blue-100">A</kbd>
          </button>
        </div>
      </div>

      {/* Delete Confirmation Modal */}
      {confirmDelete && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/50 backdrop-blur-[1px]"
          onClick={() => setConfirmDelete(false)}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-2xl bg-white border border-[#E2E8F0] p-5 space-y-4 shadow-2xl"
          >
            <div className="flex items-center gap-2 text-red-600 font-bold text-sm">
              <Trash2 size={16} />
              <span>Delete Video Permanently?</span>
            </div>
            <p className="text-xs text-[#475569]">
              <strong className="text-[#0F172A]">{video.title}</strong> will be permanently removed from the platform. This cannot be undone.
            </p>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setConfirmDelete(false)}
                className="px-4 py-2 text-xs font-semibold text-[#64748B] cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={isBusy}
                onClick={() => {
                  setConfirmDelete(false);
                  onDelete(video);
                }}
                className="px-4 py-2 rounded-lg bg-red-600 hover:bg-red-700 text-white text-xs font-semibold cursor-pointer disabled:opacity-50"
              >
                Delete Video
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );

  if (isMobileSheet) {
    return (
      <div
        className="fixed inset-0 z-50 lg:hidden flex flex-col justify-end bg-black/60 backdrop-blur-[1px]"
        onClick={onCloseMobile}
      >
        <div
          onClick={(e) => e.stopPropagation()}
          className="bg-white rounded-t-2xl max-h-[92vh] h-[88vh] flex flex-col overflow-hidden shadow-2xl"
        >
          {bodyContent}
        </div>
      </div>
    );
  }

  return <div className="h-full bg-white flex flex-col min-h-0">{bodyContent}</div>;
};
