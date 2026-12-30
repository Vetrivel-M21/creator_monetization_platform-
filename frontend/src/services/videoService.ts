import { API_BASE, getAuthHeaders, request } from './api';
import type { Video, ReelComment } from '../types';
import { formatDuration } from '../utils/formatters';
import { toAbsoluteMediaUrl } from '../utils/thumbnail';

const FALLBACK_VIDEOS: Video[] = [];

function sanitizeMediaUrl(url: any): string {
  if (!url || typeof url !== 'string') return '';
  if (typeof window !== 'undefined' && window.location.protocol === 'https:' && url.startsWith('http://')) {
    return url.replace('http://', 'https://');
  }
  return url;
}

function normalizeVideo(v: any): Video {
  const durationMins = v.duration_minutes || (v.durationBucket === '30m' ? 30 : v.durationBucket === '20m' ? 20 : 10);
  const bucket = v.durationBucket || (durationMins >= 30 ? '30m' : durationMins >= 20 ? '20m' : durationMins >= 10 ? '10m' : durationMins >= 5 ? '5m' : '2m');
  const hls = sanitizeMediaUrl(v.hls_url || v.hlsUrl);
  const mp4 = sanitizeMediaUrl(v.video_url || v.videoUrl);
  return {
    ...v,
    duration_minutes: durationMins,
    duration: formatDuration(durationMins, v.duration),
    durationBucket: bucket,
    video_url: mp4,
    videoUrl: mp4,
    hls_url: hls,
    hlsUrl: hls,
    transcode_status: v.transcode_status || v.transcodeStatus || 'ready',
    transcodeStatus: v.transcode_status || v.transcodeStatus || 'ready',
    thumbnail_url: v.thumbnail_url || v.thumbnailUrl,
    thumbnailUrl: v.thumbnail_url || v.thumbnailUrl,
    creator_name: v.creator_name || v.creatorName || 'Aura Creator',
    creatorName: v.creator_name || v.creatorName || 'Aura Creator',
    channel_name: v.channel_name || v.channelName || '',
    channel_logo: toAbsoluteMediaUrl(v.channel_logo || v.channelLogo || ''),
    creatorHandle: v.creatorHandle || v.creator_name?.toLowerCase().replace(/\s+/g, '_') || 'creator',
    creatorAvatar:
      toAbsoluteMediaUrl(v.channel_logo || v.channelLogo || v.creatorAvatar || '') ||
      `https://api.dicebear.com/7.x/bottts/svg?seed=${v.creator_name || v.id}`,
    views: v.views_count ?? v.views ?? 0,
    views_count: v.views_count ?? v.views ?? 0,
    likes: v.likes_count ?? v.likes ?? 0,
    likes_count: v.likes_count ?? v.likes ?? 0,
    is_liked: Boolean(v.is_liked),
    shares_count: v.shares_count ?? 0,
    commentsCount: v.comments_count ?? v.commentsCount ?? 0,
    comments_count: v.comments_count ?? v.commentsCount ?? 0,
    status: v.status || 'approved',
    createdAt: v.created_at || v.createdAt || new Date().toISOString()
  };
}

