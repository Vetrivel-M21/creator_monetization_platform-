import React, { useEffect, useState } from 'react';
import {
  ShieldCheck,
  FileText,
  Trash2,
  ArrowLeft,
  CheckCircle2,
  AlertTriangle,
  Mail,
  Lock,
  KeyRound,
  Scale,
} from 'lucide-react';
import { request, getAuthToken } from '../services/api';

export type ComplianceRoute = 'privacy' | 'terms' | 'delete-account';

interface PublicComplianceViewProps {
  initialRoute: ComplianceRoute;
  onBackToApp: () => void;
  onAccountDeleted?: () => void;
}

export const PublicComplianceView: React.FC<PublicComplianceViewProps> = ({
  initialRoute,
  onBackToApp,
  onAccountDeleted,
}) => {
  const [route, setRoute] = useState<ComplianceRoute>(initialRoute);

  // Account Deletion Form State
  const [authMethod, setAuthMethod] = useState<'password' | 'otp'>('password');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [otp, setOtp] = useState('');
  const [reason, setReason] = useState('');
  const [confirmText, setConfirmText] = useState('');
  const [otpSent, setOtpSent] = useState(false);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [isSendingOtp, setIsSendingOtp] = useState(false);
  const [statusError, setStatusError] = useState<string | null>(null);
  const [statusSuccess, setStatusSuccess] = useState<string | null>(null);

  const hasWebSession = Boolean(getAuthToken());

  useEffect(() => {
    setRoute(initialRoute);
  }, [initialRoute]);

  useEffect(() => {
    const titles: Record<ComplianceRoute, string> = {
      privacy: 'Privacy Policy — Aura Entertainment',
      terms: 'Terms of Service — Aura Entertainment',
      'delete-account': 'Account & Data Deletion — Aura Entertainment',
    };
    document.title = titles[route];
  }, [route]);

  const navigateRoute = (next: ComplianceRoute) => {
    setRoute(next);
    const paths: Record<ComplianceRoute, string> = {
      privacy: '/privacy-policy',
      terms: '/terms',
      'delete-account': '/delete-account',
    };
    window.history.pushState({}, '', paths[next]);
  };

  const handleSendOtp = async () => {
    const cleanEmail = email.trim().toLowerCase();
    if (!cleanEmail || !cleanEmail.includes('@')) {
      setStatusError('Please enter your registered email address.');
      return;
    }
    setIsSendingOtp(true);
    setStatusError(null);
    setStatusSuccess(null);
    try {
      await request('/auth/send-otp', {
        method: 'POST',
        body: JSON.stringify({ email: cleanEmail }),
      });
      setOtpSent(true);
      setStatusSuccess(`A 6-digit verification code has been sent to ${cleanEmail}.`);
    } catch (err: any) {
      setStatusError(err?.message || 'Failed to send verification code.');
    } finally {
      setIsSendingOtp(false);
    }
  };

  const handleSignedInDelete = async (e: React.FormEvent) => {
    e.preventDefault();
    if (confirmText.trim().toUpperCase() !== 'DELETE') {
      setStatusError('Please type DELETE to confirm permanent account deletion.');
      return;
    }
    setIsSubmitting(true);
    setStatusError(null);
    setStatusSuccess(null);
    try {
      const res = await request<{ status: string; message: string }>('/user/account', {
        method: 'DELETE',
      });
      setStatusSuccess(
        res.message || 'Your Aura Entertainment account and personal data have been permanently deleted.'
      );
      onAccountDeleted?.();
    } catch (err: any) {
      setStatusError(err?.message || 'Failed to delete account.');
    } finally {
      setIsSubmitting(false);
    }
  };

  const handlePublicDelete = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleanEmail = email.trim().toLowerCase();
    if (!cleanEmail || !cleanEmail.includes('@')) {
      setStatusError('Please enter a valid registered email address.');
      return;
    }
    if (authMethod === 'password' && !password) {
      setStatusError('Please enter your account password.');
      return;
    }
    if (authMethod === 'otp' && otp.trim().length < 6) {
      setStatusError('Please enter the 6-digit verification code sent to your email.');
      return;
    }
    if (confirmText.trim().toUpperCase() !== 'DELETE') {
      setStatusError('Please type DELETE to confirm permanent account deletion.');
      return;
    }

    setIsSubmitting(true);
    setStatusError(null);
    setStatusSuccess(null);
    try {
      const res = await request<{ status: string; message: string }>('/public/delete-account', {
        method: 'POST',
        body: JSON.stringify({
          email: cleanEmail,
          password: authMethod === 'password' ? password : '',
          otp: authMethod === 'otp' ? otp.trim() : '',
          reason: reason.trim(),
        }),
      });
      setStatusSuccess(
        res.message || 'Your Aura Entertainment account and associated personal data have been permanently deleted.'
      );
      setPassword('');
      setOtp('');
      setConfirmText('');
    } catch (err: any) {
      setStatusError(err?.message || 'Verification failed. Please check your details and try again.');
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <div className="w-full h-screen overflow-y-auto bg-[#F8FAFC] text-[#0F172A]">
      {/* Top Bar */}
      <header className="sticky top-0 z-20 bg-white/95 backdrop-blur border-b border-[#DCE7F6]">
        <div className="max-w-4xl mx-auto px-4 sm:px-6 h-16 flex items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <img
              src="/assets/aura_mobile_app_icon_dark_squircle.png"
              alt="Aura Entertainment"
              className="w-9 h-9 rounded-xl object-contain"
            />
            <div>
              <h1 className="text-sm font-bold tracking-tight text-[#0F172A]">
                Aura Entertainment
              </h1>
              <p className="text-[11px] text-[#64748B]">
                Trust, Safety &amp; Google Play Compliance Center
              </p>
            </div>
          </div>

          <button
            type="button"
            onClick={onBackToApp}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-full text-xs font-semibold bg-[#EFF6FF] text-[#2563EB] hover:bg-[#DBEAFE] transition-colors cursor-pointer"
          >
            <ArrowLeft size={14} />
            <span>Back to App</span>
          </button>
        </div>

        {/* Route Tabs */}
        <div className="max-w-4xl mx-auto px-4 sm:px-6 flex gap-2 overflow-x-auto pb-0">
          <button
            type="button"
            onClick={() => navigateRoute('privacy')}
            className={`flex items-center gap-2 px-4 py-2.5 text-xs font-semibold border-b-2 whitespace-nowrap cursor-pointer ${
              route === 'privacy'
                ? 'border-[#2563EB] text-[#2563EB]'
                : 'border-transparent text-[#64748B] hover:text-[#0F172A]'
            }`}
          >
            <ShieldCheck size={15} />
            <span>Privacy Policy</span>
          </button>

          <button
            type="button"
            onClick={() => navigateRoute('terms')}
            className={`flex items-center gap-2 px-4 py-2.5 text-xs font-semibold border-b-2 whitespace-nowrap cursor-pointer ${
              route === 'terms'
                ? 'border-[#2563EB] text-[#2563EB]'
                : 'border-transparent text-[#64748B] hover:text-[#0F172A]'
            }`}
          >
            <FileText size={15} />
            <span>Terms of Service</span>
          </button>

          <button
            type="button"
            onClick={() => navigateRoute('delete-account')}
            className={`flex items-center gap-2 px-4 py-2.5 text-xs font-semibold border-b-2 whitespace-nowrap cursor-pointer ${
              route === 'delete-account'
                ? 'border-red-600 text-red-600'
                : 'border-transparent text-[#64748B] hover:text-[#0F172A]'
            }`}
          >
            <Trash2 size={15} />
            <span>Delete Account</span>
          </button>
        </div>
      </header>

      {/* Main Content */}
      <main className="max-w-4xl mx-auto px-4 sm:px-6 py-8">
        {route === 'privacy' && (
          <article className="bg-white border border-[#DCE7F6] rounded-3xl p-6 sm:p-8 shadow-sm space-y-6 text-sm text-[#334155] leading-relaxed">
            <div className="flex items-start gap-3 p-4 rounded-2xl bg-[#ECFDF5] border border-[#A7F3D0]">
              <CheckCircle2 size={20} className="text-[#059669] shrink-0 mt-0.5" />
              <div>
                <h2 className="text-lg font-bold text-[#0F172A]">Privacy Policy — Aura Entertainment</h2>
                <p className="text-xs text-[#065F46] mt-1">
                  Effective Date: December 2026 • Operated by ARMSS Media / Aura Pictures (entertainment.aurapictures.online)
                </p>
              </div>
            </div>

            <section className="space-y-3">
              <h3 className="text-base font-bold text-[#0F172A]">1. Information We Collect &amp; Why</h3>
              <p>
                We only collect information needed to operate Aura Entertainment, authenticate your account, stream videos, moderate content, and settle creator earnings:
              </p>
              <div className="overflow-x-auto rounded-2xl border border-[#DCE7F6]">
                <table className="w-full text-left text-xs border-collapse">
                  <thead className="bg-[#F8FAFC] text-[#0F172A]">
                    <tr>
                      <th className="p-3 border-b border-[#DCE7F6]">Data Type</th>
                      <th className="p-3 border-b border-[#DCE7F6]">Examples</th>
                      <th className="p-3 border-b border-[#DCE7F6]">Purpose</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[#E2E8F0]">
                    <tr>
                      <td className="p-3 font-semibold text-[#0F172A]">Account &amp; Profile</td>
                      <td className="p-3">Full name, email address, optional phone number, age, channel name, bio, profile avatar</td>
                      <td className="p-3">Account creation, sign-in, channel display, and creator support</td>
                    </tr>
                    <tr>
                      <td className="p-3 font-semibold text-[#0F172A]">Google Sign-In</td>
                      <td className="p-3">Verified Google email, display name, Google profile photo, OAuth token</td>
                      <td className="p-3">One-tap authentication when you choose Continue with Google</td>
                    </tr>
                    <tr>
                      <td className="p-3 font-semibold text-[#0F172A]">Creator KYC &amp; Payouts</td>
                      <td className="p-3">Aadhaar number, PAN number, bank account number, IFSC code, bank &amp; holder name</td>
                      <td className="p-3">Identity verification, tax compliance, and bank royalty withdrawals (18+ creators only)</td>
                    </tr>
                    <tr>
                      <td className="p-3 font-semibold text-[#0F172A]">User Content &amp; Activity</td>
                      <td className="p-3">Uploaded videos, thumbnails, comments, likes, shares, watch counts, moderation reports</td>
                      <td className="p-3">Video streaming, creator quota calculation, and community safety</td>
                    </tr>
                    <tr>
                      <td className="p-3 font-semibold text-[#0F172A]">Device &amp; Push Token</td>
                      <td className="p-3">Firebase Cloud Messaging (FCM) token and device platform (Android / Web)</td>
                      <td className="p-3">Sending video review, KYC, and payout status notifications</td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </section>

            <section className="space-y-2">
              <h3 className="text-base font-bold text-[#0F172A]">2. Mobile App Permissions &amp; Why We Request Them</h3>
              <ul className="list-disc pl-5 space-y-1.5">
                <li><strong>Notifications (POST_NOTIFICATIONS):</strong> Optional permission used to notify creators about video review status, KYC verification updates, payout transfers, and channel activity.</li>
                <li><strong>Photos &amp; Videos / Media Access (READ_MEDIA_IMAGES / READ_MEDIA_VIDEO / READ_EXTERNAL_STORAGE):</strong> Used only when you choose to select a video file, thumbnail image, or channel logo from your device for upload.</li>
                <li><strong>Internet &amp; Network State:</strong> Required to stream videos and sync creator dashboard data securely over HTTPS.</li>
              </ul>
            </section>

            <section className="space-y-2">
              <h3 className="text-base font-bold text-[#0F172A]">3. How We Use, Share &amp; Protect Your Data</h3>
              <p>
                All network traffic between the mobile app, web platform, and servers is encrypted via HTTPS/TLS. Passwords are salted and hashed with bcrypt. We <strong>do not sell</strong> your personal data to advertisers and <strong>do not</strong> include third-party advertising SDKs.
              </p>
              <p>
                Data is shared only with essential service providers strictly required to run the platform:
              </p>
              <ul className="list-disc pl-5 space-y-1">
                <li><strong>Google Firebase / Google Sign-In:</strong> For authentication and push notification delivery.</li>
                <li><strong>Email &amp; Payout Partners:</strong> For sending 6-digit email verification codes and settling creator bank withdrawals.</li>
              </ul>
            </section>

            <section className="space-y-2">
              <h3 className="text-base font-bold text-[#0F172A]">4. Data Retention, Account Deletion &amp; User Rights</h3>
              <p>
                We retain your account data only while your account is active. You may permanently delete your account and personal data at any time:
              </p>
              <ul className="list-disc pl-5 space-y-1">
                <li><strong>In-App:</strong> Open Aura Entertainment &rarr; Profile &rarr; <em>Delete Account &amp; Data</em>.</li>
                <li>
                  <strong>On the Web:</strong> Visit our{' '}
                  <button
                    type="button"
                    onClick={() => navigateRoute('delete-account')}
                    className="text-[#2563EB] font-semibold underline cursor-pointer"
                  >
                    Account Deletion Portal
                  </button>{' '}
                  at <code className="text-xs bg-slate-100 px-1.5 py-0.5 rounded">https://entertainment.aurapictures.online/delete-account</code>.
                </li>
              </ul>
              <p className="text-xs text-[#64748B]">
                Upon deletion, your profile, channel, uploaded videos, comments, KYC records, support threads, and FCM tokens are permanently removed. Completed financial payout audit records may be retained only where required by applicable tax or banking law.
              </p>
            </section>

            <section className="space-y-2">
              <h3 className="text-base font-bold text-[#0F172A]">5. Age Eligibility &amp; Children&apos;s Privacy</h3>
              <p>
                Aura Entertainment is intended for users aged <strong>13 and older</strong> (and <strong>18+</strong> for creator monetization KYC and bank payouts). We do not knowingly collect personal information from children under 13. If you believe a child under 13 has provided personal data, please contact us for immediate removal.
              </p>
            </section>

            <section className="space-y-2">
              <h3 className="text-base font-bold text-[#0F172A]">6. Contact Us</h3>
              <p>
                For privacy inquiries, data access, or deletion assistance, contact{' '}
                <a href="mailto:armssinfotect@gmail.com" className="text-[#2563EB] underline font-medium">
                  armssinfotect@gmail.com
                </a>.
              </p>
            </section>
          </article>
        )}

        {route === 'terms' && (
          <article className="bg-white border border-[#DCE7F6] rounded-3xl p-6 sm:p-8 shadow-sm space-y-6 text-sm text-[#334155] leading-relaxed">
            <div className="flex items-start gap-3 p-4 rounded-2xl bg-[#EFF6FF] border border-[#BFDBFE]">
              <Scale size={20} className="text-[#2563EB] shrink-0 mt-0.5" />
              <div>
                <h2 className="text-lg font-bold text-[#0F172A]">Terms of Service &amp; Community Guidelines</h2>
                <p className="text-xs text-[#1E40AF] mt-1">
                  Aura Entertainment Creator Monetization Platform • Last updated December 2026
                </p>
              </div>
            </div>

            <section className="space-y-2">
              <h3 className="text-base font-bold text-[#0F172A]">1. Human-Authored Content Policy</h3>
              <p>
                All uploaded videos (16:9 landscape and 9:16 shorts) must be original, human-authored content. Automated AI-generated spam, cloned voices, and copyright-infringing uploads are strictly prohibited and subject to removal and account suspension.
              </p>
            </section>

            <section className="space-y-2">
              <h3 className="text-base font-bold text-[#0F172A]">2. User-Generated Content (UGC) Safety &amp; Moderation</h3>
              <p>
                We maintain zero tolerance for abusive, hateful, harassing, sexually explicit, or illegal content. Users can report any video or comment in-app and block creators immediately. Our moderation team reviews flagged content and takes action within 24 hours.
              </p>
            </section>

            <section className="space-y-2">
              <h3 className="text-base font-bold text-[#0F172A]">3. Creator Monetization &amp; Bank Payouts</h3>
              <p>
                Creator earnings and milestone rewards are unlocked upon admin verification of uploaded videos and verified bank KYC (Aadhaar, PAN, bank account, and IFSC). Payout transfers are processed through authorized banking channels.
              </p>
            </section>

            <section className="space-y-2">
              <h3 className="text-base font-bold text-[#0F172A]">4. Account Termination</h3>
              <p>
                You may delete your account anytime in-app or via our{' '}
                <button
                  type="button"
                  onClick={() => navigateRoute('delete-account')}
                  className="text-[#2563EB] underline font-semibold cursor-pointer"
                >
                  Account Deletion Page
                </button>.
              </p>
            </section>
          </article>
        )}

        {route === 'delete-account' && (
          <div className="space-y-6">
            <section className="bg-white border border-[#DCE7F6] rounded-3xl p-6 sm:p-8 shadow-sm space-y-5">
              <div className="flex items-start gap-3 p-4 rounded-2xl bg-red-50 border border-red-200">
                <AlertTriangle size={20} className="text-red-600 shrink-0 mt-0.5" />
                <div>
                  <h2 className="text-lg font-bold text-[#0F172A]">
                    Delete Your Aura Entertainment Account
                  </h2>
                  <p className="text-xs text-red-700 mt-1">
                    Developer: ARMSS Media / Aura Pictures • App: Aura Entertainment (com.armss.creator_monetization_app)
                  </p>
                </div>
              </div>

              <div className="grid sm:grid-cols-2 gap-4 text-xs">
                <div className="p-4 rounded-2xl bg-[#F8FAFC] border border-[#DCE7F6] space-y-2">
                  <h3 className="font-bold text-[#0F172A]">Data Permanently Deleted</h3>
                  <ul className="list-disc pl-4 space-y-1 text-[#475569]">
                    <li>Account profile (name, email, phone, age, avatar)</li>
                    <li>Creator channel branding, uploaded videos &amp; comments</li>
                    <li>KYC verification records &amp; bank details</li>
                    <li>Wallet ledger, support threads &amp; FCM push tokens</li>
                  </ul>
                </div>

                <div className="p-4 rounded-2xl bg-[#F8FAFC] border border-[#DCE7F6] space-y-2">
                  <h3 className="font-bold text-[#0F172A]">How to Delete in the Mobile App</h3>
                  <ol className="list-decimal pl-4 space-y-1 text-[#475569]">
                    <li>Open the <strong>Aura Entertainment</strong> Android app</li>
                    <li>Sign in and tap your <strong>Profile</strong> icon</li>
                    <li>Tap <strong>Delete Account &amp; Data</strong></li>
                    <li>Type <strong>DELETE</strong> to permanently erase your account</li>
                  </ol>
                </div>
              </div>

              {statusError && (
                <div className="p-3.5 rounded-xl bg-red-50 border border-red-200 text-xs font-medium text-red-700">
                  {statusError}
                </div>
              )}

              {statusSuccess && (
                <div className="p-4 rounded-xl bg-emerald-50 border border-emerald-200 text-xs font-semibold text-emerald-800 flex items-center gap-2">
                  <CheckCircle2 size={18} className="shrink-0" />
                  <span>{statusSuccess}</span>
                </div>
              )}

              {hasWebSession ? (
                <form onSubmit={handleSignedInDelete} className="space-y-4 pt-2 border-t border-[#E2E8F0]">
                  <p className="text-xs text-[#475569]">
                    You are currently signed in on this browser. Type <strong>DELETE</strong> below to permanently delete your signed-in account immediately.
                  </p>
                  <input
                    type="text"
                    value={confirmText}
                    onChange={(e) => setConfirmText(e.target.value)}
                    placeholder="Type DELETE to confirm"
                    className="w-full px-4 py-2.5 rounded-xl border border-[#CBD5E1] text-sm focus:outline-none focus:ring-2 focus:ring-red-500"
                    required
                  />
                  <button
                    type="submit"
                    disabled={isSubmitting}
                    className="px-5 py-2.5 rounded-xl bg-red-600 hover:bg-red-700 text-white text-xs font-bold transition-colors disabled:opacity-50 cursor-pointer"
                  >
                    {isSubmitting ? 'Deleting Account...' : 'Permanently Delete My Account'}
                  </button>
                </form>
              ) : (
                <form onSubmit={handlePublicDelete} className="space-y-4 pt-2 border-t border-[#E2E8F0]">
                  <div className="flex flex-wrap gap-2">
                    <button
                      type="button"
                      onClick={() => {
                        setAuthMethod('password');
                        setStatusError(null);
                      }}
                      className={`inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl text-xs font-semibold border cursor-pointer ${
                        authMethod === 'password'
                          ? 'bg-[#EFF6FF] border-[#2563EB] text-[#2563EB]'
                          : 'bg-white border-[#E2E8F0] text-[#64748B]'
                      }`}
                    >
                      <Lock size={14} />
                      <span>Verify with Password</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setAuthMethod('otp');
                        setStatusError(null);
                      }}
                      className={`inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl text-xs font-semibold border cursor-pointer ${
                        authMethod === 'otp'
                          ? 'bg-[#EFF6FF] border-[#2563EB] text-[#2563EB]'
                          : 'bg-white border-[#E2E8F0] text-[#64748B]'
                      }`}
                    >
                      <KeyRound size={14} />
                      <span>Verify with Email Code (Google Sign-In / OTP)</span>
                    </button>
                  </div>

                  <div>
                    <label className="block text-xs font-semibold text-[#0F172A] mb-1">
                      Registered Email Address *
                    </label>
                    <div className="relative">
                      <Mail size={16} className="absolute left-3.5 top-3 text-[#94A3B8]" />
                      <input
                        type="email"
                        value={email}
                        onChange={(e) => setEmail(e.target.value)}
                        placeholder="you@example.com"
                        className="w-full pl-10 pr-4 py-2.5 rounded-xl border border-[#CBD5E1] text-sm focus:outline-none focus:ring-2 focus:ring-[#2563EB]"
                        required
                      />
                    </div>
                  </div>

                  {authMethod === 'password' ? (
                    <div>
                      <label className="block text-xs font-semibold text-[#0F172A] mb-1">
                        Account Password *
                      </label>
                      <input
                        type="password"
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        placeholder="Enter your password"
                        className="w-full px-4 py-2.5 rounded-xl border border-[#CBD5E1] text-sm focus:outline-none focus:ring-2 focus:ring-[#2563EB]"
                        required
                      />
                    </div>
                  ) : (
                    <div className="space-y-3">
                      <button
                        type="button"
                        onClick={handleSendOtp}
                        disabled={isSendingOtp}
                        className="px-4 py-2 rounded-xl bg-[#0F172A] text-white text-xs font-semibold hover:bg-[#1E293B] disabled:opacity-50 cursor-pointer"
                      >
                        {isSendingOtp ? 'Sending Code...' : otpSent ? 'Resend 6-Digit Code' : 'Send 6-Digit Verification Code'}
                      </button>
                      <div>
                        <label className="block text-xs font-semibold text-[#0F172A] mb-1">
                          6-Digit Email Verification Code *
                        </label>
                        <input
                          type="text"
                          value={otp}
                          onChange={(e) => setOtp(e.target.value)}
                          placeholder="000000"
                          maxLength={6}
                          className="w-full px-4 py-2.5 rounded-xl border border-[#CBD5E1] text-sm tracking-widest focus:outline-none focus:ring-2 focus:ring-[#2563EB]"
                          required
                        />
                      </div>
                    </div>
                  )}

                  <div>
                    <label className="block text-xs font-semibold text-[#0F172A] mb-1">
                      Reason for leaving (Optional)
                    </label>
                    <input
                      type="text"
                      value={reason}
                      onChange={(e) => setReason(e.target.value)}
                      placeholder="Optional feedback"
                      className="w-full px-4 py-2.5 rounded-xl border border-[#CBD5E1] text-sm focus:outline-none focus:ring-2 focus:ring-[#2563EB]"
                    />
                  </div>

                  <div>
                    <label className="block text-xs font-semibold text-[#0F172A] mb-1">
                      Type <span className="text-red-600">DELETE</span> to confirm permanent deletion *
                    </label>
                    <input
                      type="text"
                      value={confirmText}
                      onChange={(e) => setConfirmText(e.target.value)}
                      placeholder="DELETE"
                      className="w-full px-4 py-2.5 rounded-xl border border-[#CBD5E1] text-sm focus:outline-none focus:ring-2 focus:ring-red-500"
                      required
                    />
                  </div>

                  <button
                    type="submit"
                    disabled={isSubmitting}
                    className="w-full sm:w-auto px-6 py-3 rounded-xl bg-red-600 hover:bg-red-700 text-white text-xs font-bold transition-colors disabled:opacity-50 cursor-pointer"
                  >
                    {isSubmitting ? 'Processing Deletion...' : 'Permanently Delete Account & Data'}
                  </button>
                </form>
              )}

              <p className="text-[11px] text-[#64748B]">
                Need assistance? Contact our privacy &amp; support team at{' '}
                <a href="mailto:armssinfotect@gmail.com" className="text-[#2563EB] underline">
                  armssinfotect@gmail.com
                </a>.
              </p>
            </section>
          </div>
        )}
      </main>
    </div>
  );
};
