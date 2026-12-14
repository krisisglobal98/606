// dod-gate: reads DOPIMS transaction databases for DOD reports, read-only (docs/DOD_GATE.md).
//
//	dod-gate.exe [serve] [-env file]   run the HTTP API (Windows service DODMIN-GATE)
//	dod-gate.exe check [-env file] [-bu SAM-1]
//	                                   connection, routing, columns and indexes; prints targets, never credentials
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/config"
	"dod/gate/internal/db"
	"dod/gate/internal/report"
	"dod/gate/internal/route"
	"dod/gate/internal/schema"
	"dod/gate/internal/server"
)

func reports(cfg *config.Config) *report.Registry {
	reg := report.NewRegistry(report.PanenHarian{}, report.Pusingan{Days: cfg.PusinganDays, DaysBU: cfg.PusinganDaysBU}, report.Kelengkapan{}, report.LHP{}, report.Pemanen{}, report.SPB{}, report.Restan{}, report.Terima{SelisihPct: cfg.TerimaSelisihPct}, report.Rekon{SelisihPct: cfg.TerimaSelisihPct}, report.Taksasi{MinPct: cfg.TaksasiMinPct, MaxPct: cfg.TaksasiMaxPct}, report.RKH{MinPct: cfg.RKHMinPct}, report.Rawat{}, report.Pupuk{}, report.Bahan{}, report.Verif{UmurDays: cfg.VerifUmurDays}, report.Alat{MinPct: cfg.AlatMinPct}, report.BJR{Min: cfg.BJRMin, Max: cfg.BJRMax, UbahPct: cfg.BJRUbahPct}, report.Transfer{}, report.Hadir{}, report.Mangkir{Berturut: cfg.MangkirBerturut}, report.HKPekerja{}, report.Headcount{}, report.Mutasi{}, report.Anomali{}, report.Upah{}, report.PremiPanen{}, report.Oracle{}, report.BiayaBlok{}, report.BiayaKg{}, report.NonOp(), report.PettyCash(), report.PPh(), report.THR(), report.Kompensasi(), report.Kelebihan(), report.Natura(), report.HKProporsi(), report.Rekening(), report.Utilisasi(), report.Ritase(), report.PinjamKendaraan(), report.MintaKendaraan(), report.WorkOrder(), report.PM(), report.PremiTraksi(), report.SPK(), report.LP3(), report.WIP(), report.Populasi(), report.Bibit(), report.SeleksiBibit(), report.Lembur(), report.Sortasi(), report.InspeksiPanen(), report.MutuBuah(), report.InspeksiRawat(), report.Tunas(), report.APD(), report.InspeksiBibit(), report.EDSampling(), report.Approval(), report.Backdate(), report.MobileSync(), report.Closing(), report.HakAkses(), report.LogAktivitas(), report.DaftarUpah(), report.AlokasiTK(), report.AktivitasBlok(), report.AktivitasNonBlok(), report.HKFisik(), report.HKFisikJanjangKosong(), report.MasterBlok(), report.MasterBlokBulanan(), report.MonitoringPPh(), report.EBupot(), report.EBupotA1(), report.Cuti(), report.SaldoCuti(), report.Dinas(), report.MPP(), report.Rekrutmen(), report.StatusKontrak(), report.Disiplin(), report.Perilaku(), report.Sakit(), report.Pinjaman())
	// Dashboard Manajemen Bulanan (report.Dashboard) is not offered in Laporan DOPIMS (owner, 14 Dec 2026).
	return reg
}

func main() {
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	envFile := fs.String("env", "", "file konfigurasi (bawaan: DOD_GATE_ENV_FILE, lalu gate.env di folder program)")
	bu := fs.String("bu", "", "check: kode BU contoh untuk uji routing (mis. SAM-1)")
	_ = fs.Parse(args)
	if cmd == "version" {
		fmt.Println("dod-gate", server.Version)
		return
	}

	exe, _ := os.Executable()
	cfg, err := config.Load(*envFile, os.Getenv, filepath.Dir(exe))
	if err != nil {
		fmt.Fprintln(os.Stderr, "Konfigurasi dod-gate tidak valid:")
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	switch cmd {
	case "serve":
		os.Exit(serve(cfg))
	case "check":
		os.Exit(check(cfg, *bu))
	case "config":
		// Reads and checks the configuration only (no database connection): used by the deploy script.
		fmt.Println("konfigurasi dod-gate lengkap (nilai tidak ditampilkan)")
	default:
		fmt.Fprintf(os.Stderr, "perintah tidak dikenal: %s (serve, check, config, version)\n", cmd)
		os.Exit(2)
	}
}

func newRouter(cfg *config.Config, pools *db.Pools) *route.Router {
	exists := func(ctx context.Context, name string) (bool, error) {
		// A database moved by the host map lives on another server: its existence shows at connect time.
		if _, moved := cfg.HostMap[name]; moved {
			return true, nil
		}
		var ok bool
		err := pools.ReadOnly(ctx, cfg.MasterDB, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1 AND datallowconn)", name).Scan(&ok)
		})
		return ok, err
	}
	return route.New(pools.ReadOnly, cfg.MasterDB, cfg.DBPrefix, 10*time.Minute, exists).Pin(cfg.CompanyDB)
}

// units adds the database existence check to the router's BU list.
type units struct {
	*route.Router
	cfg   *config.Config
	pools *db.Pools
}

