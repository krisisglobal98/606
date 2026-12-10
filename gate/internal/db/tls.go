package db

import (
	"crypto/tls"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// tlsFor applies an sslmode the way libpq does for the modes dod-gate accepts.
func tlsFor(cc *pgconn.Config, mode string) error {
	switch mode {
	case "disable":
		cc.TLSConfig = nil
		cc.Fallbacks = nil
	case "prefer", "require":
		cc.TLSConfig = &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} //nolint:gosec // libpq "require" semantics
		if mode == "prefer" {
			cc.Fallbacks = []*pgconn.FallbackConfig{{Host: cc.Host, Port: cc.Port}}
		} else {
			cc.Fallbacks = nil
		}
	case "verify-ca", "verify-full":
		cc.TLSConfig = &tls.Config{ServerName: cc.Host, MinVersion: tls.VersionTLS12}
		cc.Fallbacks = nil
	default:
		return fmt.Errorf("sslmode %q tidak dikenal", mode)
	}
	return nil
}
