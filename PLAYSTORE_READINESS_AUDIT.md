# Google Play Store Readiness Audit & Upload Guide — Aura Entertainment

**Application ID:** `com.armss.creator_monetization_app`  
**App Name:** Aura Entertainment  
**Production Domain:** `https://entertainment.aurapictures.online`

---

## 1. Play Store Audit Fixes Implemented in Code

### A. Android Release Build & Security (`mobile/android/`)
- **Release Signing Config (`mobile/android/app/build.gradle.kts`)**: Configured `signingConfigs.release` reading `mobile/android/key.properties` (`mobile/android/key.properties.example` provided; `key.properties` and `*.jks`/`*.keystore` are gitignored).
- **Target & Compile SDK (`mobile/android/app/build.gradle.kts`)**: Enforced `compileSdk >= 35`, `targetSdk >= 35`, `minSdk >= 23`, and R8 shrinking (`isMinifyEnabled = true`, `isShrinkResources = true`, `mobile/android/app/proguard-rules.pro`).
- **Cleartext & Backup (`mobile/android/app/src/main/AndroidManifest.xml`)**:
  - Set `android:usesCleartextTraffic="false"` in release (`true` only in `src/debug/AndroidManifest.xml`).
  - Set `android:allowBackup="false"` so JWT tokens and creator profile data are not backed up unencrypted.
  - Removed unused `android.permission.CAMERA` (the app uses `FilePicker`, not the camera).
  - Added `<queries>` for `https` and `mailto` so external links to Privacy Policy and Account Deletion work on Android 11+.
  - Added Firebase default notification channel (`armss_general`) and icon metadata.

### B. Initial Screen Permissions & Prominent Disclosure (`mobile/lib/`)
- **Initial Launch Screen (`mobile/lib/presentation/screens/onboarding/initial_permissions_screen.dart`)**:
  - Shown on first app open (`mobile/lib/main.dart`) with clear prominent disclosure before requesting OS permissions:
    1. **Push Notifications (`POST_NOTIFICATIONS`)** — video review updates, KYC status, and payout settlements.
    2. **Photos & Videos (`READ_MEDIA_IMAGES`, `READ_MEDIA_VIDEO`, `READ_EXTERNAL_STORAGE` <= API 32)** — selecting videos, thumbnails, and channel logos for upload.
  - Provides both **Allow Permissions & Continue** and **Continue Without Optional Permissions** (Google Play forbids blocking core browsing/viewing if optional permissions are declined).
  - Also accessible anytime via **Profile -> App Permissions**.

> **Play Console Permissions Note (Photo/Video Policy):**  
> If Google Play review asks why `READ_MEDIA_IMAGES` and `READ_MEDIA_VIDEO` are declared (since `file_picker` can also use the system picker), either explain in Play Console Permissions Declaration that creators select local video masters and channel branding images for studio upload, OR remove `READ_MEDIA_IMAGES`/`READ_MEDIA_VIDEO` from `AndroidManifest.xml` if you switch purely to Android's system Photo Picker.

### C. Privacy Policy, Terms & Account Deletion URL (`frontend/`, `backend/`, `mobile/`)
- **Public Web Compliance URLs (`frontend/src/views/PublicComplianceView.tsx`, `frontend/src/App.tsx`)**:
  - **Privacy Policy URL:** `https://entertainment.aurapictures.online/privacy-policy`
  - **Account Deletion URL:** `https://entertainment.aurapictures.online/delete-account`
  - **Terms of Service URL:** `https://entertainment.aurapictures.online/terms`
- **In-App Account Deletion (`mobile/lib/presentation/screens/profile/profile_screen.dart`)**:
  - Added **Profile -> Delete Account & Data** (`DELETE /api/user/account`) requiring typing `DELETE` to permanently erase profile, channel, uploaded videos, comments, KYC, wallet ledger, support threads, and FCM tokens.
- **Public Web Account Deletion (`backend/handlers/compliance.go`)**:
  - Added `POST /api/public/delete-account` supporting verification via **Email + Password** OR **Email + 6-digit OTP** (for Google Sign-In / OTP users) without requiring the mobile app.
- **Contact Domain Fix**: Replaced placeholder `legal@aura.com` / `support@aura.com` with `legal@aurapictures.online` and `support@aurapictures.online`.

