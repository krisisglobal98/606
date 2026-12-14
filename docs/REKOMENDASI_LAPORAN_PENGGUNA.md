# Rekomendasi Laporan Berdasarkan Laporan yang Dipakai Pengguna

Sumber: 79 file contoh di `docs/data_contoh_laporan/` (unduhan sistem lama, SAM-1 / A06-21, periode November 2026, diunduh 14 Des 2026).
Isinya: 76 Excel, 2 PDF (Daftar Upah, Alokasi TK) dan 1 XLS (Monitoring PPh per NIK).
Dokumen ini tidak memuat nama atau NIK karyawan.

## 1. Ringkasan

- 79 file itu pada dasarnya hanya **sekitar 30 kebutuhan laporan**. Banyak file adalah data yang sama dalam bentuk lain: daftar transaksi, matriks per tanggal (1–31), atau potongan satu filter saja.
- **28 file kosong** untuk SAM-1 November (hanya baris judul). Kosong di satu BU dan satu bulan belum tentu tidak dipakai. Namun file kosong adalah kandidat pertama untuk ditanyakan ke pengguna.
- **Duplikat murni** (kolom identik):
  - `Penyusutan`, `PenyusutanAfdeling` dan `PenyusutanAll`;
  - `JumlahAlatKerjaPerKaryawan` dan `PenerimaanAlatdanAPD` (50 kolom identik);
  - `TargetPemeriksaanMutuAncak` dan `TargetVerifikasiMutuAncak` (24 kolom identik);
  - `MonitoringSensus` dan `MonitoringMarihat` (kolom sama, urutan beda).
- **Tiga laporan wajib dipertahankan dengan desain yang sama:**
  - **Daftar Upah**: data sudah ada di DOD, tampilannya belum sama;
  - **Monitoring PPh 21 per NIK**: data sudah ada di DOD, tampilan per karyawan belum sama;
  - **Alokasi Tenaga Kerja**: belum ada di DOD.

## 2. Laporan yang wajib sama desainnya

### 2.1 Daftar Upah Karyawan (`CrystalReportViewer1.pdf`, 21 halaman)

Bentuk aslinya:
- **Kepala laporan:** Periode, PT dan Kebun, filter (Afdeling, Status, Hari Kerja, Posted, Koperasi Kebun, Status FP).
- **Kelompok kolom (header bertingkat):**
  - Hari Kerja: TD, HK, S, H1, H2, P2, C, P1 dan sebagainya;
  - Perhitungan Upah: gaji pokok, rapel, beras, Jamsostek, premi-premi, kontanan, gaji harian/proporsional, tunjangan fungsional, pergantian sisa cuti;
  - Lembur: jam dan rupiah;
  - BPJS, Gaji Bruto;
  - Potongan: PPh 21, Jamsostek, absen, beras, alat kerja, perusahaan, material, serikat pekerja, koperasi wajib/sukarela, kandir, BPJS pensiun, lain-lain, total;
  - Take Home Pay;
  - Absensi Terakhir: tanggal, status;
  - THP Minus (informasi).
- **Pengelompokan baris:**
  - per **Status** (KHT, PBT, …), lalu per **Afdeling**;
  - baris **Total Afdeling** di setiap pergantian afdeling;
  - baris **Grand Total** per status.
- Format cetak lanskap, dengan nomor halaman.

Di DOD: **Daftar Upah Lengkap** (`daftarupah`, 58 kolom) sudah memuat datanya dan sudah divalidasi DOPIMS. Tampilannya masih tabel datar.

**Usulan:**
- Tambahkan format cetak/Excel khusus: header bertingkat, subtotal per afdeling dan grand total per status, urutan kolom persis seperti PDF.
- Bandingkan kolom satu per satu dengan PDF. Kolom yang belum ada di DOD, misalnya *THP Minus* dan *Absensi Terakhir*, diminta definisinya ke DOPIMS.

### 2.2 Report Monitoring PPh per NIK (`RptMonitoringHarian_….xls`)

