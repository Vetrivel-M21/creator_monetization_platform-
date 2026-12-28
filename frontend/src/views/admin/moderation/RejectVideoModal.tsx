import React, { useState, useEffect } from 'react';
import { AlertCircle, X } from 'lucide-react';
import type { AdminVideoItem } from '../../../types';

const REJECT_REASONS = [
  'Spam',
  'Copyright',
  'Inappropriate content',
  'Low quality',
  'AI-generated content',
  'Other',
] as const;

interface RejectVideoModalProps {
  video?: AdminVideoItem | null;
  bulkCount?: number;
  isSubmitting: boolean;
  onCancel: () => void;
  onConfirm: (reason: string) => void;
}

export const RejectVideoModal: React.FC<RejectVideoModalProps> = ({
  video,
  bulkCount = 0,
  isSubmitting,
  onCancel,
  onConfirm,
}) => {
  const [reason, setReason] = useState<string>('Spam');
  const [customNote, setCustomNote] = useState<string>('');

  const isOpen = Boolean(video) || bulkCount > 0;

  useEffect(() => {
    if (isOpen) {
      setReason('Spam');
      setCustomNote('');
    }
  }, [isOpen, video?.id, bulkCount]);

  if (!isOpen) return null;

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const note = customNote.trim();
    const finalReason =
      reason === 'Other' && note
        ? `Other: ${note}`
        : note
        ? `${reason} — ${note}`
        : reason;
    onConfirm(finalReason);
  };

  const title = bulkCount > 0
    ? `Reject ${bulkCount} Selected Video${bulkCount > 1 ? 's' : ''}`
    : 'Reject Video Submission';

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/45 backdrop-blur-xs animate-fade-in"
      onClick={onCancel}
    >
      <form
        onSubmit={handleSubmit}
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md bg-white rounded-3xl border border-[#DCE7F6] shadow-2xl p-6 space-y-4"
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2 text-red-600 font-bold text-sm">
            <AlertCircle size={17} />
            <span>{title}</span>
          </div>
          <button
            type="button"
            onClick={onCancel}
            className="p-1 rounded-full text-slate-400 hover:text-slate-700 hover:bg-slate-100 cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {video ? (
          <div className="p-3 rounded-2xl bg-[#F8FAFC] border border-[#DCE7F6]">
            <p className="text-xs text-[#0F172A] font-semibold line-clamp-1">{video.title}</p>
            <p className="text-[11px] text-[#64748B] mt-0.5">
              Channel: <span className="font-medium text-[#0F172A]">{video.channel_name || video.creator_name}</span>
            </p>
          </div>
        ) : (
          <div className="p-3 rounded-2xl bg-red-50/70 border border-red-200 text-xs text-red-700">
            All {bulkCount} selected pending videos will be marked Rejected with the reason below and creators will be notified.
          </div>
        )}

        <div className="space-y-2">
          <label className="text-xs font-semibold text-[#0F172A]">Rejection Reason *</label>
          <div className="grid grid-cols-1 gap-1.5">
            {REJECT_REASONS.map((opt) => (
              <label
                key={opt}
                className={`flex items-center gap-2.5 p-2.5 rounded-xl border text-xs cursor-pointer transition-colors ${
                  reason === opt
                    ? 'bg-red-50/70 border-red-200 text-red-700 font-semibold'
                    : 'border-[#DCE7F6] text-[#0F172A] hover:bg-[#F8FAFC]'
                }`}
              >
                <input
                  type="radio"
                  name="rejectReason"
                  value={opt}
                  checked={reason === opt}
                  onChange={() => setReason(opt)}
                  className="text-red-600 focus:ring-red-500"
                />
                <span>{opt}</span>
              </label>
            ))}
          </div>
        </div>

        <div className="space-y-1">
          <label className="text-xs font-semibold text-[#0F172A]">
            {reason === 'Other' ? 'Guidance Note (recommended)' : 'Optional Note for Creator'}
          </label>
          <textarea
            rows={2}
            value={customNote}
            onChange={(e) => setCustomNote(e.target.value)}
            placeholder="Explain why this was rejected or what changes are required..."
            className="w-full p-2.5 rounded-xl bg-[#F8FAFC] border border-[#DCE7F6] text-xs focus:outline-none focus:border-[#2563EB]"
          />
        </div>

        <div className="flex justify-end gap-2 pt-1">
          <button
            type="button"
            onClick={onCancel}
            className="px-4 py-2 text-xs font-semibold text-[#64748B] hover:text-[#0F172A] cursor-pointer"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={isSubmitting}
            className="px-4 py-2 rounded-xl text-xs font-semibold bg-red-600 hover:bg-red-700 text-white shadow-xs cursor-pointer disabled:opacity-50"
          >
            {isSubmitting ? 'Rejecting...' : 'Confirm Rejection'}
          </button>
        </div>
      </form>
    </div>
  );
};
