# Masuk ke DOD dari DOPIMS (SSO)

User yang sudah login di DOPIMS membuka DOD dari tile **DOD** di halaman pilih modul DOPIMS, tanpa login ulang.

**Pembagian kerja:**
- **Tim DOPIMS:** tile menu, panggilan dari server ke server, redirect browser, dan endpoint `ValidateSession`.
- **DOD (dokumen ini):** penerbit tiket, penukaran tiket, pembuatan akun otomatis, dan sinkron akses data.

**Keputusan pemilik (10 Des 2026):** tidak ada pemetaan user manual. User DOPIMS mendapat akun DOD secara otomatis saat pertama kali masuk, dan **akses datanya mengikuti DOPIMS** (group, region, perusahaan, unit, rayon, divisi/afdeling), diperbarui setiap kali masuk dari DOPIMS. Ini menggantikan keputusan 10 Nov 2026 ("user PIMS bukan sumber user DOD") untuk akun yang masuk dari DOPIMS.

**Tetap diatur oleh DOD:** peran aplikasi (menu), status aktif akun, dan aturan satu akun satu perangkat.

## Alur

```
Browser ── klik tile DOD ──▶ DOPIMS Web (Home/SetModule?module=dod)
DOPIMS Web ── POST /api/sso/pims/ticket ─────────────────────────────▶ DOD API
              X-DOD-Client-Id / X-DOD-Client-Secret
              Authorization: Bearer <token DOPIMS user>
              { company_id, businessunit_id, return_url }
DOD API ── GET ValidateSession (Bearer yang sama) ─▶ DOPIMS Pengaturan
          ◀── { userid, username, fullname, is_active, expires_at, access: [baris ms_user_detail], … } atau 401
DOD API (satu transaksi): cari dor_user dengan identity_issuer = 'dopims' AND external_subject = userid,
          buat bila belum ada; ganti akses datanya dari `access`; terbitkan tiket
          ◀── { redirect_url: "<DOD>/sso/pims?ticket=…", expires_in }   (atau { code, message })
DOPIMS Web ── 302 redirect_url ─▶ Browser ─▶ DOD /sso/pims
Browser: tiket dihapus dari address bar ── POST /api/auth/sso/pims/redeem { ticket } ─▶ DOD API
DOD API: tiket dipakai, sesi DOD biasa dibuat (aturan satu perangkat berlaku) ─▶ Beranda / halaman awal
```

- **DOD tidak pernah memegang kunci tanda tangan JWT DOPIMS.** Token DOPIMS hanya diteruskan sekali ke `ValidateSession` lalu dibuang.
- Token DOPIMS, tiket, dan client secret **tidak pernah dicatat di log**.
- **Tiket:** 32 byte acak. Di database hanya disimpan hash SHA-256-nya (`dor_sso_ticket`, migrasi 026). Tiket hanya bisa dipakai sekali dan berlaku `DOD_SSO_PIMS_TICKET_SECONDS` (bawaan 120 detik).
- **Umur sesi (keputusan owner 10 Des):** sesi DOD yang dibuka dari DOPIMS berakhir paling lambat bersama sesi DOPIMS-nya.
  - `expires_at` dari `ValidateSession` (klaim `exp` JWT DOPIMS, ISO 8601 UTC, mis. `2026-12-10T10:00:00Z`) disimpan bersama tiket (`dor_sso_ticket.session_expires_at`, migrasi 027).
  - Umur sesi = min(sekarang + `DOD_SESSION_HOURS`, `expires_at`). Dengan begitu perubahan cakupan di DOPIMS berlaku paling lambat saat sesi DOPIMS berakhir.
  - Sesi DOPIMS yang tinggal kurang dari 1 menit ditolak dengan `PIMS_TOKEN_INVALID`, baik saat tiket diterbitkan maupun saat tiket ditebus.
  - `expires_at` yang tidak dikirim atau tidak terbaca: dipakai `DOD_SESSION_HOURS`, dan peringatan dicatat di log server.
- **Aturan satu perangkat:** kalau perangkat sedang dipakai akun lain (`DEVICE_IN_USE`), atau akun ini sedang terbuka di perangkat lain (`ACCOUNT_IN_USE`), tiket **belum** terpakai. User masih bisa memilih *Keluarkan akun tersebut dan masuk* selama tiket berlaku.
- **Jalan keluar:** setiap penolakan di `/sso/pims` menampilkan penyebabnya, tombol **Kembali ke DOPIMS** (bila DOPIMS mengirim `return_url` dari origin yang diizinkan), dan **Masuk dengan akun DOD**. Sesi yang dibuka dari DOPIMS juga punya menu **Kembali ke DOPIMS** di menu user.
- **Audit:** `user.provision` saat akun dibuat, `access.assignments.sync` (sebelum/sesudah, baris yang ditolak) setiap sinkron, `auth.sso_ticket` saat tiket diterbitkan, dan `auth.login` dengan `detail.via = "dopims"` saat sesi dibuka.