Bentuk aslinya, satu blok per karyawan:
- **Kepala:** NIK, nama, tanggal masuk/keluar, NPWP, status PTKP.
- **Baris:**
  - (A) Income Regular p.m: gaji pokok, tunjangan, premi, honor, premi asuransi/BPJS, natura;
  - (B) Income Regular × bulan bekerja;
  - (C) Income Irregular: THR, bonus;
  - (D) Total;
  - (E) Deduction: biaya jabatan regular/irregular, JHT+JP;
  - (F) Netto;
  - (G) PTKP;
  - (H) PKP;
  - (I) Pajak.
- **Kolom:** Januari–Desember dan Full Year.

Di DOD: **Monitoring PPh 21 per NIK** (`monitoringpph`) sudah divalidasi DOPIMS.

**Usulan:**
- Tambahkan tampilan "kartu per karyawan" dengan urutan baris A–I persis seperti file ini, untuk layar dan cetak/Excel.
- Pastikan setiap baris A–I ada padanannya di DOD.

### 2.3 Laporan Alokasi Tenaga Kerja (`AlokasiTK_….pdf`)

Bentuk aslinya: satu halaman, baris × tanggal 1–31, dalam lima bagian:
1. **Absensi:** CT, HB, HD, HD Non HK, MG, MK, P1, P2, SK, H1/H2, TD KHL, TD Non KHL, total.
2. **Supervisi panen:** Mandor I, Mandor Panen, Kerani Produksi.
3. **Alokasi tenaga kerja:** aktivitas blok, aktivitas non-blok, mandor perawatan/pengawas SPKL.
4. **Jumlah TK aktif:** PBT, KHT, KHL.
5. **Varian (pemeriksaan):**
   - mandah tanpa target;
   - target beda dengan setup;
   - masuk tanpa absen;
   - non-blok tanpa kegiatan;
   - dialokasikan di PT tujuan;
   - absensi vs jumlah TK;
   - HD vs alokasi;
   - **% teralokasi**.

Di DOD: **belum ada.**

**Usulan:**
- Buat laporan baru dengan tata letak yang sama.
- Rincian per orang dari tiga file `KontrolAlokasiUpah`, `KontrolAlokasiVh` dan `KontrolAlokasiWs` dijadikan *drill-down* bagian Varian, bukan laporan terpisah.
- Definisi tiap baris Varian diminta ke DOPIMS.

## 3. Kelompok redundan → usulan satu laporan

