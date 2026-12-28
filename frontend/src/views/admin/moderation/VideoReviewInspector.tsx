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
  Smartphone,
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
      <div className="rounded-2xl bg-white border border-[#DCE7F6] p-16 text-center text-xs text-[#64748B] shadow-xs">
        <Film size={28} className="mx-auto mb-2 text-slate-300" />
        Select a video to inspect and play.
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
  const posterUrl = toAbsoluteMediaUrl(video.thumbnailUrl || video.thumbnail_url || '');
  const rawTimestamp = video.created_at || video.createdAt;
  const uploadedText = rawTimestamp ? new Date(rawTimestamp).toLocaleString() : 'Unknown';
  const isNearMilestone =
    isPendingVideo(video) &&
    channel &&
    !channel.milestone.rewardPaid &&
    channel.milestone.remaining > 0 &&
    channel.milestone.remaining <= 3;

  const content = (
    <div className="space-y-4">
      {isMobileSheet && (
        <div className="flex items-center justify-between border-b border-[#F1F5F9] pb-3">
          <div className="min-w-0">
            <span className="text-[11px] font-bold text-[#64748B]">
              {video.channel_name || video.creator_name}
            </span>
            <h3 className="text-sm font-bold text-[#0F172A] truncate">{video.title}</h3>
          </div>
          <button
            type="button"
            onClick={onCloseMobile}
            className="p-1.5 rounded-full text-slate-400 hover:text-slate-700 hover:bg-slate-100 cursor-pointer shrink-0"
          >
            <X size={18} />
          </button>
        </div>
      )}

      {/* Orientation-aware player (9:16 for Shorts, 16:9 for Landscape) */}
      <div className="rounded-xl bg-slate-950 overflow-hidden flex items-center justify-center">
        {streamUrl ? (
          <div className={isShort ? 'w-full max-w-[260px] aspect-[9/16] max-h-[420px] mx-auto' : 'w-full aspect-video'}>
            <HLSPlayer
              src={streamUrl}
              poster={posterUrl}
              autoPlay={false}
              className="w-full h-full"
            />
          </div>
        ) : (
          <div className="w-full aspect-video flex flex-col items-center justify-center text-slate-400 gap-2">
            <Film size={32} className="opacity-40" />
            <span className="text-xs">No playable video stream found</span>
          </div>
        )}
      </div>

      {/* Transcode Warning Banners */}
      {isProcessing && (
        <div className="p-2.5 rounded-xl bg-blue-50 border border-blue-200 text-[11px] text-blue-800 flex items-center gap-2">
          <Loader2 size={14} className="animate-spin shrink-0 text-blue-600" />
          <span>Video is still transcoding to HLS. Playback may fall back to the raw upload until ready.</span>
        </div>
      )}
      {isTranscodeFailed && (
        <div className="p-2.5 rounded-xl bg-red-50 border border-red-200 text-[11px] text-red-700 flex items-center gap-2">
          <AlertTriangle size={14} className="shrink-0" />
          <span>HLS transcoding failed for this upload. Check source file before approving.</span>
        </div>
      )}

      {/* Milestone Impact Warning */}
      {isNearMilestone && channel && (
        <div className="p-2.5 rounded-xl bg-amber-50 border border-amber-200 text-[11px] text-amber-900 flex items-center gap-2">
          <Award size={15} className="shrink-0 text-amber-600" />
          <span>
            <strong>Milestone alert:</strong> This channel is {channel.milestone.remaining} approved video
            {channel.milestone.remaining > 1 ? 's' : ''} away from <strong>{channel.milestone.label}</strong>{' '}
            ({channel.milestone.current}/{channel.milestone.target}) · KYC {channel.isKYCVerified ? 'verified' : 'pending'}.
          </span>
        </div>
      )}

      {/* Previous Reject Reason */}
      {video.status === 'rejected' && video.reject_reason && (
        <div className="p-2.5 rounded-xl bg-red-50/80 border border-red-200 text-[11px] text-red-700">
          <span className="font-bold">Rejection reason: </span>
          {video.reject_reason}
        </div>
      )}

      {/* Metadata Header */}
      <div className="space-y-2 border-b border-[#F1F5F9] pb-3">
        <div className="flex items-center gap-2 flex-wrap">
          <span
            className={`px-2 py-0.5 rounded-full text-[10px] font-semibold border ${
              video.status === 'approved'
                ? 'bg-emerald-50 text-emerald-700 border-emerald-200'
                : video.status === 'rejected'
                ? 'bg-red-50 text-red-700 border-red-200'
                : 'bg-amber-50 text-amber-700 border-amber-200'
            }`}
          >
            {video.status === 'approved'
              ? 'Approved'
              : video.status === 'rejected'
              ? 'Rejected'
              : 'Pending Review'}
          </span>
          {isShort && (
            <span className="inline-flex items-center gap-0.5 px-2 py-0.5 rounded-full text-[10px] font-semibold bg-purple-50 text-purple-700 border border-purple-200">
              <Smartphone size={10} /> Short
            </span>
          )}
          <span className="text-[11px] font-semibold text-[#64748B] capitalize">
            {video.category || 'General'}
          </span>
          <span className="text-slate-300">•</span>
          <span className="text-[11px] text-[#64748B] font-mono">
            {formatDuration(video.durationMinutes || video.duration_minutes || 0)}
          </span>
        </div>

        <h2 className="text-sm sm:text-base font-bold text-[#0F172A] leading-snug">{video.title}</h2>

        <div className="flex items-center gap-2 flex-wrap text-[11px] text-[#64748B]">
          <span className="font-semibold text-[#0F172A]">
            {video.channel_name || video.creator_name}
          </span>
          {video.is_kyc_verified && (
            <span className="inline-flex items-center gap-0.5 text-emerald-700 font-semibold">
              <ShieldCheck size={12} /> KYC
            </span>
          )}
          <span>•</span>
          <span className="font-mono">Uploaded {uploadedText}</span>
        </div>
        <p className="text-[10px] font-mono text-slate-400">ID: {video.id}</p>
      </div>

      {/* Description */}
      <div className="space-y-1">
        <span className="text-[10px] font-bold text-[#0F172A] uppercase tracking-wider">Description</span>
        <p className="text-xs text-[#64748B] leading-relaxed max-h-28 overflow-y-auto pr-1 whitespace-pre-wrap">
          {video.description || 'No description provided by creator.'}
        </p>
      </div>

      {/* Actions Bar */}
      <div className="pt-3 border-t border-[#F1F5F9] flex items-center justify-between gap-2 flex-wrap">
        {/* Secondary actions menu (Reset / Delete tucked safely away from Approve) */}
        <div className="relative" ref={menuRef}>
          <button
            type="button"
            disabled={isBusy}
            onClick={() => setMenuOpen((prev) => !prev)}
            className="px-2.5 py-2 rounded-xl border border-[#DCE7F6] text-xs font-semibold text-[#64748B] hover:text-[#0F172A] hover:bg-[#F8FAFC] flex items-center gap-1 cursor-pointer disabled:opacity-40"
            title="More actions"
          >
            <MoreVertical size={14} />
            <span className="hidden sm:inline">More</span>
          </button>

          {menuOpen && (
            <div className="absolute left-0 bottom-full mb-1.5 w-44 rounded-xl bg-white border border-[#DCE7F6] shadow-xl py-1 z-20">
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
            className="flex-1 sm:flex-initial px-4 py-2 text-xs font-semibold rounded-xl border border-red-200 text-red-600 bg-red-50 hover:bg-red-100 flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-40 transition-colors"
          >
            <XCircle size={14} />
            <span>Reject</span>
          </button>
          <button
            type="button"
            onClick={() => onApprove(video)}
            disabled={isBusy || video.status === 'approved'}
            className="flex-1 sm:flex-initial px-5 py-2 text-xs font-semibold rounded-xl bg-[#2563EB] hover:bg-[#1D4ED8] text-white flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-40 transition-colors shadow-xs"
          >
            {isBusy ? <Loader2 size={14} className="animate-spin" /> : <CheckCircle2 size={14} />}
            <span>Approve</span>
          </button>
        </div>
      </div>

      {/* Delete confirmation dialog */}
      {confirmDelete && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/50 backdrop-blur-xs"
          onClick={() => setConfirmDelete(false)}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-3xl bg-white border border-[#DCE7F6] p-5 space-y-4 shadow-2xl"
          >
            <div className="flex items-center gap-2 text-red-600 font-bold text-sm">
              <Trash2 size={16} />
              <span>Delete Video Permanently?</span>
            </div>
            <p className="text-xs text-[#64748B]">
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
                className="px-4 py-2 rounded-xl bg-red-600 hover:bg-red-700 text-white text-xs font-semibold cursor-pointer disabled:opacity-50"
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
        className="fixed inset-0 z-50 lg:hidden flex flex-col justify-end bg-black/60 backdrop-blur-xs"
        onClick={onCloseMobile}
      >
        <div
          onClick={(e) => e.stopPropagation()}
          className="bg-white rounded-t-3xl max-h-[92vh] overflow-y-auto p-5 shadow-2xl"
        >
          {content}
        </div>
      </div>
    );
  }

  return (
    <div className="rounded-2xl bg-white border border-[#DCE7F6] p-5 shadow-xs sticky top-4">
      {content}
    </div>
  );
};
