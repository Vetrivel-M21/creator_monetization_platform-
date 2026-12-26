import React from 'react';
import { X, Heart, MessageCircle, Share2, Check, UserPlus, Eye, Clock, Loader2, AlertTriangle } from 'lucide-react';
import type { Video } from '../../types';
import { HLSPlayer } from '../player/HLSPlayer';
import { toAbsoluteMediaUrl } from '../../utils/thumbnail';

interface TheaterModalProps {
  video: Video | null;
  isOpen: boolean;
  onClose: () => void;
  onLike: (id: string) => void;
  onShare: (video: Video) => void;
  onOpenComments: (video: Video) => void;
  isLiked?: boolean;
  onSubscribe?: (creatorId: string, creatorLabel?: string) => void;
  isSubscribed?: boolean;
}

export const TheaterModal: React.FC<TheaterModalProps> = ({
  video,
  isOpen,
  onClose,
  onLike,
  onShare,
  onOpenComments,
  isLiked = false,
  onSubscribe,
  isSubscribed = false,
}) => {
  if (!isOpen || !video) return null;

  const creatorId = video.user_id || video.creatorId || '';
  const creatorName = video.creatorName || video.creator_name || 'Aura Creator';
  const creatorHandle = video.creatorHandle || video.creator_name?.toLowerCase().replace(/\s+/g, '_') || 'creator';
  const subKey = creatorId || creatorHandle;
  const creatorAvatar = video.creatorAvatar || `https://api.dicebear.com/7.x/bottts/svg?seed=${creatorHandle}`;
  const thumbnailUrl = toAbsoluteMediaUrl(video.thumbnailUrl || video.thumbnail_url);
  const views = video.views ?? video.views_count ?? 0;
  const likes = video.likes ?? video.likes_count ?? 0;
  const commentsCount = video.commentsCount ?? video.comments_count ?? 0;
  const duration = video.duration || `${video.duration_minutes || 10}:00`;
  const durationBucket = (video.durationBucket || '10M').toUpperCase();

  // Build an absolute stream URL with fallback cascade: HLS → progressive MP4
  const hlsUrl = toAbsoluteMediaUrl(video.hlsUrl || video.hls_url);
  const mp4Url = toAbsoluteMediaUrl(video.videoUrl || video.video_url);
  const transcodeStatus = video.transcode_status || video.transcodeStatus || 'ready';
  const isProcessing = transcodeStatus === 'processing' || transcodeStatus === 'pending';
  const isPendingReview = video.status === 'pending' || video.status === 'pending_review' || video.status === 'in_review';

  const streamUrl = isProcessing ? (mp4Url || hlsUrl) : (hlsUrl || mp4Url);
  const hasPlayableUrl = streamUrl.trim() !== '';

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-2 sm:p-6 bg-slate-900/60 backdrop-blur-md animate-fade-in">
      <div className="relative w-full max-w-5xl bg-[#FFFFFF] border border-[#DCE7F6] rounded-2xl sm:rounded-3xl shadow-[0_25px_60px_rgba(220,231,246,0.95)] overflow-y-auto flex flex-col max-h-[94dvh]">
        {/* Top Control Bar */}
        <div className="flex items-center justify-between gap-2 px-3.5 sm:px-6 py-3 border-b border-[#DCE7F6] bg-[#FFFFFF] sticky top-0 z-10">
          <div className="flex flex-wrap items-center gap-2 sm:gap-3 min-w-0">
            <span className="text-[10px] sm:text-[11px] font-bold font-mono px-2.5 py-0.5 rounded-full bg-[#E0EDFF] border border-[#BFDBFE] text-[#1D4ED8]">
              {durationBucket}
            </span>
            <span className="text-[11px] sm:text-xs text-[#64748B] font-mono flex items-center gap-1 font-normal">
              <Eye size={12} /> {views.toLocaleString()} views
            </span>
            <span className="text-[11px] sm:text-xs text-[#64748B] font-mono flex items-center gap-1 font-normal">
              <Clock size={12} /> {duration}
            </span>
            {isProcessing && (
              <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-amber-50 border border-amber-200 text-amber-700 flex items-center gap-1">
                <Loader2 size={10} className="animate-spin" /> Transcoding
              </span>
            )}
            {isPendingReview && (
              <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-amber-50 border border-amber-200 text-amber-700 flex items-center gap-1 font-mono">
                <Clock size={10} /> In Review
              </span>
            )}
          </div>

          <button
            onClick={onClose}
            className="w-8 h-8 shrink-0 rounded-full bg-[#F8FAFC] hover:bg-[#F0F6FF] border border-[#DCE7F6] flex items-center justify-center text-[#64748B] hover:text-[#0F172A] transition-colors cursor-pointer"
          >
            <X size={16} />
          </button>
        </div>

        {/* Video Player Frame with Adaptive Bitrate Streaming */}
        <div className="relative bg-black w-full aspect-video shrink-0 flex items-center justify-center overflow-hidden">
          {hasPlayableUrl ? (
            <HLSPlayer
              src={streamUrl}
              poster={thumbnailUrl || undefined}
              autoPlay
              className="w-full h-full"
            />
          ) : (
            <div className="flex flex-col items-center justify-center gap-3 p-6 text-center">
              {isProcessing ? (
                <>
                  <Loader2 size={32} className="animate-spin text-blue-400" />
                  <p className="text-white text-sm font-semibold">Video is being transcoded…</p>
                  <p className="text-white/60 text-xs">HLS streams will be available shortly.</p>
                </>
              ) : (
                <>
                  <AlertTriangle size={32} className="text-amber-400" />
                  <p className="text-white text-sm font-semibold">Stream unavailable</p>
                  <p className="text-white/60 text-xs">No playable media URL found for this video.</p>
                </>
              )}
            </div>
          )}
        </div>

        {/* Video Metadata & Controls */}
        <div className="p-4 sm:p-6 bg-[#FFFFFF] border-t border-[#DCE7F6] space-y-4">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div className="space-y-2 min-w-0">
              <h1 className="text-base sm:text-xl font-bold tracking-tight text-[#0F172A] line-clamp-2">
                {video.title}
              </h1>
              <div className="flex flex-wrap items-center gap-2.5 sm:gap-3">
                <div className="flex items-center gap-2 min-w-0">
                  <img
                    src={creatorAvatar}
                    alt={creatorName}
                    className="w-7 h-7 rounded-full border border-[#DCE7F6] object-cover shrink-0"
                  />
                  <div className="min-w-0">
                    <span className="text-xs font-semibold text-[#0F172A]">{creatorName}</span>
                    <span className="text-[11px] text-[#64748B] font-mono ml-1.5 font-normal">@{creatorHandle}</span>
                  </div>
                </div>

                {onSubscribe && (
                  <button
                    onClick={() => onSubscribe(subKey, creatorName)}
                    className={`text-xs font-semibold px-3 py-1 rounded-full transition-all flex items-center gap-1.5 cursor-pointer ${
                      isSubscribed
                        ? 'bg-[#F0F6FF] text-[#64748B] border border-[#DCE7F6]'
                        : 'bg-[#2563EB] hover:bg-[#1D4ED8] text-white shadow-sm'
                    }`}
                  >
                    {isSubscribed ? (
                      <>
                        <Check size={12} /> Subscribed
                      </>
                    ) : (
                      <>
                        <UserPlus size={12} /> Subscribe
                      </>
                    )}
                  </button>
                )}
              </div>
            </div>

            {/* Actions */}
            <div className="flex flex-wrap items-center gap-2">
              <button
                onClick={() => onLike(video.id)}
                className={`btn-pill-secondary flex items-center gap-1.5 px-3.5 py-2 text-xs font-semibold cursor-pointer ${
                  isLiked ? 'text-red-500 border-red-200 bg-red-50' : ''
                }`}
              >
                <Heart size={14} className={isLiked ? 'fill-red-500' : ''} />
                <span className="font-mono">{likes}</span>
              </button>

              <button
                onClick={() => onOpenComments(video)}
                className="btn-pill-secondary flex items-center gap-1.5 px-3.5 py-2 text-xs font-semibold cursor-pointer"
              >
                <MessageCircle size={14} />
                <span className="font-mono">{commentsCount} Comments</span>
              </button>

              <button
                onClick={() => onShare(video)}
                className="btn-pill-secondary flex items-center gap-1.5 px-3.5 py-2 text-xs font-semibold cursor-pointer"
              >
                <Share2 size={14} />
                <span>Share</span>
              </button>
            </div>
          </div>
          {video.description && (
            <p className="text-xs text-[#475569] leading-relaxed whitespace-pre-line">
              {video.description}
            </p>
          )}
        </div>
      </div>
    </div>
  );
};
