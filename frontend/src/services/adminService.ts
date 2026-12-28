import { request } from './api';
import { toAbsoluteMediaUrl } from '../utils/thumbnail';
import type { AdminVideoItem, AdminUserAuditItem, AdminKYCItem, PlatformSettings, Category, SupportThread, SupportMessage, CustomPushRequest, PushJobHistoryItem } from '../types';

/** Normalize a raw admin video API response into the typed AdminVideoItem shape */
function normalizeAdminVideo(v: any): AdminVideoItem {
  const hls = toAbsoluteMediaUrl(v.hls_url || v.hlsUrl);
  const mp4 = toAbsoluteMediaUrl(v.video_url || v.videoUrl);
  const thumb = toAbsoluteMediaUrl(v.thumbnail_url || v.thumbnailUrl);
  const channelLogo = toAbsoluteMediaUrl(v.channel_logo || v.channelLogo);
  const creatorName = v.creator_name || v.creatorName || 'Creator';
  const channelName = (v.channel_name || v.channelName || '').trim() || creatorName;
  const createdAt = v.created_at || v.createdAt || '';
  const updatedAt = v.updated_at || v.updatedAt || '';
  const status = v.status || 'pending_review';
  const transcodeStatus = v.transcode_status || v.transcodeStatus || 'ready';
  const durationMinutes = Number(v.duration_minutes ?? v.durationMinutes ?? 0);
  return {
    ...v,
    id: v.id,
    user_id: v.user_id || v.creatorId || '',
    creatorId: v.user_id || v.creatorId || '',
    title: v.title || '',
    description: v.description || '',
    category: v.category || 'general',
    video_type: v.video_type || v.videoType || 'landscape',
    hls_url: hls,
    hlsUrl: hls,
    video_url: mp4,
    videoUrl: mp4,
    thumbnail_url: thumb,
    thumbnailUrl: thumb,
    transcode_status: transcodeStatus,
    transcodeStatus: transcodeStatus,
    creator_name: creatorName,
    creatorName,
    creator_tier: v.creator_tier || v.creatorTier || 'silver',
    channel_name: channelName,
    channel_logo: channelLogo,
    creator_email: v.creator_email || v.creatorEmail || '',
    account_status: v.account_status || v.accountStatus || 'active',
    is_kyc_verified: Boolean(v.is_kyc_verified ?? v.isKYCVerified ?? false),
    reject_reason: v.reject_reason || v.rejectReason || '',
    duration_minutes: durationMinutes,
    durationMinutes,
    status,
    created_at: createdAt,
    createdAt,
    updated_at: updatedAt,
    updatedAt,
    views: v.views_count ?? v.views ?? 0,
    views_count: v.views_count ?? v.views ?? 0,
    likes: v.likes_count ?? v.likes ?? 0,
    likes_count: v.likes_count ?? v.likes ?? 0,
    commentsCount: v.comments_count ?? v.commentsCount ?? 0,
    comments_count: v.comments_count ?? v.commentsCount ?? 0,
  };
}

