import React from 'react';
import { ShieldCheck, Layers, ChevronRight, Ban, Clock } from 'lucide-react';
import type { ChannelGroup } from './moderationGrouping';
import { formatRelativeTime } from '../../../utils/thumbnail';

interface ChannelDirectoryRailProps {
  channels: ChannelGroup[];
  selectedChannelKey: string | null;
  totalFilteredVideos: number;
  totalFilteredPending: number;
  onSelectChannel: (channelKey: string) => void;
  variant?: 'rail' | 'cards';
}

const TIER_STYLES: Record<string, string> = {
  diamond: 'bg-sky-50 text-sky-700 border-sky-200',
  gold: 'bg-amber-50 text-amber-700 border-amber-200',
  silver: 'bg-slate-100 text-slate-600 border-slate-200',
};

export const ChannelDirectoryRail: React.FC<ChannelDirectoryRailProps> = ({
  channels,
  selectedChannelKey,
  totalFilteredVideos,
  totalFilteredPending,
  onSelectChannel,
  variant = 'rail',
}) => {
  const isCards = variant === 'cards';

  return (
    <div className={isCards ? 'space-y-2.5' : 'rounded-2xl bg-white border border-[#DCE7F6] overflow-hidden shadow-xs flex flex-col max-h-[760px]'}>
      {!isCards && (
        <div className="px-3.5 py-2.5 border-b border-[#F1F5F9] bg-[#F8FAFC] flex items-center justify-between">
          <span className="text-[11px] font-bold uppercase tracking-wider text-[#64748B]">
            Channels ({channels.length})
          </span>
          <span className="text-[10px] font-mono text-[#64748B]">
            {totalFilteredPending} pending
          </span>
        </div>
      )}

      <div className={isCards ? 'space-y-2' : 'overflow-y-auto divide-y divide-[#F1F5F9]'}>
        {/* Pinned All Channels Overview */}
        <button
          type="button"
          onClick={() => onSelectChannel('__ALL__')}
          className={`w-full flex items-center gap-3 text-left transition-colors cursor-pointer ${
            isCards
              ? 'p-3.5 rounded-2xl bg-white border border-[#DCE7F6] shadow-xs'
              : 'p-3'
          } ${
            selectedChannelKey === '__ALL__' && !isCards
              ? 'bg-[#E0EDFF]/70 border-l-4 border-[#2563EB]'
              : 'hover:bg-[#F8FAFC]'
          }`}
        >
          <div className="w-9 h-9 rounded-xl bg-blue-50 border border-blue-200 text-[#2563EB] flex items-center justify-center shrink-0">
            <Layers size={16} />
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-bold text-[#0F172A] truncate">All Channels</span>
              {totalFilteredPending > 0 ? (
                <span className="px-1.5 py-0.5 rounded-full text-[10px] font-bold bg-amber-100 text-amber-800 border border-amber-300 shrink-0">
                  {totalFilteredPending}
                </span>
              ) : (
                <span className="text-[10px] font-mono text-[#64748B] shrink-0">{totalFilteredVideos}</span>
              )}
            </div>
            <p className="text-[10px] text-[#64748B] mt-0.5 font-mono">
              {channels.length} channel{channels.length !== 1 ? 's' : ''} · {totalFilteredVideos} shown
            </p>
          </div>
          {isCards && <ChevronRight size={15} className="text-slate-400 shrink-0" />}
        </button>

        {/* Per-Channel Items */}
        {channels.map((ch) => {
          const isSelected = selectedChannelKey === ch.channelKey;
          const total = ch.pendingCount + ch.approvedCount + ch.rejectedCount;
          const approvedPct = total > 0 ? Math.round((ch.approvedCount / total) * 100) : 0;
          const pendingPct = total > 0 ? Math.round((ch.pendingCount / total) * 100) : 0;
          const tierClass = TIER_STYLES[ch.tier] || TIER_STYLES.silver;

          return (
            <button
              key={ch.channelKey}
              type="button"
              onClick={() => onSelectChannel(ch.channelKey)}
              className={`w-full flex items-start gap-2.5 text-left transition-colors cursor-pointer ${
                isCards
                  ? 'p-3.5 rounded-2xl bg-white border border-[#DCE7F6] shadow-xs hover:border-[#BFDBFE]'
                  : 'p-3'
              } ${
                isSelected && !isCards
                  ? 'bg-[#E0EDFF]/70 border-l-4 border-[#2563EB]'
                  : 'hover:bg-[#F8FAFC]'
              }`}
            >
              <div className="relative w-9 h-9 rounded-xl bg-[#E0EDFF] border border-[#BFDBFE] overflow-hidden flex items-center justify-center text-xs font-bold text-[#2563EB] shrink-0">
                {ch.channelLogo ? (
                  <img src={ch.channelLogo} alt={ch.channelName} className="w-full h-full object-cover" />
                ) : (
                  <span>{(ch.channelName[0] || 'C').toUpperCase()}</span>
                )}
                {ch.isKYCVerified && (
                  <span
                    title="KYC Verified"
                    className="absolute -bottom-0.5 -right-0.5 w-3.5 h-3.5 rounded-full bg-emerald-500 text-white flex items-center justify-center ring-2 ring-white"
                  >
                    <ShieldCheck size={9} />
                  </span>
                )}
              </div>

              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex items-center justify-between gap-1.5">
                  <span className="text-xs font-bold text-[#0F172A] truncate">
                    {ch.channelName}
                  </span>
                  {ch.pendingCount > 0 ? (
                    <span
                      title="Pending videos"
                      className="px-1.5 py-0.5 rounded-full text-[10px] font-bold bg-amber-100 text-amber-800 border border-amber-300 shrink-0"
                    >
                      {ch.pendingCount}
                    </span>
                  ) : (
                    <span className="text-[10px] font-mono text-emerald-700 shrink-0">0</span>
                  )}
                </div>

                <div className="flex items-center gap-1.5 flex-wrap">
                  <span className={`px-1.5 py-0.2 rounded text-[9px] font-mono uppercase font-bold border ${tierClass}`}>
                    {ch.tier}
                  </span>
                  {ch.accountStatus === 'suspended' && (
                    <span className="inline-flex items-center gap-0.5 text-[9px] font-semibold text-red-600">
                      <Ban size={9} /> Blocked
                    </span>
                  )}
                  {ch.accountStatus === 'pending_approval' && (
                    <span className="inline-flex items-center gap-0.5 text-[9px] font-semibold text-amber-700">
                      <Clock size={9} /> Unapproved
                    </span>
                  )}
                  <span className="text-[10px] font-mono text-[#64748B]">
                    {ch.approvedCount}✓ · {ch.rejectedCount}✕
                  </span>
                </div>

                {/* Mini breakdown bar */}
                <div className="h-1 w-full rounded-full bg-slate-100 overflow-hidden flex">
                  <div className="h-full bg-amber-400" style={{ width: `${pendingPct}%` }} />
                  <div className="h-full bg-emerald-500" style={{ width: `${approvedPct}%` }} />
                </div>

                {ch.oldestPendingMs > 0 && (
                  <p className="text-[10px] text-[#64748B] truncate">
                    Oldest waiting {formatRelativeTime(new Date(ch.oldestPendingMs).toISOString())}
                  </p>
                )}
              </div>

              {isCards && <ChevronRight size={15} className="text-slate-400 shrink-0 mt-2.5" />}
            </button>
          );
        })}
      </div>
    </div>
  );
};
