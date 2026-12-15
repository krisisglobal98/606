# Perintah untuk Tim Data: sumber Laporan Rekap LMTO dan Rekap Per Blok LMTO (Pemeliharaan)

Tanggal: 16 Desember 2026. Rujukan: *BRD Laporan Pemeliharaan & Pemupukan* v0.2, lampiran hlm. 8–9 dan 20–21.

## Latar belakang

BRD meminta 17 laporan Pemeliharaan. DOD sudah punya 15 laporan; dua yang belum ada adalah **Laporan Rekap LMTO** dan
**Laporan Rekap Per Blok LMTO**. Kolom yang diminta:

| Rekap LMTO | Rekap Per Blok LMTO |
|---|---|
| Jobcode Detail, Uraian, Detil, Satuan, Qty, Rupiah, Rp/Ha, Rp/Kg | Blok, Jobcode Detail, Uraian, Detil, Satuan, Qty, Rupiah, Rp/Ha, Rp/Kg |

Dataset DOD hanya membaca tabel atau view yang sudah ada di DW. DOD tidak bisa mengubah tabel lebar menjadi baris per
komponen biaya, dan tidak menulis ke DW. Karena itu dibutuhkan satu view baru di DW: **`upkeep.tbl_101002_lmto`**.
Bentuknya sama dengan `data_fact.fact_biaya_panen` yang sudah dibuat untuk Panen.

## 1. Yang harus dibuat

Jalankan [sql/dw_upkeep_lmto/01_view_tbl_101002_lmto.sql](sql/dw_upkeep_lmto/01_view_tbl_101002_lmto.sql) di
database DW `DO_PIMS_REPORT` sebagai pemilik schema `upkeep`, lalu berikan `GRANT SELECT` ke akun DW yang dipakai DOD
(sama seperti tabel `upkeep` lainnya).

View ini **tidak menyalin data**. View menyusun ulang 13 tabel rincian yang sudah dibaca 15 laporan Pemeliharaan,
sehingga angka LMTO selalu sama dengan laporan lain dan ikut berubah begitu tabel itu diperbarui.

| Kolom | Isi |
|---|---|
| `tanggal`, `grup`, `region`, `gmk`, `perusahaan`, `business_unit`, `ray`, `afd`, `blok`, `ownership`, `tt`, `rut`, `kat`, `topografi` | sama persis dengan tabel sumber (kolom akses DOD wajib ada, lihat PERINTAH_TIM_DATA_TRAKSI.md bagian 1–2) |
| `luas_blok`, `total_tbs_kg` | sama dengan tabel sumber; DOD mengambilnya sekali per blok untuk Rp/Ha dan Rp/Kg |
| `jobcode`, `jobcode_name` | kode dan nama aktivitas |
| `jobcode_detail` | `jobcode` + `.` + nomor sheet BRD, mis. `1010002.5` (seperti `1022001.2` di Panen) |
| `uraian` | kelompok biaya: Supervisi, Tenaga Kerja, Premi, Kontrak, Bahan, Alat, Transport, Rental, Lain-lain |
| `detil` | item: nama bahan/alat/kendaraan/jenis premi; bila kelompok itu hanya satu baris, diisi nama kelompoknya (Supervisi, Kontrak, Rental) agar level Satuan di DOD bisa dibuka |
| `satuan` | HK, HA, LTR, KG, PCS, KM, HM, UNIT; kosong bila sumber tidak punya kuantitas |
| `qty`, `rupiah` | kuantitas dan nilai Rp |

Pemetaan per sheet:

| Sheet / tabel | `jobcode_detail` | `uraian` | `detil` | `satuan` · `qty` | `rupiah` |
|---|---|---|---|---|---|
| 101002.1 `tbl_101002_1` | .1 | Supervisi | Supervisi | HK · total_hk | total_rp |
| 101002.2 `tbl_101002_2` | .2 | Tenaga Kerja | TK Single / TK FC Suami / TK FC Gerdang | HK · *_hk | *_rp |
| 101002.304 | .304 | Premi | Premi Mandor Pemeliharaan | – | total_premi_mandor_pemel_rp |
| 101002.307 | .307 | Premi | 7 jenis premi (kehadiran, progresif, lainnya TK; kehadiran, bantuan BBM, lainnya mandor; lainnya) | – | kolom *_rp masing-masing |
| 101002.309 | .309 | Premi | Premi Supir/Operator DT, MB, BS, TR, TRB, CANYCOM; Premi Lainnya | – | kolom *_rp masing-masing |
| 101002.311 | .311 | Premi | LB-1, LB-2, Hari Minggu/Libur, Hari Raya | HA · tus + geng (LB), hari_*_ha | lb_1_rp, lb_2_rp, minggu_libur_rp, hari_raya_rp |
| 101002.314 | .314 | Premi | Premi Progresif | – | total_rp |
| 101002.4 | .4 | Kontrak | Kontrak | HA · hasil_ha | kontrak_rp |
| 101002.5 | .5 | Bahan | 6 bahan baku + Lainnya 1–6 (nama dari `lainnya_n_nama`) | LTR/KG · kolom bahan | kolom *_rp |
| 101002.6 | .6 | Alat | 10 alat + Lainnya 1–6 (nama dari `lainnya_n_nama`) | PCS | kolom *_rp |
| 101002.7 | .7 | Transport | DT, MB, BS (KM); TR, TRB, CANYCOM (HM) | KM/HM | *_rp |
| 101002.8 | .8 | Rental | Rental | UNIT · rental_unit | total_rental_rp |
| 101002.9 | .9 | Lain-lain | Lainnya 1–3 | – · lainnya_qty_n | lainnya_n_rp |

Aturan:
- **Sheet 101002.3 (Total Premi) tidak diambil.** Isinya persis jumlah .304 + .307 + .309 + .311 + .314 (2026:
  2.315.028.586,72 di kedua sisi). Kalau ikut diambil, premi terhitung dua kali.
- Baris yang `qty` dan `rupiah`-nya sama-sama 0 atau kosong tidak dimunculkan.
- Nama item ditulis seperti di BRD (mis. `Helm Proyek "MSA Original"`, `LB-1`, `Premi Supir/Operator DT`).

## 2. Pemeriksaan sebelum diserahkan

Jalankan [sql/dw_upkeep_lmto/02_verify.sql](sql/dw_upkeep_lmto/02_verify.sql). Hasil yang diharapkan:
- setiap kelompok `sama = true`;
- Total Premi = jumlah Premi LMTO;
- `tanpa_bu = 0`.

Tim DOD sudah menjalankan isi view secara baca-saja (16 Des 2026):

| Kelompok | Nov 2026, tabel sumber | Nov 2026, LMTO | Baris LMTO |
|---|---|---|---|
| Supervisi (.1) | 3.856.540.358,07 | 3.856.540.358,07 | 104.524 |
| Tenaga Kerja (.2) | 36.807.180.240,24 | 36.807.180.240,24 | 104.524 |
| Premi (.304–.314) | 1.653.190,00 | 1.653.190,00 | 40 |
| Kontrak (.4) | 3.678.622.967,31 | 3.678.622.967,31 | 3.173 |
| Bahan (.5) | 27.956.992.565,00 | 27.956.992.565,00 | 30.225 |
| Alat (.6) | 52.155.014,75 | 52.155.014,75 | 14.631 |
| Transport, Rental, Lain-lain | 0 | – | 0 |

Satu bulan seluruh BU terbaca dalam ±5 detik.

Setahun 2026 (86 BU, ±5,3 juta baris) juga sama sampai sen:

| Kelompok | Rupiah |
|---|---|
| Supervisi | 57.444.443.993,63 |
| Tenaga Kerja | 580.014.146.328,75 |
| Premi | 2.315.028.586,72 (= Total Premi .3) |
| Kontrak | 266.243.816.423,41 |
| Bahan | 3.218.058.723.710,00 |
| Alat | 8.759.179.484,05 |

