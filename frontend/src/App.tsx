import React, { useState, useEffect } from 'react';
import { Header } from './components/layout/Header';
import { Sidebar } from './components/layout/Sidebar';
import { MobileNav } from './components/layout/MobileNav';
import { ExploreView } from './views/ExploreView';
import { SubscriptionsView } from './views/SubscriptionsView';
import { LibraryView } from './views/LibraryView';
import { StudioView } from './views/StudioView';
import { AdminView } from './views/AdminView';
import { ReelsFeed } from './components/feed/ReelsFeed';
import { CommentsDrawer } from './components/feed/CommentsDrawer';
import { AuthModal } from './components/modals/AuthModal';
import { UploadModal } from './components/modals/UploadModal';
import { TheaterModal } from './components/modals/TheaterModal';
import { KYCModal } from './components/modals/KYCModal';
import { WithdrawModal } from './components/modals/WithdrawModal';
import { SupportChatModal } from './components/modals/SupportChatModal';
import { LegalModal } from './components/modals/LegalModal';
import { PublicComplianceView, type ComplianceRoute } from './views/PublicComplianceView';
import { AuthRequiredModal, type AuthGateAction } from './components/modals/AuthRequiredModal';
import { videoService } from './services/videoService';
import { walletService } from './services/walletService';
import { authService } from './services/authService';
import { adminService } from './services/adminService';
import { enableWebPush, disableWebPush } from './push/pushClient';
import type {
  User,
  Video,
  WalletBalance,
  QuotaProgress,
  MainNavTab,
  StudioSection,
  ReelComment,
} from './types';
import './App.css';

function resolveComplianceRoute(pathname: string): ComplianceRoute | null {
  const clean = pathname.toLowerCase().replace(/\/+$/, '');
  if (clean === '/privacy-policy' || clean === '/privacy') return 'privacy';
  if (clean === '/terms' || clean === '/terms-of-service') return 'terms';
  if (clean === '/delete-account' || clean === '/account-deletion') return 'delete-account';
  return null;
}

