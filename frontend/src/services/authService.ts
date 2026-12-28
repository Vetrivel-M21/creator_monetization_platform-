import { request } from './api';
import type { User } from '../types';

export interface AuthResponse {
  status: string;
  token: string;
  user: User;
  message?: string;
}

const STORAGE_KEY_USER = 'kinetic_user';
const STORAGE_KEY_TOKEN = 'kinetic_token';

export const authService = {
  getStoredUser: (): User | null => {
    try {
      const raw = localStorage.getItem(STORAGE_KEY_USER);
      return raw ? JSON.parse(raw) : null;
    } catch {
      return null;
    }
  },

  getStoredToken: (): string | null => {
    return (
      localStorage.getItem('aura_token') ||
      localStorage.getItem(STORAGE_KEY_TOKEN) ||
      localStorage.getItem('creator_token') ||
      localStorage.getItem('armss_token')
    );
  },

  setStoredAuth: (token: string, user: User) => {
    localStorage.setItem('aura_token', token);
    localStorage.setItem(STORAGE_KEY_TOKEN, token);
    localStorage.setItem('creator_token', token);
    localStorage.setItem(STORAGE_KEY_USER, JSON.stringify(user));
  },

  logout: () => {
    localStorage.removeItem('aura_token');
    localStorage.removeItem(STORAGE_KEY_TOKEN);
    localStorage.removeItem('creator_token');
    localStorage.removeItem('armss_token');
    localStorage.removeItem(STORAGE_KEY_USER);
  },

  register: async (payload: {
    name: string;
    email: string;
    mobile: string;
    password: string;
  }) => {
    const res = await request<AuthResponse>('/auth/register', {
      method: 'POST',
      body: JSON.stringify({
        name: payload.name.trim(),
        email: payload.email.trim().toLowerCase(),
        mobile: payload.mobile.trim(),
        password: payload.password,
      }),
    });
    if (res.token && res.user) {
      authService.setStoredAuth(res.token, res.user);
    }
    return res;
  },

  loginWithPassword: async (identifier: string, password: string) => {
    const cleanId = identifier.trim();
    const res = await request<AuthResponse>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ identifier: cleanId, email: cleanId, password }),
    });
    if (res.token && res.user) {
      authService.setStoredAuth(res.token, res.user);
    }
    return res;
  },

  forgotPassword: (email: string) =>
    request<{ status: string; message: string; email: string }>('/auth/forgot-password', {
      method: 'POST',
      body: JSON.stringify({ email: email.trim().toLowerCase() }),
    }),

  resetPassword: (email: string, code: string, newPassword: string) =>
    request<{ status: string; message: string }>('/auth/reset-password', {
      method: 'POST',
      body: JSON.stringify({
        email: email.trim().toLowerCase(),
        code: code.trim(),
        new_password: newPassword,
      }),
    }),

  getProfile: async () => {
    return request<User>('/user/profile', { method: 'GET' });
  },

  updateProfile: async (data: {
    name: string;
    age: number;
    mobile: string;
    channel_name: string;
    channel_description: string;
  }) => {
    const res = await request<{ status: string; message: string; user: User }>('/user/profile', {
      method: 'PUT',
      body: JSON.stringify(data),
    });
    if (res.user) {
      const token = authService.getStoredToken();
      if (token) {
        authService.setStoredAuth(token, res.user);
      }
    }
    return res;
  },

  uploadChannelLogo: async (file: File) => {
    const token = authService.getStoredToken();
    const formData = new FormData();
    formData.append('logo', file);

    const res = await fetch('/api/user/channel-logo', {
      method: 'POST',
      headers: {
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: formData,
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Upload failed' }));
      throw new Error(err.error || 'Failed to upload channel logo');
    }
    return res.json() as Promise<{ status: string; logo_url: string; message: string }>;
  },
};