## 3. Pertanyaan bisnis dan keputusannya

Pemilik sistem memutuskan Q1, Q5 dan Q7 pada 16 Des 2026: pilihan di kolom "Sementara" ditetapkan. Q2, Q3, Q4 dan Q6 dijawab oleh fakta sumber dari Tim ETL; pilihan sementara sudah sesuai dengan sumber.

| No | Pertanyaan | Keputusan / pilihan |
|---|---|---|
| Q1 | "Uraian = Deskripsi Jobcode" dan "Detil = Deskripsi Detail Jobcode": apakah Uraian = kelompok biaya (seperti Panen) atau nama aktivitas? | **Diputuskan:** Uraian = kelompok biaya; nama aktivitas tampil sebagai level "Nama Aktivitas" |
| Q2 | Satuan dan Qty untuk Premi | kosong (sumber hanya punya Rp), kecuali .311 (HA) |
| Q3 | Satuan Rental: Unit, KM, HM, atau KG? | UNIT (`rental_unit`) |
| Q4 | Satuan Lain-lain | kosong (sumber tidak punya satuan) |
| Q5 | Kontrak: Qty dalam HA saja, atau juga HK dan "hasil lainnya"? | **Diputuskan:** HA saja. Kontrak yang tidak dibayar per HA (±80% rupiah 2026) tampil dengan Qty kosong; Rp/Ha dan Rp/Kg tetap dari luas blok dan TBS |
| Q6 | Premi Progresif ada di .307 dan di .314. Kalau keduanya terisi, apakah nilainya sama (dihitung dua kali)? Saat ini .314 = 0 | keduanya diambil |
| Q7 | Aktivitas pemupukan (1008xxx, 1013xxx) ikut masuk tabel `upkeep`. Apakah boleh ikut di LMTO Pemeliharaan? | **Diputuskan:** ikut, sama dengan 15 laporan lain |

## 4. Yang dikerjakan DOD setelah view tersedia (tanpa perubahan kode)

1. Data → Set Data: dataset **"Pemeliharaan - Rekap LMTO"** dari `upkeep.tbl_101002_lmto`, dengan:
   - dimensi seperti dataset Pemeliharaan lain, ditambah Jobcode Detail, Uraian, Detil dan Satuan;
   - ukuran:
     - Qty = SUM `qty`;
     - Rupiah = SUM `rupiah`;
     - Luas Blok = `luas_blok` diambil sekali per blok;
     - Total Tbs = `total_tbs_kg` diambil sekali per blok;
     - Rp/Ha = Rupiah ÷ Luas Blok;
     - Rp/Kg = Rupiah ÷ Total Tbs.
2. Kategori Pemeliharaan → **Rekap LMTO** dan **Rekap Per Blok LMTO**.
3. Laporan **"Pemeliharaan - Rekap LMTO"**:
   - level: Group, Region, Gmk, Perusahaan, Bisnis Unit, Jobcode Detail, Nama Aktivitas, Uraian, Detil, Satuan;
   - kolom: Qty, Rupiah, Rp/Ha, Rp/Kg.
4. Laporan **"Pemeliharaan - Rekap Per Blok LMTO"**:
   - level: Group, Region, Gmk, Perusahaan, Bisnis Unit, Rayon, Afdeling, Blok, Jobcode Detail, Nama Aktivitas, Uraian, Detil, Satuan;
   - kolom sama dengan Rekap LMTO.
5. Uji layar dengan akun viewer:
   - total Rupiah = jumlah Biaya Total 13 laporan rincian (tanpa Total Premi);
   - afd01 hanya melihat Afdeling 01.

Catatan: Qty hanya bermakna di level Satuan. Di level di atasnya, Qty menjumlahkan satuan yang berbeda (mis. LTR + KG
di Bahan).