func (u units) List(ctx context.Context) ([]route.UnitInfo, error) {
	return u.Router.Units(ctx, func(ctx context.Context, names []string) (map[string]bool, error) {
		out := map[string]bool{}
		var local []string
		for _, n := range names {
			if _, moved := u.cfg.HostMap[n]; moved {
				out[n] = true
			} else {
				local = append(local, n)
			}
		}
		err := u.pools.ReadOnly(ctx, u.cfg.MasterDB, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, "SELECT datname FROM pg_database WHERE datallowconn AND datname = ANY($1)", local)
			if err != nil {
				return err
			}
			found, err := pgx.CollectRows(rows, pgx.RowTo[string])
			for _, f := range found {
				out[f] = true
			}
			return err
		})
		return out, err
	})
}

func serve(cfg *config.Config) int {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	pools := db.New(cfg)
	defer pools.Close()
	srv := server.New(cfg, log, reports(cfg), units{newRouter(cfg, pools), cfg, pools}, pools.ReadOnly, pools)

	if cfg.CheckDB != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := pools.ReadOnly(ctx, cfg.CheckDB, func(tx pgx.Tx) error {
			for _, r := range reports(cfg).All() {
				m, err := schema.Missing(ctx, tx, r.Needs())
				if err != nil {
					return err
				}
				if len(m) > 0 {
					log.Warn("startup check: report disabled in reference database", "report", r.ID(), "db", cfg.CheckDB, "missing", strings.Join(m, ", "))
				}
			}
			return nil
		})
		cancel()
		if err != nil {
			log.Warn("startup check failed", "db", cfg.CheckDB, "err", err)
		}
	}

	hs := &http.Server{Addr: cfg.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: cfg.StatementTimeout + 30*time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Info("dod-gate started", "version", server.Version, "listen", cfg.Listen, "master", cfg.Master.Addr()+"/"+cfg.MasterDB, "pt", cfg.PT.Addr(), "config", cfg.File)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("listen failed", "err", err)
		return 1
	}
	log.Info("dod-gate stopped")
	return 0
}

// check: what an admin runs after changing the target (DOD_GATE_ENV_FILE / host map). Exit 0 = ready.
func check(cfg *config.Config, buCode string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pools := db.New(cfg)
	defer pools.Close()
	failed := false
	ok := func(f string, a ...any) { fmt.Printf("  OK    "+f+"\n", a...) }
	warn := func(f string, a ...any) { fmt.Printf("  WARN  "+f+"\n", a...) }
	bad := func(f string, a ...any) { failed = true; fmt.Printf("  GAGAL "+f+"\n", a...) }

	fmt.Printf("dod-gate %s · konfigurasi: %s\n", server.Version, cfg.File)
	fmt.Printf("  listen        %s\n", cfg.Listen)
	fmt.Printf("  master        %s\n", pools.Target(cfg.MasterDB))
	fmt.Printf("  database PT   %s/%s<alias>\n", cfg.PT.Addr(), cfg.DBPrefix)
	for k, v := range cfg.HostMap {
		fmt.Printf("  host map      %s → %s\n", k, v)
	}

	var nBU int
	err := pools.ReadOnly(ctx, cfg.MasterDB, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM ms_businessunit WHERE is_deleted = false AND is_active").Scan(&nBU)
	})
	if err != nil {
		bad("master: %v", err)
		return 1
	}
	ok("master terjangkau, %d BU aktif", nBU)

	if buCode == "" {
		buCode = "SAM-1"
	}
	u, err := newRouter(cfg, pools).UnitByCode(ctx, buCode)
	if err != nil {
		bad("routing BU %s: %v", buCode, err)
		return 1
	}
	ok("routing %s (%s) → %s, %d afdeling, %d blok", u.Code, u.Name, pools.Target(u.Database), len(u.Divisions), len(u.Blocks))
	if u.GradingErr != "" {
		bad("master grading pabrik: %s (laporan penerimaan-buah nonaktif)", u.GradingErr)
	} else {
		ok("master grading pabrik: %d parameter", len(u.Grading))
	}
	if u.ToolsErr != "" {
		bad("master alat: %s (laporan kepatuhan-alat nonaktif)", u.ToolsErr)
	} else {
		ok("master alat: %d alat", len(u.Tools))
	}

	err = pools.ReadOnly(ctx, u.Database, func(tx pgx.Tx) error {
		for _, r := range reports(cfg).All() {
			m, err := schema.Missing(ctx, tx, r.Needs())
			if err != nil {
				return err
			}
			if len(m) > 0 {
				bad("laporan %s: %s", r.ID(), strings.Join(m, ", "))
			} else {
				ok("laporan %s: tabel dan kolom lengkap", r.ID())
			}
		}
		have, err := schema.Indexes(ctx, tx)
		if err != nil {
			return err
		}
		set := map[string]bool{}
		for _, h := range have {
			set[h] = true
		}
		var missing []string
		for _, e := range schema.ExpectedIndexes {
			if !set[e] {
				missing = append(missing, e)
			}
		}
		if len(missing) > 0 {
			warn("index belum ada di %s (laporan periode panjang akan lambat): %s", u.Database, strings.Join(missing, ", "))
		} else {
			ok("index ix_dod_* lengkap (%d)", len(schema.ExpectedIndexes))
		}
		return nil
	})
	if err != nil {
		bad("database %s: %v", u.Database, err)
	}
	if failed {
		fmt.Println("Hasil: GAGAL")
		return 1
	}
	fmt.Println("Hasil: siap")
	return 0
}
