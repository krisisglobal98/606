// Package config reads the dod-gate settings: an env file (DOD_GATE_ENV_FILE, or -env), with the process
// environment taking precedence. Credentials are kept here and never logged or printed; Target() describes where
// the gate points without them.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Server is one PostgreSQL server and account.
type Server struct {
	Host     string
	Port     int
	User     string
	Password string
	SSLMode  string
}

// Addr is host:port, without the account.
func (s Server) Addr() string { return net.JoinHostPort(s.Host, strconv.Itoa(s.Port)) }

type Config struct {
	Listen string
	Key    string

	// PT databases (dor_apims_<alias>) and the organization master; the master falls back to PT values.
	PT       Server
	Master   Server
	MasterDB string
	DBPrefix string
	// HostMap moves single databases to another host:port (a replica, a test server), same account.
	HostMap map[string]string
	// CompanyDB pins the PT database per company id (a source whose databases are not DBPrefix+alias, e.g. the
	// DOPIMS dev team's APIMS_SAM). When set, it is the whole list: a BU of any other company is not available.
	CompanyDB map[int64]string
	// ConnectTimeout: how long a new database connection may take (a remote source needs more than local).
	ConnectTimeout time.Duration

	PoolPerDB int32
	MaxConns  int
	PoolIdle  time.Duration
	// PoolReuse: keep connections open between requests (off: each request opens its own connections and closes them
	// when done; for a remote server that stalls on connections reused after a short idle, the DOPIMS Tim Dev server).
	PoolReuse bool
	// ReadStall: a database read that receives nothing for this long ends and the work is retried on a fresh
	// connection (0 = off). For a remote source only: a long query legitimately sends nothing until it is done.
	ReadStall time.Duration
	// QueueWait: how long a request waits for a free gate connection before "sibuk" (many users at once queue).
	QueueWait time.Duration
	// RunTimeout: hard limit of one database use (all its statements); the connection is then closed, never left hanging.
	RunTimeout       time.Duration
	StatementTimeout time.Duration
	LockTimeout      time.Duration
	Cache            time.Duration
	MaxDays          int
	CheckDB          string

	// Pusingan Panen: an interval above this many days is flagged MERAH (owner: 10); per BU code when set.
	PusinganDays   int
	PusinganDaysBU map[string]int
	// Penerimaan Buah: netto differing from kg estimasi by more than this many percent is flagged SELISIH KG.
	TerimaSelisihPct int
	// Taksasi vs Realisasi: accuracy below Min or above Max percent is flagged.
	TaksasiMinPct, TaksasiMaxPct int
	// RKH vs Realisasi: realised hectares below this percent of the plan are flagged.
	RKHMinPct int
	// Outstanding Verifikasi: progress waiting longer than this many days is flagged.
	VerifUmurDays int
	// Kepatuhan Alat & APD: a date × afdeling below this percent of tools checked is flagged.
	AlatMinPct int
	// BJR Bulanan: plausible BJR in kg per janjang, and the month-to-month change (percent) that is flagged.
	BJRMin, BJRMax float64
	BJRUbahPct     int
	// Mangkir: this many consecutive MK/DMK attendances flag a termination candidate (PP 35/2021).
	MangkirBerturut int

	File string // the env file read, for messages
}

// Load reads the env file named by path (empty: DOD_GATE_ENV_FILE, else gate.env next to the program) and the
// process environment.
func Load(path string, getenv func(string) string, exeDir string) (*Config, error) {
	if path == "" {
		path = getenv("DOD_GATE_ENV_FILE")
	}
	if path == "" {
		path = exeDir + string(os.PathSeparator) + "gate.env"
	}
	file, err := readEnvFile(path)
	if err != nil {
		return nil, err
	}
	get := func(k string) string {
		if v := getenv(k); v != "" {
			return v
		}
		return file[k]
	}
	return Parse(get, path)
}

func readEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("file konfigurasi %s tidak bisa dibuka: %w", path, err)
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\uFEFF"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("%s baris %d: bukan NAMA=nilai", path, n)
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, sc.Err()
}

