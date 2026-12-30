import React, { useState, useEffect, useRef } from 'react';
import {
  X,
  Upload,
  Film,
  AlertCircle,
  CheckCircle2,
  Image as ImageIcon,
  Tv,
  Smartphone,
  Clock,
  RefreshCw,
  Award,
  Loader2,
  Sparkles,
} from 'lucide-react';
import { videoService } from '../../services/videoService';
import { authService } from '../../services/authService';
import { categoryService } from '../../services/adminService';
import type { Category, QuotaProgress } from '../../types';

interface UploadModalProps {
  isOpen: boolean;
  quota?: QuotaProgress | null;
  onClose: () => void;
  onUploadSuccess: () => void;
}

interface DetectedMediaMeta {
  durationSec: number;
  width: number;
  height: number;
}

interface BucketMatch {
  key: '30m' | '20m' | '10m' | '5m' | '2m';
  label: string;
  count: number | null;
  target: number | null;
}

function formatExactTime(totalSeconds: number): string {
  const s = Math.max(0, Math.floor(totalSeconds));
  const hrs = Math.floor(s / 3600);
  const mins = Math.floor((s % 3600) / 60);
  const secs = s % 60;
  if (hrs > 0) {
    return `${hrs}:${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
  }
  return `${mins}:${String(secs).padStart(2, '0')}`;
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 MB';
  const mb = bytes / (1024 * 1024);
  if (mb >= 1024) return `${(mb / 1024).toFixed(2)} GB`;
  return `${mb.toFixed(1)} MB`;
}

function matchQuotaBucket(durationSec: number, quota?: QuotaProgress | null): BucketMatch {
  const mins = durationSec / 60;
  if (mins >= 30) {
    return {
      key: '30m',
      label: '30+ Min',
      count: quota?.bucket30mCount ?? null,
      target: quota?.bucket30mTarget ?? null,
    };
  }
  if (mins >= 20) {
    return {
      key: '20m',
      label: '20–29 Min',
      count: quota?.bucket20mCount ?? null,
      target: quota?.bucket20mTarget ?? null,
    };
  }
  if (mins >= 10) {
    return {
      key: '10m',
      label: '10–19 Min',
      count: quota?.bucket10mCount ?? null,
      target: quota?.bucket10mTarget ?? null,
    };
  }
  if (mins >= 5) {
    return {
      key: '5m',
      label: '5–9 Min',
      count: quota?.bucket5mCount ?? null,
      target: quota?.bucket5mTarget ?? null,
    };
  }
  return {
    key: '2m',
    label: '2–4 Min',
    count: quota?.bucket2mCount ?? null,
    target: quota?.bucket2mTarget ?? null,
  };
}

export const UploadModal: React.FC<UploadModalProps> = ({
  isOpen,
  quota,
  onClose,
  onUploadSuccess,
}) => {
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [categories, setCategories] = useState<Category[]>([]);
  const [category, setCategory] = useState('self');

  const [rawVideoFile, setRawVideoFile] = useState<File | null>(null);
  const [videoObjectUrl, setVideoObjectUrl] = useState('');
  const [detectedMeta, setDetectedMeta] = useState<DetectedMediaMeta | null>(null);
  const [isProbing, setIsProbing] = useState(false);
  const [autoFrameUrl, setAutoFrameUrl] = useState('');
  const [videoType, setVideoType] = useState<'landscape' | 'short'>('landscape');
  const [formatOverridden, setFormatOverridden] = useState(false);
  const [isDragOver, setIsDragOver] = useState(false);

  const [rawThumbnailFile, setRawThumbnailFile] = useState<File | null>(null);
  const [thumbnailObjectUrl, setThumbnailObjectUrl] = useState('');
  const [thumbnailFileName, setThumbnailFileName] = useState<string | null>(null);

  const [isSubmitting, setIsSubmitting] = useState(false);
  const [uploadPercent, setUploadPercent] = useState(0);
  const [uploadLoaded, setUploadLoaded] = useState(0);
  const [uploadTotal, setUploadTotal] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState(false);

  const videoInputRef = useRef<HTMLInputElement | null>(null);
  const thumbInputRef = useRef<HTMLInputElement | null>(null);
  const xhrRef = useRef<XMLHttpRequest | null>(null);
  const videoUrlRef = useRef<string>('');
  const thumbUrlRef = useRef<string>('');

  const revokeUrl = (url: string) => {
    if (url && url.startsWith('blob:')) {
      URL.revokeObjectURL(url);
    }
  };

  const resetAllState = () => {
    revokeUrl(videoUrlRef.current);
    revokeUrl(thumbUrlRef.current);
    videoUrlRef.current = '';
    thumbUrlRef.current = '';
    setTitle('');
    setDescription('');
    setRawVideoFile(null);
    setVideoObjectUrl('');
    setDetectedMeta(null);
    setIsProbing(false);
    setAutoFrameUrl('');
    setVideoType('landscape');
    setFormatOverridden(false);
    setRawThumbnailFile(null);
    setThumbnailObjectUrl('');
    setThumbnailFileName(null);
    setIsSubmitting(false);
    setUploadPercent(0);
    setUploadLoaded(0);
    setUploadTotal(0);
    setError(null);
    setSuccess(false);
    xhrRef.current = null;
  };

  useEffect(() => {
    if (!isOpen) {
      resetAllState();
      return;
    }
    categoryService
      .fetchCategories()
      .then((cats) => {
        if (cats && cats.length > 0) {
          setCategories(cats);
          setCategory((prev) =>
            cats.some((c) => c.slug === prev) ? prev : cats[0].slug
          );
        }
      })
      .catch((err) => console.error('Failed to fetch categories:', err));
  }, [isOpen]);

  useEffect(() => {
    return () => {
      revokeUrl(videoUrlRef.current);
      revokeUrl(thumbUrlRef.current);
    };
  }, []);

  if (!isOpen) return null;

  const probeLocalVideo = (file: File, objUrl: string) => {
    setIsProbing(true);
    setDetectedMeta(null);
    setAutoFrameUrl('');

    const probeEl = document.createElement('video');
    probeEl.preload = 'metadata';
    probeEl.muted = true;
    probeEl.playsInline = true;
    probeEl.src = objUrl;

    let finished = false;
    const finish = (meta: DetectedMediaMeta | null) => {
      if (finished) return;
      finished = true;
      probeEl.removeAttribute('src');
      probeEl.load();
      setIsProbing(false);
      if (meta) {
        setDetectedMeta(meta);
        const inferredType: 'landscape' | 'short' =
          meta.height > meta.width && meta.width > 0 ? 'short' : 'landscape';
        setVideoType(inferredType);
        setFormatOverridden(false);
      }
    };

    probeEl.onloadedmetadata = () => {
      const meta: DetectedMediaMeta = {
        durationSec: Number.isFinite(probeEl.duration) ? probeEl.duration : 0,
        width: probeEl.videoWidth || 0,
        height: probeEl.videoHeight || 0,
      };
      if (meta.durationSec > 0 && meta.width > 0 && meta.height > 0) {
        const seekTime = Math.min(0.5, Math.max(0.05, meta.durationSec * 0.1));
        probeEl.currentTime = seekTime;
        probeEl.onseeked = () => {
          try {
            const canvas = document.createElement('canvas');
            const scale = Math.min(1, 640 / Math.max(meta.width, meta.height));
            canvas.width = Math.max(1, Math.round(meta.width * scale));
            canvas.height = Math.max(1, Math.round(meta.height * scale));
            const ctx = canvas.getContext('2d');
            if (ctx) {
              ctx.drawImage(probeEl, 0, 0, canvas.width, canvas.height);
              setAutoFrameUrl(canvas.toDataURL('image/jpeg', 0.78));
            }
          } catch {
            // Non-fatal: browser preview still renders live video
          }
          finish(meta);
        };
        setTimeout(() => finish(meta), 1200);
      } else {
        finish(meta);
      }
    };

    probeEl.onerror = () => {
      finish(null);
      setError('Could not read preview metadata for this file. Server will verify duration after upload.');
    };

    // Pre-fill a readable title from filename if empty
    if (!title.trim()) {
      const cleanName = file.name
        .replace(/\.[^/.]+$/, '')
        .replace(/[_-]+/g, ' ')
        .trim()
        .slice(0, 120);
      if (cleanName.length >= 3) {
        setTitle(cleanName);
      }
    }
  };

  const applyVideoFile = (file: File) => {
    if (!file.type.startsWith('video/') && !/\.(mp4|webm|mov|mkv)$/i.test(file.name)) {
      setError('Please select a valid video file (.mp4, .webm, or .mov).');
      return;
    }
    if (file.size > 1024 * 1024 * 1024) {
      setError('File exceeds the 1 GB upload limit. Please compress and retry.');
      return;
    }
    revokeUrl(videoUrlRef.current);
    const nextUrl = URL.createObjectURL(file);
    videoUrlRef.current = nextUrl;
    setRawVideoFile(file);
    setVideoObjectUrl(nextUrl);
    setError(null);
    probeLocalVideo(file, nextUrl);
  };

  const handleVideoInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (file) applyVideoFile(file);
    e.target.value = '';
  };

  const handleDrop = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    setIsDragOver(false);
    if (isSubmitting) return;
    const file = e.dataTransfer.files?.[0];
    if (file) applyVideoFile(file);
  };

  const handleThumbnailChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    revokeUrl(thumbUrlRef.current);
    const nextUrl = URL.createObjectURL(file);
    thumbUrlRef.current = nextUrl;
    setRawThumbnailFile(file);
    setThumbnailObjectUrl(nextUrl);
    setThumbnailFileName(file.name);
    setError(null);
    e.target.value = '';
  };

  const handleClearCustomThumbnail = () => {
    revokeUrl(thumbUrlRef.current);
    thumbUrlRef.current = '';
    setRawThumbnailFile(null);
    setThumbnailObjectUrl('');
    setThumbnailFileName(null);
  };

  const handleSafeClose = () => {
    if (isSubmitting) {
      const ok = window.confirm('Cancel the active upload and close this window?');
      if (!ok) return;
      xhrRef.current?.abort();
    }
    onClose();
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!rawVideoFile) {
      setError('Please select a video file to upload.');
      return;
    }
    const cleanTitle = title.trim();
    if (cleanTitle.length < 3 || cleanTitle.length > 120) {
      setError('Title must be between 3 and 120 characters.');
      return;
    }
    if (!authService.getStoredToken()) {
      setError('Please sign in to your creator account before uploading.');
      return;
    }

    try {
      setIsSubmitting(true);
      setError(null);
      setUploadPercent(0);
      setUploadLoaded(0);
      setUploadTotal(rawVideoFile.size);

      // Duration is probed authoritatively on the server via ffprobe — do not send
      // manual duration_bucket / duration_minutes fields.
      const formData = new FormData();
      formData.append('video', rawVideoFile);
      if (rawThumbnailFile) {
        formData.append('thumbnail', rawThumbnailFile);
      }
      formData.append('title', cleanTitle);
      formData.append('description', description.trim());
      formData.append('category', category);
      if (formatOverridden) {
        formData.append('video_type', videoType);
      }

      await videoService.uploadVideoFileWithProgress(
        formData,
        ({ percent, loaded, total }) => {
          setUploadPercent(percent);
          setUploadLoaded(loaded);
          setUploadTotal(total);
        },
        (xhr) => {
          xhrRef.current = xhr;
        }
      );

      setSuccess(true);
      setIsSubmitting(false);
      setTimeout(() => {
        onUploadSuccess();
        onClose();
      }, 900);
    } catch (err: unknown) {
      setIsSubmitting(false);
      if (err instanceof Error && err.message === 'UPLOAD_ABORTED') {
        setError('Upload cancelled.');
        setUploadPercent(0);
        return;
      }
      setError(err instanceof Error ? err.message : 'Failed to upload video.');
    }
  };

  const bucket = detectedMeta && detectedMeta.durationSec > 0
    ? matchQuotaBucket(detectedMeta.durationSec, quota)
    : null;
  const isShort = videoType === 'short';
  const activeThumbPreview = thumbnailObjectUrl || autoFrameUrl;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-5 bg-slate-900/60 backdrop-blur-sm animate-fade-in"
      onClick={handleSafeClose}
    >
      <form
        onSubmit={handleSubmit}
        onClick={(e) => e.stopPropagation()}
        className="relative w-full max-w-4xl bg-white border border-[#E2E8F0] rounded-2xl shadow-2xl overflow-hidden max-h-[92vh] flex flex-col"
      >
        {/* Slim Header */}
        <div className="flex items-center justify-between px-5 sm:px-6 h-14 border-b border-[#E2E8F0] bg-white shrink-0">
          <div className="flex items-center gap-2.5 min-w-0">
            <div className="w-8 h-8 rounded-lg bg-[#EFF6FF] border border-[#BFDBFE] flex items-center justify-center text-[#2563EB] shrink-0">
              <Upload size={16} strokeWidth={2.3} />
            </div>
            <div className="min-w-0">
              <h2 className="text-sm sm:text-[15px] font-bold text-[#0F172A] leading-tight truncate">
                Upload Video
              </h2>
              <p className="text-[11px] text-[#64748B] truncate">
                Duration, format & quota bucket are detected automatically from your file
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={handleSafeClose}
            className="w-8 h-8 rounded-lg hover:bg-[#F1F5F9] flex items-center justify-center text-[#64748B] hover:text-[#0F172A] cursor-pointer shrink-0"
            aria-label="Close upload modal"
          >
            <X size={16} />
          </button>
        </div>

        {/* Scrollable Two-Column Studio Composer Body */}
        <div className="flex-1 min-h-0 overflow-y-auto p-5 sm:p-6 space-y-4 bg-[#F8FAFC]">
          {error && (
            <div className="flex items-center gap-2 px-3.5 py-2.5 bg-red-50 border border-red-200 rounded-xl text-red-700 text-xs font-medium">
              <AlertCircle size={15} className="shrink-0" />
              <span>{error}</span>
            </div>
          )}

          {success && (
            <div className="flex items-center gap-2 px-3.5 py-2.5 bg-emerald-50 border border-emerald-200 rounded-xl text-emerald-800 text-xs font-semibold">
              <CheckCircle2 size={15} className="shrink-0 text-emerald-600" />
              <span>Uploaded! Sent to moderation queue and background HLS transcoding.</span>
            </div>
          )}

          <div className="grid grid-cols-1 lg:grid-cols-12 gap-5 items-start">
            {/* LEFT COLUMN: Video Dropzone / Live Preview + Auto-Detected Metadata */}
            <div className="lg:col-span-5 space-y-3.5">
              <input
                ref={videoInputRef}
                type="file"
                accept="video/mp4,video/webm,video/quicktime,video/*"
                onChange={handleVideoInputChange}
                className="hidden"
              />

              {!rawVideoFile ? (
                <div
                  onDragOver={(e) => {
                    e.preventDefault();
                    setIsDragOver(true);
                  }}
                  onDragLeave={() => setIsDragOver(false)}
                  onDrop={handleDrop}
                  onClick={() => videoInputRef.current?.click()}
                  className={`border-2 border-dashed rounded-2xl p-8 text-center transition-all cursor-pointer flex flex-col items-center justify-center min-h-[260px] ${
                    isDragOver
                      ? 'border-[#2563EB] bg-[#EFF6FF]'
                      : 'border-[#CBD5E1] bg-white hover:border-[#2563EB]/60 hover:bg-[#F8FAFC]'
                  }`}
                >
                  <div className="w-12 h-12 rounded-2xl bg-[#EFF6FF] border border-[#BFDBFE] flex items-center justify-center text-[#2563EB] mb-3">
                    <Film size={22} />
                  </div>
                  <p className="text-sm font-bold text-[#0F172A]">
                    Select or drag video here
                  </p>
                  <p className="text-xs text-[#64748B] mt-1">
                    MP4, WebM, or MOV · up to 1 GB
                  </p>
                  <span className="mt-4 px-4 py-1.5 rounded-lg bg-[#2563EB] text-white text-xs font-semibold">
                    Browse File
                  </span>
                </div>
              ) : (
                <div className="rounded-2xl bg-white border border-[#E2E8F0] overflow-hidden">
                  {/* Live video preview adapted to orientation */}
                  <div className="bg-slate-950 flex items-center justify-center">
                    <video
                      src={videoObjectUrl}
                      controls
                      playsInline
                      className={
                        isShort
                          ? 'max-h-[280px] aspect-[9/16] w-auto mx-auto bg-black'
                          : 'w-full aspect-video max-h-[240px] bg-black'
                      }
                    />
                  </div>
                  <div className="px-3.5 py-2.5 flex items-center justify-between gap-2 border-t border-[#E2E8F0]">
                    <div className="min-w-0">
                      <p className="text-xs font-semibold text-[#0F172A] truncate">
                        {rawVideoFile.name}
                      </p>
                      <p className="text-[11px] font-mono text-[#64748B]">
                        {formatBytes(rawVideoFile.size)}
                      </p>
                    </div>
                    <button
                      type="button"
                      disabled={isSubmitting}
                      onClick={() => videoInputRef.current?.click()}
                      className="px-2.5 py-1 rounded-lg border border-[#E2E8F0] hover:bg-[#F8FAFC] text-[11px] font-semibold text-[#475569] flex items-center gap-1 cursor-pointer disabled:opacity-40 shrink-0"
                    >
                      <RefreshCw size={11} /> Replace
                    </button>
                  </div>
                </div>
              )}

              {/* Auto-Detected Metadata Summary Card */}
              <div className="rounded-2xl bg-white border border-[#E2E8F0] p-4 space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="inline-flex items-center gap-1.5 text-[11px] font-bold uppercase tracking-wider text-[#64748B]">
                    <Sparkles size={12} className="text-[#2563EB]" />
                    Auto-Detected Details
                  </span>
                  {isProbing && (
                    <span className="inline-flex items-center gap-1 text-[11px] text-[#2563EB]">
                      <Loader2 size={11} className="animate-spin" /> Reading…
                    </span>
                  )}
                </div>

                {!rawVideoFile ? (
                  <p className="text-xs text-[#94A3B8]">
                    Select a video to automatically detect its length, aspect ratio, resolution, and milestone quota bucket.
                  </p>
                ) : detectedMeta ? (
                  <>
                    <div className="grid grid-cols-2 gap-2">
                      <div className="p-2.5 rounded-xl bg-[#F8FAFC] border border-[#E2E8F0]">
                        <div className="flex items-center gap-1 text-[10px] font-medium text-[#64748B]">
                          <Clock size={11} /> Duration
                        </div>
                        <p className="text-sm font-bold font-mono text-[#0F172A] mt-0.5">
                          {detectedMeta.durationSec > 0 ? formatExactTime(detectedMeta.durationSec) : 'Server probe'}
                        </p>
                      </div>

                      <div className="p-2.5 rounded-xl bg-[#F8FAFC] border border-[#E2E8F0]">
                        <div className="flex items-center gap-1 text-[10px] font-medium text-[#64748B]">
                          {isShort ? <Smartphone size={11} /> : <Tv size={11} />} Format
                        </div>
                        <p className="text-sm font-bold text-[#0F172A] mt-0.5">
                          {isShort ? '9:16 Short' : '16:9 Wide'}
                        </p>
                      </div>
                    </div>

                    {bucket && (
                      <div className="p-2.5 rounded-xl bg-[#EFF6FF] border border-[#BFDBFE] flex items-start gap-2">
                        <Award size={15} className="text-[#2563EB] shrink-0 mt-0.5" />
                        <div className="min-w-0 text-xs">
                          <p className="font-semibold text-[#1D4ED8]">
                            Counts in {bucket.label} bucket
                          </p>
                          <p className="text-[11px] text-[#3B82F6] mt-0.5">
                            {bucket.count !== null && bucket.target !== null
                              ? bucket.count >= bucket.target
                                ? `Quota complete (${bucket.count}/${bucket.target})`
                                : `Quota progress: ${bucket.count}/${bucket.target} → ${bucket.count + 1}/${bucket.target}`
                              : detectedMeta.durationSec < 120
                              ? 'Under 2 min — counted in 2–4 Min bucket'
                              : 'Verified by server after upload'}
                          </p>
                        </div>
                      </div>
                    )}

                    <div className="flex items-center justify-between text-[11px] text-[#64748B] pt-0.5">
                      <span>
                        {detectedMeta.width > 0 && detectedMeta.height > 0
                          ? `${detectedMeta.width}×${detectedMeta.height}`
                          : 'Resolution read on server'}
                      </span>
                      <button
                        type="button"
                        disabled={isSubmitting}
                        onClick={() => {
                          setVideoType((prev) => (prev === 'short' ? 'landscape' : 'short'));
                          setFormatOverridden(true);
                        }}
                        className="text-[#2563EB] hover:underline font-medium cursor-pointer disabled:opacity-40"
                      >
                        Switch to {isShort ? 'Landscape' : 'Short'}
                      </button>
                    </div>
                  </>
                ) : (
                  <p className="text-xs text-[#64748B]">
                    Exact duration and format will be verified automatically by the server via ffprobe after upload.
                  </p>
                )}
              </div>
            </div>

            {/* RIGHT COLUMN: Metadata Form */}
            <div className="lg:col-span-7 rounded-2xl bg-white border border-[#E2E8F0] p-5 space-y-4">
              {/* Title */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between">
                  <label className="text-xs font-semibold text-[#0F172A]">
                    Title <span className="text-red-500">*</span>
                  </label>
                  <span className={`text-[11px] font-mono ${title.length > 110 ? 'text-amber-600' : 'text-[#94A3B8]'}`}>
                    {title.length}/120
                  </span>
                </div>
                <input
                  type="text"
                  required
                  minLength={3}
                  maxLength={120}
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  disabled={isSubmitting}
                  placeholder="Give your video a clear, descriptive title"
                  className="w-full bg-[#F8FAFC] border border-[#E2E8F0] focus:bg-white focus:border-[#2563EB] focus:ring-2 focus:ring-[#2563EB]/15 rounded-xl px-3.5 py-2.5 text-sm text-[#0F172A] placeholder:text-[#94A3B8] focus:outline-none transition-all disabled:opacity-60"
                />
              </div>

              {/* Description */}
              <div className="space-y-1.5">
                <label className="text-xs font-semibold text-[#0F172A]">Description</label>
                <textarea
                  rows={4}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  disabled={isSubmitting}
                  placeholder="Add context, highlights, or chapter notes for viewers..."
                  className="w-full bg-[#F8FAFC] border border-[#E2E8F0] focus:bg-white focus:border-[#2563EB] focus:ring-2 focus:ring-[#2563EB]/15 rounded-xl px-3.5 py-2.5 text-xs text-[#0F172A] placeholder:text-[#94A3B8] focus:outline-none resize-none transition-all disabled:opacity-60"
                />
              </div>

              {/* Category */}
              <div className="space-y-1.5">
                <label className="text-xs font-semibold text-[#0F172A]">Category</label>
                <select
                  value={category}
                  onChange={(e) => setCategory(e.target.value)}
                  disabled={isSubmitting}
                  className="w-full bg-[#F8FAFC] border border-[#E2E8F0] focus:bg-white focus:border-[#2563EB] rounded-xl px-3.5 py-2.5 text-xs text-[#0F172A] focus:outline-none cursor-pointer disabled:opacity-60"
                >
                  {categories.length > 0 ? (
                    categories.map((cat) => (
                      <option key={cat.id} value={cat.slug}>
                        {cat.name}
                      </option>
                    ))
                  ) : (
                    <>
                      <option value="self">Self / Personal Brand</option>
                      <option value="product">Product Review</option>
                      <option value="business">Business & MSME</option>
                      <option value="promotion">Promotion & Sponsorship</option>
                    </>
                  )}
                </select>
              </div>

              {/* Thumbnail (Auto-frame default + optional custom upload) */}
              <div className="space-y-1.5 pt-1">
                <div className="flex items-center justify-between">
                  <label className="text-xs font-semibold text-[#0F172A]">
                    Thumbnail <span className="text-[#94A3B8] font-normal">(optional)</span>
                  </label>
                  {thumbnailFileName && (
                    <button
                      type="button"
                      disabled={isSubmitting}
                      onClick={handleClearCustomThumbnail}
                      className="text-[11px] font-medium text-[#64748B] hover:text-red-600 cursor-pointer"
                    >
                      Use auto frame
                    </button>
                  )}
                </div>

                <input
                  ref={thumbInputRef}
                  type="file"
                  accept="image/png,image/jpeg,image/webp"
                  onChange={handleThumbnailChange}
                  className="hidden"
                />

                <div className="flex items-center gap-3">
                  <div
                    className={`relative rounded-xl overflow-hidden bg-[#F1F5F9] border border-[#E2E8F0] flex items-center justify-center shrink-0 ${
                      isShort ? 'w-14 h-24' : 'w-32 aspect-video'
                    }`}
                  >
                    {activeThumbPreview ? (
                      <img
                        src={activeThumbPreview}
                        alt="Thumbnail preview"
                        className="w-full h-full object-cover"
                      />
                    ) : (
                      <ImageIcon size={18} className="text-[#94A3B8]" />
                    )}
                    {!thumbnailObjectUrl && autoFrameUrl && (
                      <span className="absolute bottom-1 left-1 px-1.5 py-0.2 rounded bg-black/70 text-[9px] text-white font-medium">
                        Auto
                      </span>
                    )}
                  </div>

                  <button
                    type="button"
                    disabled={isSubmitting}
                    onClick={() => thumbInputRef.current?.click()}
                    className="flex-1 px-4 py-3 rounded-xl border border-dashed border-[#CBD5E1] hover:border-[#2563EB] bg-[#F8FAFC] hover:bg-[#EFF6FF]/60 text-left transition-colors cursor-pointer disabled:opacity-40"
                  >
                    <p className="text-xs font-semibold text-[#0F172A] truncate">
                      {thumbnailFileName || 'Upload custom thumbnail'}
                    </p>
                    <p className="text-[11px] text-[#64748B] mt-0.5">
                      JPG, PNG, or WebP · Otherwise we capture a frame automatically
                    </p>
                  </button>
                </div>
              </div>

              <p className="text-[11px] text-[#64748B] bg-[#F8FAFC] border border-[#E2E8F0] rounded-xl px-3 py-2">
                Original human-created content only. Your video's exact length is verified on our server via ffprobe before entering moderation.
              </p>
            </div>
          </div>
        </div>

        {/* Sticky Footer with Live Upload Progress & Actions */}
        <div className="px-5 sm:px-6 py-3.5 border-t border-[#E2E8F0] bg-white shrink-0 space-y-2.5">
          {isSubmitting && (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between text-xs">
                <span className="font-semibold text-[#1D4ED8] flex items-center gap-1.5">
                  <Loader2 size={13} className="animate-spin" />
                  {uploadPercent < 100
                    ? `Uploading ${uploadPercent}%`
                    : 'Finalizing & verifying duration…'}
                </span>
                <span className="font-mono text-[11px] text-[#64748B]">
                  {uploadTotal > 0 ? `${formatBytes(uploadLoaded)} / ${formatBytes(uploadTotal)}` : ''}
                </span>
              </div>
              <div className="h-1.5 w-full rounded-full bg-slate-100 overflow-hidden">
                <div
                  className="h-full bg-[#2563EB] rounded-full transition-all duration-150"
                  style={{ width: `${uploadPercent}%` }}
                />
              </div>
            </div>
          )}

          <div className="flex items-center justify-between gap-3">
            <span className="hidden sm:inline text-[11px] text-[#94A3B8]">
              {rawVideoFile ? 'Ready for review submission' : 'Select a video file to continue'}
            </span>

            <div className="flex items-center gap-2 ml-auto">
              <button
                type="button"
                onClick={handleSafeClose}
                className="px-4 py-2 text-xs font-semibold rounded-lg border border-[#E2E8F0] bg-white text-[#475569] hover:bg-[#F8FAFC] cursor-pointer"
              >
                {isSubmitting ? 'Cancel Upload' : 'Cancel'}
              </button>
              <button
                type="submit"
                disabled={isSubmitting || success || !rawVideoFile || title.trim().length < 3}
                className="px-5 py-2 text-xs font-semibold rounded-lg bg-[#2563EB] hover:bg-[#1D4ED8] text-white cursor-pointer disabled:opacity-40 transition-colors"
              >
                {isSubmitting ? 'Uploading…' : success ? 'Published!' : 'Publish for Review'}
              </button>
            </div>
          </div>
        </div>
      </form>
    </div>
  );
};
