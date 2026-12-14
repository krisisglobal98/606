package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

var base = map[string]string{
	"DOD_GATE_KEY":         strings.Repeat("k", 40),
	"DOD_GATE_PG_USER":     "dodmin",
	"DOD_GATE_PG_PASSWORD": "pw",
}

func with(extra map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func TestDefaults(t *testing.T) {
	c, err := Parse(env(base), "x")
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8182" || c.PT.Addr() != "127.0.0.1:5432" || c.MasterDB != "dor_apims_master" || c.DBPrefix != "dor_apims_" {
		t.Fatalf("defaults: %+v", c)
	}
	if c.PoolPerDB != 3 || c.MaxConns != 60 || c.StatementTimeout != 30*time.Second || c.LockTimeout != 2*time.Second || c.Cache != 60*time.Second || c.MaxDays != 366 {
		t.Fatalf("limits: %+v", c)
	}
	// The master falls back to the PT server and account.
	if c.Master.Addr() != c.PT.Addr() || c.Master.User != "dodmin" || c.Master.Password != "pw" {
		t.Fatalf("master fallback: %+v", c.Master)
	}
}

func TestMasterAndHostMapSeparate(t *testing.T) {
	c, err := Parse(env(with(map[string]string{
		"DOD_GATE_MASTER_PG_HOST": "10.0.0.9", "DOD_GATE_MASTER_PG_PORT": "6432",
		"DOD_GATE_MASTER_PG_USER": "orgread", "DOD_GATE_MASTER_PG_PASSWORD": "pw2",
		"DOD_GATE_DB_HOST_MAP": "dor_apims_sam=10.0.0.5:5433, dor_apims_ams=10.0.0.6",
	})), "x")
	if err != nil {
		t.Fatal(err)
	}
	if c.Master.Addr() != "10.0.0.9:6432" || c.Master.User != "orgread" || c.Master.Password != "pw2" {
		t.Fatalf("master: %+v", c.Master)
	}
	if c.HostFor("dor_apims_sam") != "10.0.0.5:5433" || c.HostFor("dor_apims_ams") != "10.0.0.6:5432" || c.HostFor("dor_apims_x") != "127.0.0.1:5432" {
		t.Fatalf("host map: %v", c.HostMap)
	}
}

func TestPusinganThreshold(t *testing.T) {
	c, err := Parse(env(base), "x")
	if err != nil || c.PusinganDays != 10 || len(c.PusinganDaysBU) != 0 {
		t.Fatalf("default: %v %+v", err, c)
	}
	c, err = Parse(env(with(map[string]string{"DOD_GATE_PUSINGAN_DAYS": "12", "DOD_GATE_PUSINGAN_DAYS_BU": "sam-1=14, PKS-2 = 7"})), "x")
	if err != nil || c.PusinganDays != 12 || c.PusinganDaysBU["SAM-1"] != 14 || c.PusinganDaysBU["PKS-2"] != 7 {
		t.Fatalf("set: %v %+v", err, c.PusinganDaysBU)
	}
}

func TestRefusals(t *testing.T) {
	for name, extra := range map[string]map[string]string{
		"short key":             {"DOD_GATE_KEY": "short"},
		"public listen":         {"DOD_GATE_LISTEN": "0.0.0.0:8182"},
		"superuser":             {"DOD_GATE_PG_USER": "postgres"},
		"no password":           {"DOD_GATE_PG_PASSWORD": ""},
		"master user no pw":     {"DOD_GATE_MASTER_PG_USER": "other"},
		"bad sslmode":           {"DOD_GATE_PG_SSLMODE": "maybe"},
		"bad timeout":           {"DOD_GATE_STATEMENT_TIMEOUT": "forever"},
		"bad host map":          {"DOD_GATE_DB_HOST_MAP": "dor_apims_sam"},
		"too many conns/db":     {"DOD_GATE_POOL_PER_DB": "50"},
		"max days out of range": {"DOD_GATE_MAX_DAYS": "1000"},
		"pusingan out of range": {"DOD_GATE_PUSINGAN_DAYS": "0"},
		"pusingan per BU bad":   {"DOD_GATE_PUSINGAN_DAYS_BU": "SAM-1=x"},
		"company db bad id":     {"DOD_GATE_COMPANY_DB": "SAM=APIMS_SAM"},
		"company db bad name":   {"DOD_GATE_COMPANY_DB": "1=APIMS SAM"},
		"connect timeout":       {"DOD_GATE_CONNECT_TIMEOUT": "0s"},
	} {
		if _, err := Parse(env(with(extra)), "x"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestErrorsNeverShowThePassword(t *testing.T) {
	_, err := Parse(env(with(map[string]string{"DOD_GATE_PG_PASSWORD": "s3cr3t-value", "DOD_GATE_KEY": "x"})), "x")
	if err == nil || strings.Contains(err.Error(), "s3cr3t-value") {
		t.Fatalf("error: %v", err)
	}
}

func TestCompanyDB(t *testing.T) {
	c, err := Parse(env(base), "x")
	if err != nil || len(c.CompanyDB) != 0 || c.ConnectTimeout != 5*time.Second {
		t.Fatalf("default: %v %v %v", err, c.CompanyDB, c.ConnectTimeout)
	}
	c, err = Parse(env(with(map[string]string{"DOD_GATE_COMPANY_DB": "1471093252672196608=APIMS_SAM, 7=APIMS_X", "DOD_GATE_CONNECT_TIMEOUT": "10s"})), "x")
	if err != nil || c.CompanyDB[1471093252672196608] != "APIMS_SAM" || c.CompanyDB[7] != "APIMS_X" || len(c.CompanyDB) != 2 || c.ConnectTimeout != 10*time.Second {
		t.Fatalf("set: %v %v %v", err, c.CompanyDB, c.ConnectTimeout)
	}
}

func TestRemoteSourceSettings(t *testing.T) {
	c, err := Parse(env(base), "x")
	if err != nil || !c.PoolReuse || c.ReadStall != 0 || c.RunTimeout != 60*time.Second || c.QueueWait != 20*time.Second {
		t.Fatalf("defaults: %v reuse=%v stall=%v run=%v queue=%v", err, c.PoolReuse, c.ReadStall, c.RunTimeout, c.QueueWait)
	}
	c, err = Parse(env(with(map[string]string{"DOD_GATE_POOL_REUSE": "off", "DOD_GATE_READ_STALL": "3s", "DOD_GATE_RUN_TIMEOUT": "45s", "DOD_GATE_QUEUE_WAIT": "30s"})), "x")
	if err != nil || c.PoolReuse || c.ReadStall != 3*time.Second || c.RunTimeout != 45*time.Second || c.QueueWait != 30*time.Second {
		t.Fatalf("set: %v %+v", err, c)
	}
	if _, err := Parse(env(with(map[string]string{"DOD_GATE_POOL_REUSE": "maybe"})), "x"); err == nil {
		t.Fatal("bad DOD_GATE_POOL_REUSE accepted")
	}
}