export const adminService = {
  fetchVideos: () =>
    request<any[]>('/admin/videos').then(data => Array.isArray(data) ? data.map(normalizeAdminVideo) : []),

  moderateVideo: (videoId: string, action: 'approve' | 'reject' | 'pending' | 'reset', reason?: string) =>
    request<any>(`/admin/videos/${videoId}/verify`, {
      method: 'PUT',
      body: JSON.stringify({ action, reason })
    }),

  verifyVideo: (videoId: string, action: 'approve' | 'reject' | 'pending' | 'reset', reason?: string) =>
    request<any>(`/admin/videos/${videoId}/verify`, {
      method: 'PUT',
      body: JSON.stringify({ action, reason })
    }),

  deleteVideo: (videoId: string) =>
    request<any>(`/admin/videos/${videoId}`, {
      method: 'DELETE'
    }),

  fetchUsers: () =>
    request<AdminUserAuditItem[]>('/admin/users'),

  toggleUserActive: (userId: string, isActive: boolean) =>
    request<any>(`/admin/users/${userId}/toggle-active`, {
      method: 'PUT',
      body: JSON.stringify({ is_active: isActive })
    }),

  updateUserRole: (userId: string, role: 'admin' | 'user') =>
    request<any>(`/admin/users/${userId}/role`, {
      method: 'PUT',
      body: JSON.stringify({ role })
    }),

  deleteUser: (userId: string) =>
    request<any>(`/admin/users/${userId}`, {
      method: 'DELETE'
    }),

  blockUser: (userId: string, reason: string) =>
    request<any>(`/admin/users/${userId}/block`, {
      method: 'POST',
      body: JSON.stringify({ reason })
    }),

  unblockUser: (userId: string) =>
    request<any>(`/admin/users/${userId}/unblock`, {
      method: 'POST'
    }),

  approveUser: (userId: string) =>
    request<any>(`/admin/users/${userId}/approve`, {
      method: 'POST'
    }),

  rejectUser: (userId: string, reason: string) =>
    request<any>(`/admin/users/${userId}/reject`, {
      method: 'POST',
      body: JSON.stringify({ reason })
    }),

  // Category Management
  fetchCategories: (all: boolean = true) =>
    request<Category[]>(`/categories${all ? '?all=true' : ''}`),

  createCategory: (data: { name: string; slug?: string; description?: string; icon?: string; is_active?: boolean }) =>
    request<Category>('/admin/categories', {
      method: 'POST',
      body: JSON.stringify(data)
    }),

  updateCategory: (id: string, data: { name?: string; slug?: string; description?: string; icon?: string; is_active?: boolean }) =>
    request<Category>(`/admin/categories/${id}`, {
      method: 'PUT',
      body: JSON.stringify(data)
    }),

  deleteCategory: (id: string) =>
    request<any>(`/admin/categories/${id}`, {
      method: 'DELETE'
    }),

  fetchKYCList: (status?: string) =>
    request<AdminKYCItem[]>(`/admin/kyc${status ? `?status=${status}` : ''}`),

  verifyKYC: (userId: string, approve: boolean, rejectionReason?: string) =>
    request<any>(`/admin/kyc/${userId}/verify`, {
      method: 'PUT',
      body: JSON.stringify({ approve, rejection_reason: rejectionReason })
    }),

  fetchPayouts: (status?: string) =>
    request<any[]>(`/admin/payouts${status ? `?status=${status}` : ''}`),

  settlePayout: (payoutId: string, action: 'mark_processed' | 'reject', utrNumber?: string, reason?: string) =>
    request<any>(`/admin/payouts/${payoutId}/settle`, {
      method: 'PUT',
      body: JSON.stringify({ action, utr_number: utrNumber, reason })
    }),

  fetchSettings: () =>
    request<PlatformSettings>('/settings'),

  updateSettings: (settings: PlatformSettings) =>
    request<any>('/admin/settings', {
      method: 'PUT',
      body: JSON.stringify(settings)
    }),

  // Support Chat (Admin Desk)
  fetchSupportThreads: () =>
    request<SupportThread[]>('/admin/support/threads'),

  fetchSupportMessages: (threadId: string) =>
    request<SupportMessage[]>(`/admin/support/threads/${threadId}/messages`),

  replySupportThread: (threadId: string, message: string) =>
    request<SupportMessage>(`/admin/support/threads/${threadId}/reply`, {
      method: 'POST',
      body: JSON.stringify({ message })
    }),

  updateSupportStatus: (threadId: string, status: 'open' | 'resolved') =>
    request<any>(`/admin/support/threads/${threadId}/status`, {
      method: 'PUT',
      body: JSON.stringify({ status })
    }),

  sendCustomPush: (data: CustomPushRequest) =>
    request<{ status: string; message: string }>('/push/admin/send', {
      method: 'POST',
      body: JSON.stringify(data)
    }),

  fetchPushHistory: () =>
    request<{ status: string; jobs: PushJobHistoryItem[] }>('/push/admin/history')
      .then(res => res.jobs || []),

  registerDeviceToken: (token: string, platform: 'web' | 'android' | 'ios' = 'web') =>
    request<{ status: string; message: string }>('/push/devices', {
      method: 'POST',
      body: JSON.stringify({ token, platform })
    }),

  unregisterDeviceToken: (token: string) =>
    request<{ status: string; message: string }>('/push/devices', {
      method: 'DELETE',
      body: JSON.stringify({ token })
    })
};

export const supportService = {
  fetchThread: () =>
    request<{ thread: SupportThread; messages: SupportMessage[] }>('/support/thread'),

  sendMessage: (message: string) =>
    request<SupportMessage>('/support/message', {
      method: 'POST',
      body: JSON.stringify({ message })
    })
};

export const categoryService = {
  fetchCategories: (all: boolean = false) =>
    request<Category[]>(`/categories${all ? '?all=true' : ''}`)
};