### D. User-Generated Content (UGC) Safety & Auth Hardening
- **In-App Report & Block (`mobile/lib/presentation/widgets/report_block_sheet.dart`, `backend/handlers/compliance.go`)**:
  - Added `POST /api/reports` and `POST /api/users/{id}/block` (+ `GET /api/admin/reports`, `PUT /api/admin/reports/{id}`).
  - Added **Report / Block Creator** actions on Video Detail, Shorts, and Comments; blocked creators' videos are filtered out of Home & Shorts feeds.
- **Google Sign-In (`mobile/lib/data/services/auth_service.dart`, `backend/handlers/auth_google.go`)**:
  - Passed `serverClientId` (`ApiConstants.googleWebClientId`) in `GoogleSignIn` so Android obtains a valid `idToken` matching the backend's `GOOGLE_CLIENT_ID`.
  - Disabled `mock-`/`demo-` Google login bypass in production unless `ALLOW_MOCK_AUTH=true`.
- **UI Honesty (`mobile/lib/presentation/widgets/upload_sheet.dart`)**:
  - Marked "Go Live" clearly as `(Coming Soon)` instead of showing a misleading readiness message.

---

## 2. Manual Credentials & Steps Required Before Play Store Upload

### Step 1: Create Upload Keystore & `mobile/android/key.properties`
Run inside `mobile/android`:
```powershell
keytool -genkey -v -keystore app/upload-keystore.jks -storetype JKS -keyalg RSA -keysize 2048 -validity 10000 -alias upload
```
Copy `mobile/android/key.properties.example` to `mobile/android/key.properties` and fill in your passwords.

### Step 2: Register Release SHA-1 & SHA-256 for Google Sign-In
1. Print your upload keystore fingerprints:
   ```powershell
   keytool -list -v -keystore mobile/android/app/upload-keystore.jks -alias upload
   ```
2. Add both the **Upload Key SHA-1/SHA-256** AND (after uploading first internal/closed test bundle) the **Play App Signing SHA-1/SHA-256** from Play Console -> *Setup -> App signing* into:
   - **Firebase Console** (`creator-monetization-platform`) -> Project Settings -> Android App (`com.armss.creator_monetization_app`) -> Add fingerprint, then re-download `mobile/android/app/google-services.json`.
   - **Google Cloud Console** -> APIs & Services -> Credentials -> Create/Update Android OAuth 2.0 Client ID for `com.armss.creator_monetization_app` with the SHA-1s.

### Step 3: Build Release App Bundle (`.aab`)
Google Play requires `.aab` (not `.apk`) for store uploads:
```powershell
cd mobile
flutter build appbundle --release
```
Output: `mobile/build/app/outputs/bundle/release/app-release.aab`

### Step 4: Deploy Updated Backend & Frontend
Deploy the updated `backend/` and `frontend/` to `entertainment.aurapictures.online` so `/privacy-policy`, `/terms`, `/delete-account`, `/api/user/account`, `/api/public/delete-account`, and `/api/reports` are live **before** submitting the app to Google Play review.

### Step 5: Rotate Production Secrets (Important!)
- Change `JWT_SECRET` in production `.env` from the example value to a strong random 64-char secret.
- Update the seeded admin password on `admin@armss.com` in production DB.
- Verify `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, and `firebase` `serviceAccountKey.json` are mounted properly.

### Step 6: Play Console Form Checklist
- **Privacy Policy URL:** `https://entertainment.aurapictures.online/privacy-policy`
- **Data Safety -> Delete Account URL:** `https://entertainment.aurapictures.online/delete-account`
- **App Access (Test Credentials):** A dedicated non-admin creator test account is seeded automatically in `backend/database/database.go` (`seedInitialData`):
  - **Email:** `reviewer@aurapictures.online` (overridable via `PLAYSTORE_TEST_EMAIL`)
  - **Password:** `AuraReview@2026` (overridable via `PLAYSTORE_TEST_PASSWORD`)
  - Enter these credentials in Play Console -> *App Content -> App Access* so Google reviewers can test Sign-In, Uploads, Comments, Report/Block, and Account Deletion.
- **Data Safety Collected Data:** Name, Email address, Phone number (optional), User IDs, Photos & Videos (creator uploads), Financial/KYC info (bank/PAN/Aadhaar for creator payouts only), App interactions, Device/FCM token. All encrypted in transit (HTTPS); users can request deletion in-app and via web URL.
- **Ads Declaration:** No (app does not contain third-party ad SDKs).
- **Financial Features:** Creator royalty payouts (not consumer loans/crypto/IAP digital goods purchases).