// Parse builds the configuration from a lookup function; every problem is reported at once.
func Parse(get func(string) string, file string) (*Config, error) {
	var errs []error
	bad := func(k, why string) { errs = append(errs, fmt.Errorf("%s: %s", k, why)) }
	str := func(k, def string) string {
		if v := strings.TrimSpace(get(k)); v != "" {
			return v
		}
		return def
	}
	num := func(k string, def, lo, hi int) int {
		v := str(k, "")
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < lo || n > hi {
			bad(k, fmt.Sprintf("harus angka %d–%d", lo, hi))
			return def
		}
		return n
	}
	dur := func(k string, def, lo, hi time.Duration) time.Duration {
		v := str(k, "")
		if v == "" {
			return def
		}
		d, err := time.ParseDuration(v)
		if err != nil || d < lo || d > hi {
			bad(k, fmt.Sprintf("harus durasi %s–%s, mis. 30s", lo, hi))
			return def
		}
		return d
	}
	ssl := func(k, def string) string {
		v := str(k, def)
		switch v {
		case "disable", "prefer", "require", "verify-ca", "verify-full":
		default:
			bad(k, "harus disable, prefer, require, verify-ca atau verify-full")
		}
		return v
	}

	c := &Config{File: file}
	c.Listen = str("DOD_GATE_LISTEN", "127.0.0.1:8182")
	if host, _, err := net.SplitHostPort(c.Listen); err != nil {
		bad("DOD_GATE_LISTEN", "harus host:port")
	} else if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		bad("DOD_GATE_LISTEN", "dod-gate hanya boleh mendengar di loopback (127.0.0.1); DOD API yang menjadi pintunya")
	}
	c.Key = str("DOD_GATE_KEY", "")
	if len(c.Key) < 32 {
		bad("DOD_GATE_KEY", "wajib, minimal 32 karakter acak (sama dengan DOD_GATE_KEY di DOD API)")
	}

	c.PT = Server{
		Host:     str("DOD_GATE_PG_HOST", "127.0.0.1"),
		Port:     num("DOD_GATE_PG_PORT", 5432, 1, 65535),
		User:     str("DOD_GATE_PG_USER", ""),
		Password: get("DOD_GATE_PG_PASSWORD"),
		SSLMode:  ssl("DOD_GATE_PG_SSLMODE", "disable"),
	}
	if c.PT.User == "" || c.PT.Password == "" {
		bad("DOD_GATE_PG_USER/DOD_GATE_PG_PASSWORD", "wajib (akun baca database PT)")
	}
	if strings.EqualFold(c.PT.User, "postgres") {
		bad("DOD_GATE_PG_USER", "tidak boleh superuser postgres")
	}
	c.Master = Server{
		Host:     str("DOD_GATE_MASTER_PG_HOST", c.PT.Host),
		Port:     num("DOD_GATE_MASTER_PG_PORT", c.PT.Port, 1, 65535),
		User:     str("DOD_GATE_MASTER_PG_USER", c.PT.User),
		Password: c.PT.Password,
		SSLMode:  ssl("DOD_GATE_MASTER_PG_SSLMODE", c.PT.SSLMode),
	}
	if p := get("DOD_GATE_MASTER_PG_PASSWORD"); p != "" {
		c.Master.Password = p
	} else if c.Master.User != c.PT.User {
		bad("DOD_GATE_MASTER_PG_PASSWORD", "wajib bila DOD_GATE_MASTER_PG_USER berbeda dari DOD_GATE_PG_USER")
	}
	if strings.EqualFold(c.Master.User, "postgres") {
		bad("DOD_GATE_MASTER_PG_USER", "tidak boleh superuser postgres")
	}
	c.MasterDB = str("DOD_GATE_MASTER_DB", "dor_apims_master")
	c.DBPrefix = str("DOD_GATE_DB_PREFIX", "dor_apims_")

	c.HostMap = map[string]string{}
	if m := str("DOD_GATE_DB_HOST_MAP", ""); m != "" {
		for _, part := range strings.Split(m, ",") {
			db, addr, ok := strings.Cut(strings.TrimSpace(part), "=")
			db, addr = strings.TrimSpace(db), strings.TrimSpace(addr)
			if !ok || db == "" || addr == "" {
				bad("DOD_GATE_DB_HOST_MAP", "format: db=host:port, dipisah koma")
				continue
			}
			if _, _, err := net.SplitHostPort(addr); err != nil {
				addr = net.JoinHostPort(addr, strconv.Itoa(c.PT.Port))
			}
			c.HostMap[db] = addr
		}
	}

	c.CompanyDB = map[int64]string{}
	if m := str("DOD_GATE_COMPANY_DB", ""); m != "" {
		for _, part := range strings.Split(m, ",") {
			id, db, ok := strings.Cut(strings.TrimSpace(part), "=")
			n, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
			db = strings.TrimSpace(db)
			if !ok || err != nil || n <= 0 || !dbNameRe.MatchString(db) {
				bad("DOD_GATE_COMPANY_DB", "format: idPerusahaan=NAMA_DATABASE, dipisah koma")
				continue
			}
			c.CompanyDB[n] = db
		}
	}
	c.ConnectTimeout = dur("DOD_GATE_CONNECT_TIMEOUT", 5*time.Second, time.Second, time.Minute)

	c.PoolPerDB = int32(num("DOD_GATE_POOL_PER_DB", 3, 1, 10))
	c.MaxConns = num("DOD_GATE_MAX_CONNS", 60, 1, 400)
	c.PoolIdle = dur("DOD_GATE_POOL_IDLE", 2*time.Minute, 10*time.Second, time.Hour)
	switch v := strings.ToLower(str("DOD_GATE_POOL_REUSE", "on")); v {
	case "on", "true", "1":
		c.PoolReuse = true
	case "off", "false", "0":
		c.PoolReuse = false
	default:
		bad("DOD_GATE_POOL_REUSE", "harus on atau off")
	}
	if v := str("DOD_GATE_READ_STALL", ""); v == "0" || v == "off" {
		c.ReadStall = 0
	} else {
		c.ReadStall = dur("DOD_GATE_READ_STALL", 0, time.Second, 5*time.Minute)
	}
	c.QueueWait = dur("DOD_GATE_QUEUE_WAIT", 20*time.Second, time.Second, 2*time.Minute)
	c.RunTimeout = dur("DOD_GATE_RUN_TIMEOUT", 60*time.Second, 5*time.Second, 10*time.Minute)
	c.StatementTimeout = dur("DOD_GATE_STATEMENT_TIMEOUT", 30*time.Second, time.Second, 5*time.Minute)
	c.LockTimeout = dur("DOD_GATE_LOCK_TIMEOUT", 2*time.Second, 100*time.Millisecond, time.Minute)
	c.Cache = time.Duration(num("DOD_GATE_CACHE_SECONDS", 60, 0, 600)) * time.Second
	c.MaxDays = num("DOD_GATE_MAX_DAYS", 366, 1, 366)
	c.CheckDB = str("DOD_GATE_CHECK_DB", "")

	c.PusinganDays = num("DOD_GATE_PUSINGAN_DAYS", 10, 1, 90)
	c.TerimaSelisihPct = num("DOD_GATE_TERIMA_SELISIH_PCT", 10, 1, 100)
	c.TaksasiMinPct = num("DOD_GATE_TAKSASI_MIN_PCT", 80, 1, 100)
	c.TaksasiMaxPct = num("DOD_GATE_TAKSASI_MAX_PCT", 120, 100, 1000)
	c.RKHMinPct = num("DOD_GATE_RKH_MIN_PCT", 80, 1, 100)
	c.VerifUmurDays = num("DOD_GATE_VERIF_UMUR_DAYS", 3, 1, 90)
	c.AlatMinPct = num("DOD_GATE_ALAT_MIN_PCT", 90, 1, 100)
	c.BJRMin = float64(num("DOD_GATE_BJR_MIN", 3, 1, 100))
	c.BJRMax = float64(num("DOD_GATE_BJR_MAX", 40, 2, 200))
	c.BJRUbahPct = num("DOD_GATE_BJR_UBAH_PCT", 20, 1, 1000)
	c.MangkirBerturut = num("DOD_GATE_MANGKIR_BERTURUT", 5, 1, 60)
	c.PusinganDaysBU = map[string]int{}
	if m := str("DOD_GATE_PUSINGAN_DAYS_BU", ""); m != "" {
		for _, part := range strings.Split(m, ",") {
			bu, v, ok := strings.Cut(strings.TrimSpace(part), "=")
			bu = strings.ToUpper(strings.TrimSpace(bu))
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if !ok || bu == "" || err != nil || n < 1 || n > 90 {
				bad("DOD_GATE_PUSINGAN_DAYS_BU", "format: KODE-BU=hari (1–90), dipisah koma, mis. SAM-1=14")
				continue
			}
			c.PusinganDaysBU[bu] = n
		}
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return c, nil
}

var dbNameRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,63}$`)

// HostFor is the server address of a database: the host map first, else the PT server.
func (c *Config) HostFor(db string) string {
	if a, ok := c.HostMap[db]; ok {
		return a
	}
	return c.PT.Addr()
}