| # | File sistem lama | Masalah | Usulan | Padanan di DOD |
|---|---|---|---|---|
| 1 | `Penyusutan`, `PenyusutanAfdeling`, `PenyusutanAll`, `DetailPenyusutan`, `SPBDetailPKS` | Tiga file kolomnya identik; dua lainnya hanya rincian | 1 laporan **Penyusutan Kebun vs PKS** dengan tingkat Semua / Afdeling / Blok / SPB | Sebagian: Penerimaan Buah di Pabrik |
| 2 | `JumlahAlatKerjaPerKaryawan`, `PenerimaanAlatdanAPD` | Identik (50 kolom) | 1 laporan | Sudah ada: Kepatuhan Alat Kerja & APD, Inspeksi APD |
| 3 | `TargetPemeriksaanMutuAncak`, `TargetVerifikasiMutuAncak`, `TargetCompliance` | Dua file identik, beda jenis saja | 1 laporan dengan filter jenis (periksa/verifikasi) + ringkasan capaian target | Sebagian: Inspeksi Panen, ED Sampling |
| 4 | `MutuAncakGawangan`, `…Piringan`, `…Pupuk`, `…TunasPokok` | Kepala sama, kolom cacat beda per jenis | 1 laporan dengan filter jenis | Sudah ada: Inspeksi Perawatan, Inspeksi Tunas Progresif |
| 5 | `MonitoringSensus`, `MonitoringMarihat`, `MonitoringSensusBJR`, `…JjgPkk`, `…TonHa` | Dua file sama; tiga lainnya potongan kolom | 1 laporan **Sensus Produksi** dengan pilihan ukuran (BJR, Jjg/Pkk, Ton/Ha, Ton TBS) | Belum ada |
| 6 | `PremiKehadiranPMPHarian`, `…Bulanan`, `…BulananDetail` | Satu premi, tiga tingkat | 1 laporan dengan tingkat Harian / Bulanan | Belum ada |
| 7 | `MonitoringAttendance`, `Monitoring_AttendanceDetail`, `Mangkir` | Data sama: daftar, matriks 1–31, filter MK | Tetap di laporan DOD yang ada, tambah tampilan matriks 1–31 | Sudah ada: Kehadiran Harian & Rekap HK, Rekap HK per Pekerja, Mangkir |
| 8 | `MonitoringWorkshopAct`, `WSPerNIK`, `WSPerTarget` | Satu data: daftar + 2 pivot | 1 laporan dengan pilihan pivot per NIK / per target | Sebagian: Work Order Workshop |
| 9 | `MonitoringVehicleAct`, `Vehicle` | Daftar + pivot | 1 laporan dengan pivot per kendaraan × tanggal | Sebagian: Utilisasi Kendaraan, Ritase & Ton-Km |
| 10 | `MonitoringBlockDailyAct`, `MonitoringActNonBlok` | Dua jenis aktivitas, struktur mirip | 1 laporan **Aktivitas Harian** dengan filter Blok / Non-blok (bersama #8 dan #9 bila diinginkan) | Sebagian: LHP per Blok, Pemeliharaan per Blok |
| 11 | `MonitoringTenagaKerja`, `MonitoringSisipan`, `FisikPerAfd` | HK dan fisik per blok/pekerjaan; Sisipan = filter satu job | 1 laporan **HK & Fisik per Blok** dengan filter pekerjaan dan tampilan s.d. bulan ini | Sebagian: Pemeliharaan per Blok, RKH vs Realisasi |
| 12 | `CompareJanjang`, `JjgPnnVSJjgKrm`, `MonitoringRestan` | Satu perbandingan: panen vs kirim per blok/tanggal | Pakai laporan DOD; tambah tampilan matriks 1–31 bila perlu | Sudah ada: Rekonsiliasi Panen → SPB → Timbang, Restan TBS |
| 13 | `MonitoringSPBHeader`, `MonitoringSPBDetail`, `SPBHeaderVSDetail` | Kepala, rincian dan selisihnya | Pakai laporan DOD | Sudah ada: Pengangkutan SPB, Rekonsiliasi Panen |
| 14 | `MonitoringEmployee`, `JumlahTK`, `JumlahTenagaKerja`, `EmployeeFamily`, `Balita` | Satu data karyawan + keluarga dalam lima potongan | 1 laporan **Data Karyawan & Keluarga** dengan filter status/afdeling dan opsi rincian keluarga (filter usia anak < 5 tahun menggantikan Balita) | Belum ada sebagai daftar; Headcount & Turnover hanya angka |
| 15 | `MonitoringLembur`, `MonitoringLemburAktual` | Lembur konversi vs jam aktual, matriks 1–31 | 1 laporan, dua ukuran | Sebagian: Surat Perintah Lembur |
| 16 | `MonitoringPremiPanen`, `MonitoringKgSumberPanen` | Premi per hari vs rincian perhitungannya | 1 laporan dengan rincian | Sudah ada: Rincian Premi Panen |
| 17 | `MonitoringPremiSupir`, `MonitoringPremiTukangMuat`, `PremiMandoran`, `MonitoringPremiNonPanen`, `PremiManual` | Lima file premi non-panen, struktur mirip | 1 laporan **Premi Non-Panen** dengan filter jenis | Sebagian: Premi Traksi, Rekap Biaya Upah |
| 18 | `MonitoringSPKL`, `MonitoringContractDetail`, `MonitoringDataWIP`, `SelisihBASTP` | Kontrak: rincian, realisasi harian, WIP, selisih BASTP | Pakai laporan DOD; tambah pemeriksaan selisih BASTP vs jurnal | Sudah ada: Realisasi SPK, LP3, WIP |
| 19 | `MonitoringJanjangKosongHarian`, `MonitoringJanjangKosongPerTiket` | Aplikasi janjang kosong per hari vs per tiket | 1 laporan dengan dua tampilan | Belum ada |

## 4. Laporan lain (bukan duplikat)

| File | Isi | Padanan di DOD |
|---|---|---|
| `Empallded` | Baris tunjangan/potongan per karyawan per hari (sumber Daftar Upah) | Sudah ada sebagai dasar Daftar Upah Lengkap |
| `KetentuanBeras(Non Fisik)` | Hak beras pekerja/pasangan/tanggungan, kg dan Rp, kolom tanda terima | Sudah ada: Natura Beras (cek kolom tanda terima) |
| `MonitoringBjr` | BJR per blok per bulan | Sudah ada: BJR Bulanan |
| `BalanceMPP` | MPP budget vs aktual per jabatan | Sudah ada: MPP Budget vs Aktual |
| `MonitoringBibitan` (kosong) | Stok bibit per batch | Sudah ada: Stok Bibit per Batch |
| `MonitoringBuahMentahMPN` | Denda buah mentah per pemanen | Sebagian: Sortasi Buah, Mutu Buah di TPH |
| `MonitoringBBMBelang` | Nilai per karyawan per tanggal (Sibelang) | Belum ada; definisi diminta ke DOPIMS |
| `Blok` | Data master blok (luas, pokok, status, tahun tanam) | Belum ada sebagai daftar; sebagian di Perubahan Populasi Blok |
| `HistorySerikatPekerja` | Riwayat iuran serikat pekerja | Belum ada; prioritas rendah |
| `PotonganLainLain` (kosong) | Potongan lain-lain | Masuk kolom Daftar Upah |
| `Monitoring_KGPIMS`, `SPKLPanen` (kosong) | Kg panen sendiri vs kontrak, BJR kontrak | Belum ada; tanyakan dulu apakah dipakai |

## 5. File kosong (28) — konfirmasi sebelum dipensiunkan

`DetailPenyusutan`, `JumlahAlatKerjaPerKaryawan`, `KontrolAlokasiUpah`, `KontrolAlokasiVh`, `MonitoringBibitan`, `MonitoringMarihat`, `MonitoringSensus` (+ BJR, JjgPkk, TonHa), `Monitoring_KGPIMS`, `MutuAncak` (Gawangan, Piringan, Pupuk, TunasPokok), `PenerimaanAlatdanAPD`, `Penyusutan` (+ Afdeling, All), `PotonganLainLain`, `PremiKehadiranPMP` (Bulanan, BulananDetail, Harian), `SPBDetailPKS`, `SPKLPanen`, `TargetCompliance`, `TargetPemeriksaanMutuAncak`, `TargetVerifikasiMutuAncak`.

Sebagian besar sudah tercakup oleh laporan DOD yang terisi. Sebelum dipensiunkan, tanyakan ke pengguna apakah laporan ini dipakai di BU lain.

## 6. Usulan urutan kerja

1. **Tiga laporan wajib sama desain:**
   - Alokasi TK: laporan baru;
   - Daftar Upah: format cetak/Excel bertingkat dengan subtotal;
   - Monitoring PPh per NIK: kartu per karyawan.

   Definisi kolom yang belum ada diminta ke DOPIMS, lalu divalidasi dengan file contoh ini.
2. **Kebutuhan yang belum ada di DOD:**
   - Data Karyawan & Keluarga (#14);
   - Sensus Produksi (#5);
   - Premi Non-Panen (#17);
   - Premi Kehadiran PMP (#6);
   - Janjang Kosong (#19);
   - Penyusutan Kebun vs PKS (#1);
   - Data master blok.
3. **Tampilan matriks tanggal 1–31** sebagai pilihan umum di laporan DOD yang sudah ada: kehadiran, lembur, kendaraan, workshop, panen vs kirim. Banyak file lama hanya berbeda di bentuk ini.
4. Laporan lain yang sudah tercakup DOD: cukup dicek kolomnya terhadap file contoh, tidak dibuat ulang.

Hasil akhirnya kira-kira **30 laporan DOD menggantikan 79 file**, ditambah 3 laporan berdesain khusus.

## 7. Catatan data pribadi

- `MonitoringEmployee`, `EmployeeFamily`, `JumlahTenagaKerja` dan `Balita` memuat nomor KTP, NPWP, rekening bank, nomor KK, serta data anak.
- Di DOD, nomor identitas saat ini hanya dibaca oleh laporan pajak. KTP di luar pajak juga belum diberi akses oleh DOPIMS.
- Laporan **Data Karyawan & Keluarga** (#14) perlu keputusan pemilik: apakah kolom KTP, KK dan rekening ikut ditampilkan, dan untuk siapa.
- Folder contoh ini berisi data pribadi asli. Saat ini folder hanya dikecualikan dari git di salinan lokal. Sebaiknya dipindahkan ke luar folder repo.
