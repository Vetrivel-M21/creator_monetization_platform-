import React from 'react';
import { ShieldCheck, Layers, ChevronRight, Ban, Clock, PanelLeftClose } from 'lucide-react';
import type { ChannelGroup } from './moderationGrouping';
import { formatRelativeTime } from '../../../utils/thumbnail';

interface ChannelDirectoryRailProps {
  channels: ChannelGroup[];
  selectedChannelKey: string | null;
  totalFilteredVideos: number;
  totalFilteredPending: number;
  onSelectChannel: (channelKey: string) => void;
  onCollapse?: () => void;
  variant?: 'rail' | 'cards' | 'strip';
}

export const ChannelDirectoryRail: React.FC<ChannelDirectoryRailProps> = ({
  channels,
  selectedChannelKey,
  totalFilteredVideos,
  totalFilteredPending,
  onSelectChannel,
  onCollapse,
  variant = 'rail',
}) => {
  // Compact horizontal pill strip for 1024px–1359px laptops (keeps 2-pane split spacious)
  if (variant === 'strip') {
    return (
      <div className="px-4 py-2 bg-[#F8FAFC] border-b border-[#E2E8F0] flex items-center gap-2 overflow-x-auto scrollbar-none shrink-0">
        <span className="text-[10px] font-bold uppercase tracking-wider text-[#94A3B8] shrink-0 mr-1">
          Channels
        </span>
        <button
          type="button"
          onClick={() => onSelectChannel('__ALL__')}
          className={`px-2.5 py-1 rounded-full text-xs font-medium flex items-center gap-1.5 shrink-0 cursor-pointer transition-colors border ${
            selectedChannelKey === '__ALL__'
              ? 'bg-[#EFF6FF] text-[#1D4ED8] border-[#BFDBFE] font-semibold'
              : 'bg-white text-[#475569] border-[#E2E8F0] hover:bg-slate-50'
          }`}
        >
          <Layers size={12} />
          <span>All</span>
          {totalFilteredPending > 0 && (
            <span className="px-1.5 py-0.2 rounded-full text-[10px] font-bold bg-amber-100 text-amber-800">
              {totalFilteredPending}
            </span>
          )}
        </button>

        {channels.map((ch) => {
          const isSelected = selectedChannelKey === ch.channelKey;
          return (
            <button
              key={ch.channelKey}
              type="button"
              onClick={() => onSelectChannel(ch.channelKey)}
              className={`pl-1.5 pr-2.5 py-1 rounded-full text-xs font-medium flex items-center gap-1.5 shrink-0 cursor-pointer transition-colors border max-w-[200px] ${
                isSelected
                  ? 'bg-[#EFF6FF] text-[#1D4ED8] border-[#BFDBFE] font-semibold'
                  : 'bg-white text-[#475569] border-[#E2E8F0] hover:bg-slate-50'
              }`}
            >
              <span className="w-5 h-5 rounded-full bg-slate-100 border border-slate-200 overflow-hidden flex items-center justify-center text-[9px] font-bold text-[#334155] shrink-0">
                {ch.channelLogo ? (
                  <img src={ch.channelLogo} alt={ch.channelName} className="w-full h-full object-cover" />
                ) : (
                  (ch.channelName[0] || 'C').toUpperCase()
                )}
              </span>
              <span className="truncate">{ch.channelName}</span>
              {ch.pendingCount > 0 && (
                <span className="px-1.5 py-0.2 rounded-full text-[10px] font-bold bg-amber-100 text-amber-800 shrink-0">
                  {ch.pendingCount}
                </span>
              )}
            </button>
          );
        })}
      </div>
    );
  }

  const isCards = variant === 'cards';

  return (
    <div className={isCards ? 'p-4 space-y-2' : 'h-full flex flex-col bg-white border-r border-[#E2E8F0]'}>
      {!isCards && (
        <div className="px-3.5 h-10 border-b border-[#E2E8F0] flex items-center justify-between shrink-0">
          <span className="text-[11px] font-bold uppercase tracking-wider text-[#64748B]">
            Channels ({channels.length})
          </span>
          {onCollapse && (
            <button
              type="button"
              onClick={onCollapse}
              title="Collapse channels panel"
              className="p-1 rounded-md text-[#94A3B8] hover:text-[#0F172A] hover:bg-[#F1F5F9] cursor-pointer"
            >
              <PanelLeftClose size={14} />
            </button>
          )}
        </div>
      )}

      <div className={isCards ? 'space-y-2' : 'flex-1 overflow-y-auto divide-y divide-[#F1F5F9]'}>
        {/* Pinned All Channels Item */}
        <button
          type="button"
          onClick={() => onSelectChannel('__ALL__')}
          className={`w-full flex items-center gap-2.5 text-left transition-colors cursor-pointer ${
            isCards
              ? 'p-3.5 rounded-xl bg-white border border-[#E2E8F0]'
              : 'px-3.5 py-2.5'
          } ${
            selectedChannelKey === '__ALL__' && !isCards
              ? 'bg-[#EFF6FF] shadow-[inset_3px_0_0_#2563EB]'
              : 'hover:bg-[#F8FAFC]'
          }`}
        >
          <div className="w-8 h-8 rounded-full bg-[#EFF6FF] border border-[#BFDBFE] text-[#2563EB] flex items-center justify-center shrink-0">
            <Layers size={14} />
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold text-[#0F172A] truncate">All Channels</span>
              {totalFilteredPending > 0 ? (
                <span className="px-1.5 py-0.2 rounded-full text-[10px] font-bold bg-amber-100 text-amber-800 shrink-0">
                  {totalFilteredPending}
                </span>
              ) : (
                <span className="text-[10px] font-mono text-[#64748B] shrink-0">{totalFilteredVideos}</span>
              )}
            </div>
            <p className="text-[11px] text-[#64748B] mt-0.5 truncate">
              {channels.length} channel{channels.length !== 1 ? 's' : ''} · {totalFilteredVideos} videos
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

          return (
            <button
              key={ch.channelKey}
              type="button"
              onClick={() => onSelectChannel(ch.channelKey)}
              className={`w-full flex items-start gap-2.5 text-left transition-colors cursor-pointer ${
                isCards
                  ? 'p-3.5 rounded-xl bg-white border border-[#E2E8F0] hover:border-[#BFDBFE]'
                  : 'px-3.5 py-3'
              } ${
                isSelected && !isCards
                  ? 'bg-[#EFF6FF] shadow-[inset_3px_0_0_#2563EB]'
                  : 'hover:bg-[#F8FAFC]'
              }`}
            >
              <div className="relative w-8 h-8 rounded-full bg-slate-100 border border-[#E2E8F0] overflow-hidden flex items-center justify-center text-[11px] font-bold text-[#334155] shrink-0">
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
                    <ShieldCheck size={8} />
                  </span>
                )}
              </div>

              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs font-semibold text-[#0F172A] truncate">
                    {ch.channelName}
                  </span>
                  {ch.pendingCount > 0 ? (
                    <span className="px-1.5 py-0.2 rounded-full text-[10px] font-bold bg-amber-100 text-amber-800 shrink-0">
                      {ch.pendingCount}
                    </span>
                  ) : (
                    <span className="text-[10px] font-mono text-emerald-700 shrink-0">0</span>
                  )}
                </div>

                <div className="flex items-center gap-1.5 text-[10px] text-[#64748B] truncate">
                  <span className="capitalize">{ch.tier}</span>
                  <span className="text-slate-300">·</span>
                  <span className="font-mono">{ch.approvedCount}✓ {ch.rejectedCount}✕</span>
                  {ch.accountStatus === 'suspended' && (
                    <span className="inline-flex items-center gap-0.5 text-red-600 font-semibold">
                      <Ban size={9} /> Blocked
                    </span>
                  )}
                  {ch.accountStatus === 'pending_approval' && (
                    <span className="inline-flex items-center gap-0.5 text-amber-700 font-semibold">
                      <Clock size={9} /> New
                    </span>
                  )}
                </div>

                <div className="h-1 w-full rounded-full bg-slate-100 overflow-hidden flex">
                  <div className="h-full bg-amber-400" style={{ width: `${pendingPct}%` }} />
                  <div className="h-full bg-emerald-500" style={{ width: `${approvedPct}%` }} />
                </div>

                {ch.oldestPendingMs > 0 && (
                  <p className="text-[10px] text-[#94A3B8] truncate">
                    Waiting {formatRelativeTime(new Date(ch.oldestPendingMs).toISOString())}
                  </p>
                )}
              </div>

              {isCards && <ChevronRight size={15} className="text-slate-400 shrink-0 mt-2" />}
            </button>
          );
        })}
      </div>
    </div>
  );
};