function resolveVideoIdFromLocation(): string | null {
  const pathMatch = window.location.pathname.match(/^\/video\/([^/?#]+)/i);
  if (pathMatch && pathMatch[1]) {
    try {
      return decodeURIComponent(pathMatch[1]);
    } catch {
      return pathMatch[1];
    }
  }
  const params = new URLSearchParams(window.location.search);
  const v = params.get('v');
  return v && v.trim() ? v.trim() : null;
}

export function App() {
  const [complianceRoute, setComplianceRoute] = useState<ComplianceRoute | null>(() =>
    resolveComplianceRoute(window.location.pathname)
  );

  useEffect(() => {
    const onPopState = () => {
      setComplianceRoute(resolveComplianceRoute(window.location.pathname));
      const vidId = resolveVideoIdFromLocation();
      if (!vidId) {
        setTheaterVideo(null);
      } else {
        videoService.getVideoById(vidId).then((found) => {
          if (found) setTheaterVideo(found);
        });
      }
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  // Navigation & View States
  const [activeTab, setActiveTabState] = useState<MainNavTab>(() => {
    const saved = sessionStorage.getItem('aura_active_tab') as MainNavTab | null;
    return saved || 'discover';
  });

  const setActiveTab = (tab: MainNavTab) => {
    sessionStorage.setItem('aura_active_tab', tab);
    setActiveTabState(tab);
  };

  const [studioSubTab, setStudioSubTab] = useState<StudioSection>('dashboard');
  const [searchQuery, setSearchQuery] = useState('');

  // Authentication State
  const [user, setUser] = useState<User | null>(() => authService.getStoredUser());

  // Data States
  const [videos, setVideos] = useState<Video[]>([]);
  const [wallet, setWallet] = useState<WalletBalance | null>(null);
  const [quota, setQuota] = useState<QuotaProgress | null>(null);
  const [likedVideosMap, setLikedVideosMap] = useState<Record<string, boolean>>(() => {
    try {
      return JSON.parse(localStorage.getItem('aura_liked_map') || '{}');
    } catch {
      return {};
    }
  });
  const [bookmarkedVideosMap, setBookmarkedVideosMap] = useState<Record<string, boolean>>(() => {
    try {
      return JSON.parse(localStorage.getItem('aura_saved_map') || '{}');
    } catch {
      return {};
    }
  });
  const [watchHistoryIds, setWatchHistoryIds] = useState<string[]>(() => {
    try {
      const parsed = JSON.parse(localStorage.getItem('aura_history_ids') || '[]');
      return Array.isArray(parsed) ? parsed : [];
    } catch {
      return [];
    }
  });
  const [subscribedCreatorsMap, setSubscribedCreatorsMap] = useState<Record<string, boolean>>({});
  const [subscribedCreatorsList, setSubscribedCreatorsList] = useState<Array<{
    id: string;
    name: string;
    channel_name: string;
    channel_logo: string;
    tier: string;
    subscribers_count: number;
    videos_count: number;
  }>>([]);
  const [subscribedVideos, setSubscribedVideos] = useState<Video[]>([]);
  const [commentsMap, setCommentsMap] = useState<Record<string, ReelComment[]>>({});

  // Modals & Drawers
  const [isAuthOpen, setIsAuthOpen] = useState(false);
  const [isUploadOpen, setIsUploadOpen] = useState(false);
  const [isKYCOpen, setIsKYCOpen] = useState(false);
  const [isWithdrawOpen, setIsWithdrawOpen] = useState(false);
  const [isSupportOpen, setIsSupportOpen] = useState(false);
  const [legalModalState, setLegalModalState] = useState<{
    isOpen: boolean;
    tab: 'terms' | 'privacy';
  }>({
    isOpen: false,
    tab: 'terms',
  });
  const [theaterVideo, setTheaterVideo] = useState<Video | null>(null);

  // Active Comment Drawer
  const [activeCommentVideoId, setActiveCommentVideoId] = useState<string | null>(null);
  const [newCommentText, setNewCommentText] = useState('');

  // Toast Notification State
  const [toastMessage, setToastMessage] = useState<string | null>(null);
  const showToast = (msg: string) => {
    setToastMessage(msg);
    setTimeout(() => setToastMessage(null), 3000);
  };

  const [authGateState, setAuthGateState] = useState<{
    isOpen: boolean;
    action: AuthGateAction;
    details?: string;
  }>({
    isOpen: false,
    action: 'like',
  });

  // Load Videos & Wallet
  const loadVideos = async () => {
    try {
      // Public feed strictly contains approved videos only
      const feedData = await videoService.getFeed();
      setVideos(feedData);
      if (authService.getStoredToken()) {
        const syncedLikes: Record<string, boolean> = {};
        feedData.forEach((v) => {
          if (v.is_liked) syncedLikes[v.id] = true;
        });
        setLikedVideosMap(syncedLikes);
        try {
          localStorage.setItem('aura_liked_map', JSON.stringify(syncedLikes));
        } catch {}
      }
      const deepLinkId = resolveVideoIdFromLocation();
      if (deepLinkId) {
        const match = feedData.find((v) => v.id === deepLinkId) || (await videoService.getVideoById(deepLinkId));
        if (match) {
          setTheaterVideo(match);
        }
      }
    } catch {
      // Fallback
      setVideos(videoService.getFallbackVideos());
    }
  };

  const loadWalletAndQuotas = async (targetUserId?: string) => {
    const uid = targetUserId || user?.id;
    if (!uid) return;
    try {
      const [walletData, quotaData] = await Promise.all([
        walletService.getWallet(uid),
        walletService.getQuotas(),
      ]);
      setWallet(walletData);
      setQuota(quotaData);
    } catch (e) {
      console.warn('Wallet load warning:', e);
    }
  };

  useEffect(() => {
    loadVideos();

    // Enable Web Push notifications on page mount
    enableWebPush(
      async (token, platform) => {
        await adminService.registerDeviceToken(token, platform);
      },
      (payload) => {
        showToast(`🔔 ${payload.title || 'Alert'}: ${payload.body || ''}`);
      }
    );
  }, []);

  const loadSubscriptions = async () => {
    if (!authService.getStoredToken()) {
      setSubscribedCreatorsMap({});
      setSubscribedCreatorsList([]);
      setSubscribedVideos([]);
      return;
    }
    try {
      const data = await videoService.getSubscriptions();
      const map: Record<string, boolean> = {};
      data.creator_ids.forEach((cid) => {
        map[cid] = true;
      });
      setSubscribedCreatorsMap(map);
      setSubscribedCreatorsList(data.creators);
      setSubscribedVideos(data.videos);
    } catch {
      // ignore if offline
    }
  };

  useEffect(() => {
    if (user) {
      loadVideos();
      loadWalletAndQuotas();
      loadSubscriptions();
      authService.getProfile().then((freshProfile) => {
        if (freshProfile && freshProfile.id) {
          setUser((prev) => ({ ...prev, ...freshProfile }));
        }
      }).catch(() => {});

      // Register device for Web Push notifications
      enableWebPush(
        async (token, platform) => {
          await adminService.registerDeviceToken(token, platform);
        },
        (payload) => {
          showToast(`🔔 ${payload.title || 'Alert'}: ${payload.body || ''}`);
        }
      );
    } else {
      setSubscribedCreatorsMap({});
      setSubscribedCreatorsList([]);
      setSubscribedVideos([]);
    }
  }, [user?.id]);

  // Auth Handlers
  const handleAuthSuccess = (_token: string, authedUser: User) => {
    if (_token && authedUser) {
      authService.setStoredAuth(_token, authedUser);
    }
    setUser(authedUser);
    setIsAuthOpen(false);
    showToast(`Welcome ${authedUser.channelName || authedUser.name}!`);
    loadWalletAndQuotas(authedUser.id);

    // Enable push notifications
    enableWebPush(
      async (token, platform) => {
        await adminService.registerDeviceToken(token, platform);
      },
      (payload) => {
        showToast(`🔔 ${payload.title || 'Alert'}: ${payload.body || ''}`);
      }
    );
  };

  const handleLogout = () => {
    disableWebPush(async (token) => {
      await adminService.unregisterDeviceToken(token);
    });
    authService.logout();
    sessionStorage.removeItem('aura_active_tab');
    setUser(null);
    setWallet(null);
    setQuota(null);
    setSubscribedCreatorsMap({});
    setSubscribedCreatorsList([]);
    setSubscribedVideos([]);
    setActiveTab('discover');
    showToast('Logged out successfully');
  };

  const handleOpenVideo = (video: Video) => {
    setTheaterVideo(video);
    const targetPath = `/video/${encodeURIComponent(video.id)}`;
    if (window.location.pathname !== targetPath) {
      window.history.pushState({ videoId: video.id }, '', targetPath);
    }
    setWatchHistoryIds((prev) => {
      const next = [video.id, ...prev.filter((id) => id !== video.id)].slice(0, 50);
      try {
        localStorage.setItem('aura_history_ids', JSON.stringify(next));
      } catch {}
      return next;
    });
    videoService.recordView(video.id).catch(() => {});
  };

  const handleCloseTheater = () => {
    setTheaterVideo(null);
    if (window.location.pathname.startsWith('/video/') || new URLSearchParams(window.location.search).has('v')) {
      window.history.pushState({}, '', '/');
    }
  };

  // Interaction Handlers
  const handleLike = async (videoId: string) => {
    if (!user) {
      setAuthGateState({ isOpen: true, action: 'like' });
      return;
    }
    const isCurrentlyLiked = !!likedVideosMap[videoId];
    const targetLiked = !isCurrentlyLiked;
    const prevVideo = videos.find((v) => v.id === videoId) || (theaterVideo?.id === videoId ? theaterVideo : null);
    const prevCount = prevVideo ? (prevVideo.likes_count ?? prevVideo.likes ?? 0) : 0;
    const optimisticCount = Math.max(0, prevCount + (targetLiked ? 1 : -1));

    const applyLikeState = (liked: boolean, count: number) => {
      setLikedVideosMap((prev) => {
        const next = { ...prev, [videoId]: liked };
        try {
          localStorage.setItem('aura_liked_map', JSON.stringify(next));
        } catch {}
        return next;
      });
      setVideos((prev) =>
        prev.map((v) =>
          v.id === videoId
            ? { ...v, is_liked: liked, likes: count, likes_count: count }
            : v
        )
      );
      setTheaterVideo((prev) =>
        prev && prev.id === videoId
          ? { ...prev, is_liked: liked, likes: count, likes_count: count }
          : prev
      );
    };

    applyLikeState(targetLiked, optimisticCount);

    try {
      const res = await videoService.likeVideo(videoId, isCurrentlyLiked);
      if (typeof res?.likes_count === 'number') {
        applyLikeState(Boolean(res.liked), res.likes_count);
      }
    } catch {
      applyLikeState(isCurrentlyLiked, prevCount);
      showToast('Could not update like right now');
    }
  };

  const handleBookmark = (videoId: string) => {
    const isSaved = !!bookmarkedVideosMap[videoId];
    setBookmarkedVideosMap((prev) => {
      const next = { ...prev, [videoId]: !isSaved };
      try {
        localStorage.setItem('aura_saved_map', JSON.stringify(next));
      } catch {}
      return next;
    });
    showToast(isSaved ? 'Removed from saved' : 'Saved to Library bookmarks');
  };

  const handleShare = async (videoOrId: Video | string) => {
    const vid = typeof videoOrId === 'string' ? videos.find((v) => v.id === videoOrId) : videoOrId;
    const shareUrl = vid
      ? `${window.location.origin}/video/${encodeURIComponent(vid.id)}`
      : window.location.origin;

    if (vid) {
      videoService.shareVideo(vid.id).then((res) => {
        if (typeof res?.shares_count === 'number') {
          setVideos((prev) =>
            prev.map((v) => (v.id === vid.id ? { ...v, shares_count: res.shares_count } : v))
          );
          setTheaterVideo((prev) =>
            prev && prev.id === vid.id ? { ...prev, shares_count: res.shares_count } : prev
          );
        }
      }).catch(() => {});
    }

    if (navigator.share && vid) {
      try {
        await navigator.share({
          title: vid.title,
          text: `Watch "${vid.title}" on Aura Entertainment`,
          url: shareUrl,
        });
        return;
      } catch (err: any) {
        if (err?.name === 'AbortError') return;
      }
    }

    try {
      await navigator.clipboard.writeText(shareUrl);
      showToast('Video link copied to clipboard!');
    } catch {
      showToast(`Share link: ${shareUrl}`);
    }
  };

  const handleSubscribe = async (creatorId: string, creatorLabel?: string) => {
    if (!user) {
      setAuthGateState({ isOpen: true, action: 'subscribe', details: creatorLabel || creatorId });
      return;
    }
    if (!creatorId) return;
    const isSubbed = !!subscribedCreatorsMap[creatorId];
    setSubscribedCreatorsMap((prev) => ({ ...prev, [creatorId]: !isSubbed }));
    try {
      const res = await videoService.toggleSubscribe(creatorId, isSubbed);
      setSubscribedCreatorsMap((prev) => ({ ...prev, [creatorId]: res.subscribed }));
      showToast(
        res.subscribed
          ? `Subscribed to ${creatorLabel || 'creator'}!`
          : `Unsubscribed from ${creatorLabel || 'creator'}`
      );
      loadSubscriptions();
    } catch (err) {
      setSubscribedCreatorsMap((prev) => ({ ...prev, [creatorId]: isSubbed }));
      const msg = err instanceof Error ? err.message : 'Subscription failed';
      showToast(msg);
    }
  };

  const handleOpenComments = (videoIdOrVideo: string | Video) => {
    const id = typeof videoIdOrVideo === 'string' ? videoIdOrVideo : videoIdOrVideo.id;
    setActiveCommentVideoId(id);
    videoService.getComments(id).then((cmts) => {
      setCommentsMap((prev) => ({ ...prev, [id]: cmts }));
    });
  };

  const handlePostComment = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!user) {
      setAuthGateState({ isOpen: true, action: 'comment' });
      return;
    }
    if (!activeCommentVideoId || !newCommentText.trim()) return;

    const targetVideoId = activeCommentVideoId;
    const text = newCommentText.trim();
    const tempId = `c-${Date.now()}`;
    const newComment: ReelComment = {
      id: tempId,
      videoId: targetVideoId,
      userId: user.id,
      userName: user.name,
      author: user.name,
      userHandle: user.handle || 'creator',
      userAvatar: user.avatar || `https://api.dicebear.com/7.x/bottts/svg?seed=${user.id}`,
      text,
      likes: 0,
      time: 'Just now',
      createdAt: new Date().toISOString(),
    };

    setCommentsMap((prev) => ({
      ...prev,
      [targetVideoId]: [newComment, ...(prev[targetVideoId] || [])],
    }));
    setVideos((prev) =>
      prev.map((v) =>
        v.id === targetVideoId
          ? { ...v, commentsCount: (v.commentsCount ?? v.comments_count ?? 0) + 1, comments_count: (v.comments_count ?? v.commentsCount ?? 0) + 1 }
          : v
      )
    );
    setTheaterVideo((prev) =>
      prev && prev.id === targetVideoId
        ? { ...prev, commentsCount: (prev.commentsCount ?? prev.comments_count ?? 0) + 1, comments_count: (prev.comments_count ?? prev.commentsCount ?? 0) + 1 }
        : prev
    );
    setNewCommentText('');

    try {
      const saved = await videoService.postComment(targetVideoId, text);
      setCommentsMap((prev) => ({
        ...prev,
        [targetVideoId]: (prev[targetVideoId] || []).map((c) =>
          c.id === tempId
            ? {
                ...c,
                id: saved?.id || c.id,
                author: saved?.user_name || c.author,
                userName: saved?.user_name || c.userName,
              }
            : c
        ),
      }));
    } catch (err) {
      setCommentsMap((prev) => ({
        ...prev,
        [targetVideoId]: (prev[targetVideoId] || []).filter((c) => c.id !== tempId),
      }));
      setVideos((prev) =>
        prev.map((v) =>
          v.id === targetVideoId
            ? { ...v, commentsCount: Math.max(0, (v.commentsCount ?? v.comments_count ?? 1) - 1), comments_count: Math.max(0, (v.comments_count ?? v.commentsCount ?? 1) - 1) }
            : v
        )
      );
      setTheaterVideo((prev) =>
        prev && prev.id === targetVideoId
          ? { ...prev, commentsCount: Math.max(0, (prev.commentsCount ?? prev.comments_count ?? 1) - 1), comments_count: Math.max(0, (prev.comments_count ?? prev.commentsCount ?? 1) - 1) }
          : prev
      );
      showToast(err instanceof Error ? err.message : 'Failed to post comment');
    }
  };

  // Studio Navigation Helpers
  const handleNavigateStudio = (section: StudioSection) => {
    setActiveTab('studio');
    setStudioSubTab(section);
  };

  // Derived video lists
  const filteredVideos = searchQuery.trim()
    ? videos.filter(
        (v) =>
          v.title.toLowerCase().includes(searchQuery.toLowerCase()) ||
          v.category.toLowerCase().includes(searchQuery.toLowerCase()) ||
          (v.creatorName || v.creator_name || '').toLowerCase().includes(searchQuery.toLowerCase())
      )
    : videos;

  const savedVideos = videos.filter((v) => bookmarkedVideosMap[v.id]);
  const likedVideosList = videos.filter((v) => likedVideosMap[v.id]);
  const historyVideosList = watchHistoryIds
    .map((id) => videos.find((v) => v.id === id))
    .filter((v): v is Video => Boolean(v));

  if (complianceRoute) {
    return (
      <PublicComplianceView
        initialRoute={complianceRoute}
        onBackToApp={() => {
          window.history.pushState({}, '', '/');
          setComplianceRoute(null);
        }}
        onAccountDeleted={() => {
          authService.logout();
          setUser(null);
          setWallet(null);
          setQuota(null);
        }}
      />
    );
  }

  const isFullBleedAdmin = activeTab === 'admin' && user?.role === 'admin';

  return (
    <div className="ott-shell">
      {/* Toast Notification */}
      {toastMessage && (
        <div className="fixed top-5 left-1/2 -translate-x-1/2 z-[100] px-4 py-2.5 rounded-full bg-[#12151D]/95 backdrop-blur-2xl border border-white/[0.08] text-xs font-semibold text-[#F5F5F7] shadow-[0_20px_50px_rgba(0,0,0,0.8),inset_0_1px_0_0_rgba(255,255,255,0.08)] animate-fade-in flex items-center gap-2.5">
          <div className="w-2 h-2 rounded-full bg-[#10B981] animate-ping" />
          <span>{toastMessage}</span>
        </div>
      )}

      {isFullBleedAdmin ? (
        <AdminView
          videos={videos}
          user={user}
          onBackToApp={() => setActiveTab('discover')}
          onLogout={handleLogout}
          onModerateSuccess={loadVideos}
          onSelectVideo={(v) => setTheaterVideo(v)}
        />
      ) : (
        <>
          {/* Desktop Left Sidebar (Fixed) */}
          <Sidebar
            activeTab={activeTab}
            setActiveTab={setActiveTab}
            user={user}
            onOpenUpload={() => (user ? setIsUploadOpen(true) : setIsAuthOpen(true))}
            onOpenAuth={() => setIsAuthOpen(true)}
            onLogout={handleLogout}
            onOpenSupport={() => (user ? setIsSupportOpen(true) : setIsAuthOpen(true))}
            onOpenTerms={() => setLegalModalState({ isOpen: true, tab: 'terms' })}
            onOpenPrivacy={() => setLegalModalState({ isOpen: true, tab: 'privacy' })}
          />

          {/* Main Center Content Column (Header + Dynamic View) */}
          <div className="ott-main-column">
            {/* Sticky Header */}
            <Header
              searchQuery={searchQuery}
              setSearchQuery={setSearchQuery}
              user={user}
              kyc={null}
              onOpenUpload={() => (user ? setIsUploadOpen(true) : setIsAuthOpen(true))}
              onOpenAuth={() => setIsAuthOpen(true)}
              onLogout={handleLogout}
              onNavigateStudio={handleNavigateStudio}
              onOpenKYC={() => (user ? setIsKYCOpen(true) : setIsAuthOpen(true))}
              onNavigateAdmin={() => setActiveTab('admin')}
              onOpenSupport={() => (user ? setIsSupportOpen(true) : setIsAuthOpen(true))}
            />

            {/* Scrollable Main View Container (Sidebar & Header remain fixed) */}
            <main className="ott-scroll-view">
              {activeTab === 'discover' && (
                <ExploreView
                  videos={filteredVideos}
                  onSelectVideo={handleOpenVideo}
                  onNavigateTab={(tab) => setActiveTab(tab as MainNavTab)}
                />
              )}

              {activeTab === 'feed' && (
                <div className="min-h-[calc(100dvh-140px)] flex justify-center">
                  <ReelsFeed
                    videos={filteredVideos}
                    subscribedCreators={subscribedCreatorsMap}
                    bookmarkedVideos={bookmarkedVideosMap}
                    likedVideos={likedVideosMap}
                    commentsMap={commentsMap}
                    onLike={handleLike}
                    onBookmark={handleBookmark}
                    onShare={handleShare}
                    onSubscribe={handleSubscribe}
                    onOpenComments={handleOpenComments}
                    onOpenUpload={() => (user ? setIsUploadOpen(true) : setIsAuthOpen(true))}
                    onWatchTick={() => {}}
                  />
                </div>
              )}

              {activeTab === 'subscriptions' && (
                <SubscriptionsView
                  videos={subscribedVideos}
                  creators={subscribedCreatorsList}
                  isSignedIn={!!user}
                  onOpenAuth={() => setIsAuthOpen(true)}
                  onSelectVideo={handleOpenVideo}
                  onNavigateTab={(tab) => setActiveTab(tab as MainNavTab)}
                />
              )}

              {activeTab === 'library' && (
                <LibraryView
                  savedVideos={savedVideos}
                  likedVideos={likedVideosList}
                  historyVideos={historyVideosList}
                  onSelectVideo={handleOpenVideo}
                  onNavigateTab={(tab) => setActiveTab(tab as MainNavTab)}
                />
              )}

              {activeTab === 'studio' && (
                <StudioView
                  user={
                    user || {
                      id: 'usr-guest',
                      name: 'Creator Partner',
                      handle: 'creator',
                      email: 'creator@aura.com',
                      role: 'creator',
                      tier: 'Silver',
                      balance: 250,
                      subscribersCount: 142,
                    }
                  }
                  videos={videos}
                  wallet={wallet}
                  quota={quota}
                  activeSubTab={studioSubTab}
                  onSubTabChange={(tab) => setStudioSubTab(tab)}
                  onOpenUpload={() => setIsUploadOpen(true)}
                  onOpenKYC={() => setIsKYCOpen(true)}
                  onOpenWithdraw={() => setIsWithdrawOpen(true)}
                  onSelectVideo={(video) => setTheaterVideo(video)}
                  onUserUpdate={(updated) => setUser(updated)}
                />
              )}
            </main>
          </div>

          {/* Mobile Bottom Navigation Bar (Hidden on Desktop) */}
          <MobileNav
            activeTab={activeTab}
            setActiveTab={setActiveTab}
            user={user}
            onOpenAuth={() => setIsAuthOpen(true)}
          />
        </>
      )}

      {/* Modals & Slide-overs */}
      <AuthModal
        isOpen={isAuthOpen}
        onClose={() => setIsAuthOpen(false)}
        onAuthSuccess={handleAuthSuccess}
        onOpenTerms={() => setLegalModalState({ isOpen: true, tab: 'terms' })}
        onOpenPrivacy={() => setLegalModalState({ isOpen: true, tab: 'privacy' })}
      />

      <UploadModal
        isOpen={isUploadOpen}
        quota={quota}
        onClose={() => setIsUploadOpen(false)}
        onUploadSuccess={() => {
          showToast('Video published successfully!');
          loadVideos();
          loadWalletAndQuotas();
        }}
      />

      <TheaterModal
        video={theaterVideo}
        isOpen={!!theaterVideo}
        onClose={handleCloseTheater}
        onLike={handleLike}
        onShare={handleShare}
        onOpenComments={handleOpenComments}
        isLiked={theaterVideo ? !!likedVideosMap[theaterVideo.id] : false}
        onSubscribe={handleSubscribe}
        isSubscribed={
          theaterVideo
            ? !!subscribedCreatorsMap[
                theaterVideo.user_id ||
                  theaterVideo.creatorId ||
                  theaterVideo.creatorHandle ||
                  theaterVideo.creator_name ||
                  ''
              ]
            : false
        }
      />

      <KYCModal
        isOpen={isKYCOpen}
        onClose={() => setIsKYCOpen(false)}
        onOpenTerms={() => setLegalModalState({ isOpen: true, tab: 'terms' })}
        onSuccess={() => {
          showToast('Bank KYC verified! Direct payouts enabled.');
          loadWalletAndQuotas();
        }}
      />

      {wallet?.payoutUnlocked && (
        <WithdrawModal
          isOpen={isWithdrawOpen}
          availableBalance={wallet?.availableBalance ?? 0}
          onClose={() => setIsWithdrawOpen(false)}
          onOpenKYC={() => setIsKYCOpen(true)}
          onSuccess={() => {
            showToast('Payout request submitted for admin approval.');
            loadWalletAndQuotas();
          }}
        />
      )}

      <SupportChatModal
        isOpen={isSupportOpen}
        onClose={() => setIsSupportOpen(false)}
        userName={user?.name || user?.email || 'Creator'}
      />

      <CommentsDrawer
        isOpen={!!activeCommentVideoId}
        onClose={() => setActiveCommentVideoId(null)}
        comments={activeCommentVideoId ? commentsMap[activeCommentVideoId] || [] : []}
        newCommentText={newCommentText}
        setNewCommentText={setNewCommentText}
        onPostComment={handlePostComment}
      />

      <AuthRequiredModal
        isOpen={authGateState.isOpen}
        action={authGateState.action}
        details={authGateState.details}
        onClose={() => setAuthGateState((prev) => ({ ...prev, isOpen: false }))}
        onLogin={() => setIsAuthOpen(true)}
      />

      <LegalModal
        isOpen={legalModalState.isOpen}
        onClose={() => setLegalModalState((prev) => ({ ...prev, isOpen: false }))}
        initialTab={legalModalState.tab}
      />
    </div>
  );
}

export default App;
