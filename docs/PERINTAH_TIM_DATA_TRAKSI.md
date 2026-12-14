# Perintah untuk Tim Data Traksi: kolom akses data wajib di DOD

Tanggal: 19 November 2026. Berlaku untuk semua tabel/view di schema `traction` yang dipakai sebagai dataset DOD,
termasuk tabel/view baru untuk pengembangan laporan Traksi (H.I / S.D.H.I, anggaran, kalender kerja, matriks harian).

## Latar belakang

DOD membatasi data per pengguna sesuai akses organisasinya (9 level: Kepemilikan, Group, Wilayah, Region, GMK,
Perusahaan, Unit Operasional, Rayon, Divisi). Pembatasan itu **hanya** dibaca dari nama kolom baku di tabel sumber.
DOD tidak menyediakan pemetaan kolom lain dan tidak pernah memakai fallback. Tabel yang kolomnya tidak sesuai akan
ditolak, dan pengguna hanya melihat pesan bahwa field tidak lengkap.

Status saat ini (dicek 19 Nov 2026): ke-12 dataset Traksi sudah **OK** untuk kolom Unit Operasional (`business_unit`).
Kolom Rayon, Divisi, dan Kepemilikan belum ada kecuali `afdeling` di `fact_spb_angkut` dan `divisi` di
`fact_absensi_traksi`. Akibatnya, pengguna berlevel Rayon, Divisi, atau Kepemilikan tidak dapat melihat data Traksi.

## 1. Wajib di setiap tabel/view: Unit Operasional

| Aturan | Keterangan |
|---|---|
| Nama kolom | `business_unit` (atau `kodebisnisunit`); pakai **salah satu saja**, jangan keduanya |
| Isi | kode Unit Operasional PIMS persis seperti `ms_businessunit.code`, misalnya `SAM-1` |
| Dilarang | kode perusahaan, nama kebun, singkatan lain, nilai kosong/NULL |
| Berlaku untuk | **setiap** tabel/view yang dipakai DOD, termasuk tabel anggaran, kalender kerja (`dim_kalender_kerja`), dan view gabungan |

Catatan penting:
- Bila satu dataset menggabungkan beberapa tabel (misalnya aktual + anggaran), **setiap** tabel wajib punya
  `business_unit`. Satu tabel saja yang tidak punya membuat seluruh dataset ditolak.
- Baris dengan kode yang tidak ada di master PIMS disembunyikan dari pengguna berlevel, dan persentasenya tampil di DOD
  sebagai "Siap sebagian".
- Kolom bernama `kebun_id`, `unit_id`, `bisnisunit`, `kodebu`, atau `kode_bisnis_unit` **tidak diakui**. Ganti
  namanya menjadi `business_unit` (di tabel atau di view).

## 2. Diperlukan agar pengguna Rayon, Divisi, dan Kepemilikan dapat melihat data

Tambahkan kolom berikut pada tabel/view yang datanya memang melekat pada rayon, divisi/afdeling, atau kepemilikan.

| Level pengguna | Nama kolom yang diakui | Isi kolom |
|---|---|---|
| Divisi | `afdeling` atau `afd` | **kode** divisi sesuai master PIMS |
| Divisi | `divisi` | **nama** divisi sesuai master PIMS |
| Rayon | `ray` | **kode** rayon sesuai master PIMS |
| Rayon | `rayon` | **nama** rayon sesuai master PIMS |
| Kepemilikan | `statuskepemilikan`, `ownership`, atau `ownershipname` | `INTI`, `PLASMA`, atau `KKPA` |

Aturan:
- Pakai **satu** kolom per jenis (mis. hanya `afdeling`, bukan `afdeling` dan `divisi` sekaligus). Dua kolom
  sejenis dianggap ambigu, sehingga pengguna level itu tidak mendapat data.
- Bila data memang tidak melekat pada divisi/rayon (mis. biaya bengkel tingkat BU), **jangan diisi asal**.
  Laporkan ke pemilik DOD tabel mana yang tidak punya divisi/rayon. Pengguna level itu tetap mendapat pesan
  "field tidak lengkap" untuk tabel tersebut, dan ini disengaja.
- Nilai kosong (NULL) diperbolehkan untuk baris yang memang tidak punya divisi/rayon. Baris itu tidak tampil untuk
  pengguna berlevel Divisi/Rayon, tetapi tetap tampil untuk pengguna Unit Operasional ke atas.

## 3. Disarankan: kolom konsistensi organisasi

Bila ada, kolom berikut diperiksa DOD dan baris yang tidak cocok dengan master untuk BU baris itu disembunyikan.
Isi hanya bila nilainya pasti benar.

| Nama kolom | Isi |
|---|---|
| `groupcode` / `group_code` | kode Group PIMS |
| `regioncode` / `region_code` | kode Region PIMS |
| `company` | alias perusahaan PIMS |
| `companycodeora` | kode Oracle perusahaan |

## 4. Kolom tanggal

Setiap tabel/view wajib punya **satu** kolom tanggal transaksi bertipe `date` (atau `timestamp`), terisi untuk setiap
baris. Kolom ini dipakai untuk H.I (tanggal laporan) dan S.D.H.I (awal bulan s/d tanggal laporan). Tabel snapshot
harian (status unit per hari) wajib punya satu baris per unit per tanggal, termasuk hari dengan nilai 0, agar nilai
pada tanggal laporan dapat dibaca dengan benar.

## 5. Setelah tabel/view diubah

1. Beri tahu admin DOD nama tabel/view dan kolom yang ditambah/diubah.
2. Admin membuka dataset di DOD (Data → Set Data), memuat ulang kolom, memetakan kolom baru, lalu menekan
   **Validasi akses data**. Hasil harus **Siap** (atau "Siap sebagian" dengan persentase baris tanpa kode PIMS yang
   bisa dijelaskan).
3. Jangan mengubah nama atau isi kolom `business_unit` pada tabel yang sudah dipakai laporan tanpa koordinasi: setiap
   perubahan dataset membuat validasi akses harus diulang dan data tidak tampil sampai validasi selesai.

## Ringkasan

| Wajib | Disarankan |
|---|---|
| `business_unit` berisi kode PIMS di setiap tabel/view, termasuk anggaran dan kalender kerja | `afdeling`/`divisi`, `ray`/`rayon`, `statuskepemilikan` pada tabel yang datanya melekat ke level itu |
| satu kolom tanggal transaksi | `groupcode`, `regioncode`, `company` bila nilainya pasti benar |
| satu baris per unit per tanggal pada tabel snapshot harian | |
