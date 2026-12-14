package db

import (
	"errors"
	"fmt"
	"io"
	"net"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// A broken connection is retried once; a query error (timeout, missing table) never is.
func TestConnLost(t *testing.T) {
	netErr := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("wsarecv: connected party did not properly respond")}
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"network read":      {fmt.Errorf("query: %w", netErr), true},
		"eof":               {fmt.Errorf("x: %w", io.ErrUnexpectedEOF), true},
		"statement timeout": {&pgconn.PgError{Code: "57014"}, false},
		"missing table":     {&pgconn.PgError{Code: "42P01"}, false},
		"other":             {errors.New("tidak dikenal"), false},
	} {
		if got := connLost(c.err); got != c.want {
			t.Errorf("%s: connLost = %v, want %v", name, got, c.want)
		}
	}
}