## Konfigurasi `.env`

| Variabel | Bawaan | Arti |
|---|---|---|
| `DOD_SSO_PIMS_ENABLED` | `false` | `true` untuk mengaktifkan. Kalau `false`, endpoint tiket menjawab `503 SSO_DISABLED` |
| `DOD_SSO_PIMS_CLIENT_ID` | kosong | Id client DOPIMS, harus sama dengan `AppSettings:DodSsoClientId` di DOPIMS |
| `DOD_SSO_PIMS_CLIENT_SECRET` | kosong | Rahasia bersama, **minimal 32 karakter acak**. Sama dengan `AppSettings:DodSsoClientSecret` di DOPIMS. Kirim ke tim DOPIMS lewat jalur aman |
| `DOD_SSO_PIMS_VALIDATE_URL` | kosong | URL lengkap `ValidateSession` DOPIMS, mis. `http://<gateway>/pengaturan/authenticate/ValidateSession` |
| `DOD_SSO_PIMS_PUBLIC_URL` | kosong | Alamat DOD seperti yang dibuka browser, tanpa path, mis. `http://10.110.1.2:8100` |
| `DOD_SSO_PIMS_RETURN_ORIGINS` | kosong | Origin DOPIMS Web yang boleh dikirim sebagai `return_url` (dipisah koma), mis. `http://10.110.1.2:8140` |
| `DOD_SSO_PIMS_TICKET_SECONDS` | `120` | Masa berlaku tiket (15–600) |
| `DOD_SSO_PIMS_TIMEOUT_MS` | `5000` | Batas waktu panggilan ke `ValidateSession` |
| `DOD_SSO_PIMS_DEFAULT_ROLE` | `viewer` | Peran akun yang dibuat otomatis: `viewer`, `analyst` atau `publisher` (bukan `admin`). Admin DOD bisa mengubah peran per akun sesudahnya |

API menolak start bila `ENABLED=true` tetapi isian lain tidak lengkap atau tidak valid. Membuat secret, misalnya: `node -e "console.log(require('crypto').randomBytes(32).toString('base64url'))"`. Setelah `.env` diubah, restart DOD API.

## Akun otomatis

- **Saat pertama masuk dari DOPIMS:** akun DOD dibuat dengan username DOPIMS, nama `fullname`, peran `DOD_SSO_PIMS_DEFAULT_ROLE`, identity issuer `dopims`, dan external subject = `userid` DOPIMS.
- **Username tidak pernah diubah (keputusan owner 10 Des):** username DOD = username DOPIMS persis, tanpa akhiran. Kalau username itu sudah dipakai akun DOD lain (huruf besar/kecil tidak dibedakan), masuk ditolak dengan `PIMS_USERNAME_TAKEN`; akun lokal tidak pernah diambil alih berdasarkan nama. Admin DOD menyelesaikannya: nonaktifkan dan ganti nama akun lokal yang bentrok, lalu user masuk lagi dari DOPIMS. Username DOPIMS yang tidak memenuhi aturan DOD (3–64 karakter: huruf, angka, `.`, `_`, `@`, `-`) ditolak dengan `PIMS_USERNAME_INVALID`.
- **Password:** acak dan tidak pernah ditampilkan. Akun ini hanya bisa masuk lewat DOPIMS.
- **Masuk berikutnya:** nama diperbarui dari DOPIMS. Peran yang diubah admin DOD tetap.
- **Akun dinonaktifkan admin DOD:** ditolak dengan `DOD_ACCOUNT_INACTIVE`, dan aksesnya tidak disinkron.
- **Masuk bersamaan:** dua kali masuk pertama pada saat yang sama hanya membuat satu akun.

## Akses data ikut DOPIMS

`ValidateSession` wajib mengirim `access`, yaitu daftar baris `ms_user_detail` user itu:

```json
"access": [
  { "groupcode": "…", "regioncode": "ALL", "company": "…", "businessunit": "…", "rayon": null, "division_code": "…", "is_gmk": false, "gmkcode": null }
]
```

Kalau `access` tidak dikirim, atau bentuk barisnya tidak dikenali, tiket ditolak dengan `PIMS_UNAVAILABLE`. Daftar kosong berarti akun bisa masuk tetapi tidak melihat data laporan.

Setiap baris menjadi satu assignment DOD pada **level terdalam** yang diisi (`server/src/dataAccess/pimsScope.ts`). Beberapa baris digabungkan (union), sama seperti assignment biasa:

| Baris DOPIMS berisi (terdalam) | Assignment DOD |
|---|---|
| `division_code` + `businessunit` | Divisi (BU, divisi) |
| `rayon` + `businessunit` | Rayon (BU, rayon) |
| `businessunit` | Unit Operasional |
| `company` | Perusahaan |
| `is_gmk` + `gmkcode` | GMK, atau Unit Operasional GMK itu bila GMK tidak ada di `DOD_ORG_GMK_HEADER_IDS` |
| `regioncode` | Region bila `DOD_ORG_REGION_SOURCE=ms_region`; selain itu perusahaan-perusahaan region itu |
| `groupcode` | Group |
| `groupcode = "ALL"` tanpa isian lebih dalam | Semua group aktif |