export const videoService = {
  getFallbackVideos: (): Video[] => FALLBACK_VIDEOS,

  getFeed: async (): Promise<Video[]> => {
    try {
      const data = await request<any[]>('/videos?category=all');
      if (Array.isArray(data) && data.length > 0) {
        return data.map(normalizeVideo);
      }
      return FALLBACK_VIDEOS;
    } catch {
      return FALLBACK_VIDEOS;
    }
  },

  getVideoById: async (videoId: string): Promise<Video | null> => {
    try {
      const data = await request<any[]>(`/videos?id=${encodeURIComponent(videoId)}`);
      if (Array.isArray(data) && data.length > 0) {
        return normalizeVideo(data[0]);
      }
      return null;
    } catch {
      return null;
    }
  },

  fetchVideos: (category = 'all') =>
    request<Video[]>(`/videos?category=${category}`).then(data => data.map(normalizeVideo)),

  getUserVideos: async (userId?: string): Promise<Video[]> => {
    try {
      const endpoint = userId ? `/videos?user_id=${encodeURIComponent(userId)}` : '/videos?status=all';
      const data = await request<any[]>(endpoint);
      if (Array.isArray(data)) {
        return data.map(normalizeVideo);
      }
      return [];
    } catch (e) {
      console.warn('Failed to load user videos:', e);
      return [];
    }
  },

  uploadVideoFile: async (formData: FormData): Promise<{ message: string; video: Video }> => {
    const res = await request<any>('/videos/upload', {
      method: 'POST',
      body: formData,
    });
    return {
      message: res.message,
      video: normalizeVideo(res.video),
    };
  },

  uploadVideoFileWithProgress: (
    formData: FormData,
    onProgress?: (progress: { percent: number; loaded: number; total: number }) => void,
    onXhr?: (xhr: XMLHttpRequest) => void
  ): Promise<{ message: string; video: Video }> => {
    return new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      if (onXhr) onXhr(xhr);
      xhr.open('POST', `${API_BASE}/videos/upload`, true);
      const authHeaders = getAuthHeaders();
      Object.entries(authHeaders).forEach(([k, v]) => xhr.setRequestHeader(k, v));

      xhr.upload.onprogress = (event) => {
        if (event.lengthComputable && onProgress) {
          const percent = Math.min(99, Math.round((event.loaded / event.total) * 100));
          onProgress({ percent, loaded: event.loaded, total: event.total });
        }
      };

      xhr.onload = () => {
        let data: any = null;
        try {
          data = JSON.parse(xhr.responseText || '{}');
        } catch {}

        if (xhr.status >= 200 && xhr.status < 300) {
          if (onProgress) onProgress({ percent: 100, loaded: 1, total: 1 });
          resolve({
            message: data?.message || 'Video uploaded successfully',
            video: normalizeVideo(data?.video || {}),
          });
        } else {
          reject(new Error(data?.error || `Upload failed (${xhr.status})`));
        }
      };

      xhr.onerror = () => reject(new Error('Network error during upload. Please check your connection.'));
      xhr.onabort = () => reject(new Error('UPLOAD_ABORTED'));
      xhr.send(formData);
    });
  },

  uploadVideo: async (payload: {
    title: string;
    description: string;
    videoUrl: string;
    thumbnailUrl: string;
    category: string;
    durationBucket: string;
    tags: string[];
    video_type?: 'landscape' | 'short';
  }) => {
    const mins = payload.durationBucket === '30m' ? 30 : payload.durationBucket === '20m' ? 20 : payload.durationBucket === '10m' ? 10 : payload.durationBucket === '5m' ? 5 : 2;
    return request<any>('/videos', {
      method: 'POST',
      body: JSON.stringify({
        title: payload.title,
        description: payload.description,
        category: payload.category,
        duration_minutes: mins,
        video_url: payload.videoUrl,
        thumbnail_url: payload.thumbnailUrl,
        video_type: payload.video_type || (payload.durationBucket === '2m' ? 'short' : 'landscape')
      })
    });
  },

  likeVideo: (videoId: string, unlike = false) =>
    request<{ status: string; video_id?: string; liked: boolean; likes_count: number }>(`/videos/${videoId}/like`, {
      method: 'POST',
      body: JSON.stringify({ unlike })
    }),

  shareVideo: (videoId: string) =>
    request<{ status: string; video_id?: string; shares_count: number }>(`/videos/${videoId}/share`, {
      method: 'POST'
    }),

  recordView: (videoId: string) =>
    request<{ status: string }>(`/videos/${videoId}/view`, {
      method: 'POST'
    }),

  toggleSubscribe: (creatorId: string, unsubscribe?: boolean) =>
    request<{ creator_id: string; subscribed: boolean; subscribers_count: number }>(
      `/creators/${encodeURIComponent(creatorId)}/subscribe`,
      {
        method: 'POST',
        body: JSON.stringify(unsubscribe === undefined ? {} : { unsubscribe })
      }
    ),

  getSubscriptions: async (): Promise<{
    creator_ids: string[];
    creators: Array<{
      id: string;
      name: string;
      channel_name: string;
      channel_logo: string;
      tier: string;
      subscribers_count: number;
      videos_count: number;
    }>;
    videos: Video[];
  }> => {
    const data = await request<any>('/subscriptions');
    return {
      creator_ids: Array.isArray(data?.creator_ids) ? data.creator_ids : [],
      creators: Array.isArray(data?.creators) ? data.creators : [],
      videos: Array.isArray(data?.videos) ? data.videos.map(normalizeVideo) : [],
    };
  },

  getComments: async (videoId: string): Promise<ReelComment[]> => {
    try {
      const data = await request<any[]>(`/videos/${videoId}/comments`);
      return (data || []).map((c: any): ReelComment => ({
        id: c.id,
        videoId,
        author: c.user_name || 'Community Member',
        userName: c.user_name || 'Community Member',
        userHandle: c.user_handle || 'user',
        avatar: c.user_avatar || `https://api.dicebear.com/7.x/bottts/svg?seed=${c.id}`,
        text: c.content || c.text || '',
        likes: c.likes || 0,
        time: c.created_at ? new Date(c.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : 'Just now'
      }));
    } catch {
      return [];
    }
  },

  postComment: (videoId: string, text: string) =>
    request<any>(`/videos/${videoId}/comments`, {
      method: 'POST',
      body: JSON.stringify({ content: text, text })
    })
};
