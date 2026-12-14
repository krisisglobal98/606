package db

import (
	"errors"
	"net"
	"testing"
	"time"
)

// A read that receives nothing ends after the limit as a network timeout (so the work is retried); data that
// arrives is read normally; a deadline the driver sets (cancel) still wins when it is earlier.
func TestStallConn(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	c := &stallConn{Conn: a, limit: 150 * time.Millisecond}

	go func() { _, _ = b.Write([]byte("ok")) }()
	buf := make([]byte, 8)
	if n, err := c.Read(buf); err != nil || string(buf[:n]) != "ok" {
		t.Fatalf("data: %q %v", buf[:n], err)
	}

	start := time.Now()
	_, err := c.Read(buf)
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() || !connLost(err) {
		t.Fatalf("stall: want a network timeout that counts as a lost connection, got %v", err)
	}
	if d := time.Since(start); d < 100*time.Millisecond || d > 2*time.Second {
		t.Fatalf("stall ended after %v, want about 150ms", d)
	}

	c.limit = time.Hour
	_ = c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	start = time.Now()
	if _, err := c.Read(buf); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("driver deadline ignored: %v after %v", err, time.Since(start))
	}
}