**Fail-closed.** Baris berikut tidak memberi akses apa pun, dan tercatat di audit serta log server:
- id tidak ada atau tidak aktif di master PIMS;
- level yang saling bertentangan, misalnya BU di luar perusahaannya, atau perusahaan di luar group/region-nya (DOPIMS juga mengiriskan level-level ini);
- rayon/divisi tanpa BU;
- isian yang bukan id PIMS.

**Sinkron.** Akses diganti seluruhnya setiap kali user masuk dari DOPIMS, dalam satu transaksi bersama tiket. Perubahan di DOPIMS berlaku di DOD pada kali masuk berikutnya. Akses akun DOPIMS tidak bisa diubah di DOD (`409 ACCESS_FROM_DOPIMS`), dan halaman pengguna menampilkannya hanya-baca. Master organisasi harus terjangkau saat masuk; kalau tidak, masuk ditolak `503` (tidak pernah memberi cakupan yang lebih lebar atau basi).

**`idso`:** DOPIMS sendiri yang menguraikan `idso` (struktur SO). Untuk user `idso`, `access` berisi satu baris per BU (company + businessunit) yang sama dengan `companySO` di GetProfile DOPIMS. Untuk user lain, `access` berisi baris `ms_user_detail` mentah, tanpa baris yang semua isiannya null. DOD tidak pernah memakai company/businessunit dari header.

## Kode penolakan

| Endpoint | HTTP | Kode | Arti |
|---|---|---|---|
| ticket | 503 | `SSO_DISABLED` | Fitur belum diaktifkan |
| ticket | 401 | `CLIENT_UNAUTHORIZED` | Client id/secret DOPIMS tidak cocok |
| ticket | 401 | `PIMS_TOKEN_INVALID` | Token DOPIMS tidak ada, kedaluwarsa, sudah logout atau di-kick (ValidateSession 401/403), atau `expires_at` tinggal kurang dari 1 menit |
| ticket | 403 | `PIMS_ACCOUNT_INACTIVE` | `is_active` DOPIMS bukan `true` |
| ticket | 403 | `DOD_ACCOUNT_INACTIVE` | Akun DOD dinonaktifkan admin DOD |
| ticket | 409 | `PIMS_USERNAME_TAKEN` | Username DOPIMS sudah dipakai akun DOD lain (username tidak pernah diubah) |
| ticket | 409 | `PIMS_USERNAME_INVALID` | Username DOPIMS tidak memenuhi aturan username DOD |
| ticket | 503 | `ORG_MASTER_UNAVAILABLE` | Master organisasi PIMS tidak terjangkau, akses tidak bisa disinkron |
| ticket | 502 | `PIMS_UNAVAILABLE` | ValidateSession tidak terjangkau, lambat, atau jawabannya tidak dikenali, termasuk tanpa `access` (rinciannya hanya di log server) |
| redeem | 400 | `SSO_TICKET_INVALID` | Tiket kedaluwarsa, sudah dipakai, atau tidak dikenal |
| redeem | 401 | `PIMS_TOKEN_INVALID` | Sesi DOPIMS tinggal kurang dari 1 menit saat tiket ditebus |
| redeem | 403 | `DOD_ACCOUNT_INACTIVE` | Akun dinonaktifkan setelah tiket terbit |
| redeem | 409 | `DEVICE_IN_USE` / `ACCOUNT_IN_USE` | Aturan satu perangkat; tiket masih bisa dipakai dengan `takeOver` |
| redeem | 429 | `TOO_MANY_ATTEMPTS` | Throttle login per alamat (tiket gagal dihitung seperti login gagal) |

Endpoint tiket menjawab `{ code, message }` (format yang disepakati dengan tim DOPIMS). Endpoint redeem memakai format error DOD biasa `{ error: { code, message, details: { returnUrl } } }`.

## Pengujian

- `server/test/pimsSso.test.ts`: konfigurasi, cek client, jawaban ValidateSession (fetch tiruan), format jawaban, dan memastikan log bersih dari token, tiket, dan secret.
- `server/test/pimsScope.test.ts`: pemetaan baris DOPIMS ke assignment, termasuk baris yang ditolak.
- `server/test/sso.integration.test.ts`: alur lengkap di database PostgreSQL sementara (`DOD_TEST_PG_HOST`). Mencakup akun otomatis, sinkron akses setiap masuk, username bentrok, akses hanya-baca, masuk bersamaan, tiket sekali pakai dan kedaluwarsa, umur sesi mengikuti `expires_at` DOPIMS, akun nonaktif, penolakan perangkat lalu `takeOver`, dan pembersihan tiket.
- Uji bersama dengan DOPIMS dijalankan di DOD port 8100 (keputusan pemilik 10 Des 2026).
