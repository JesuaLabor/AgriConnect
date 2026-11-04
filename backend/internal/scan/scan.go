// Package scan checks uploaded files for malware with a ClamAV daemon (clamd) over its INSTREAM protocol.
//
// Scanning is a choice made at start: without an address nothing is scanned (development), and production refuses to start unless
// the operator gives an address or says "off" on purpose (config.Problems). When a scanner is configured it fails closed: if the
// daemon cannot be reached or does not answer in time, the upload is refused, never let through unchecked.
package scan

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

var (
	// ErrInfected: the scanner recognised malware in the file.
	ErrInfected = errors.New("the file was refused: it contains malware")
	// ErrUnavailable: the scanner could not give an answer (not reachable, too slow, or an error reply). The file is not accepted.
	ErrUnavailable = errors.New("the file could not be checked for malware right now, please try again later")
)

// Scanner reports whether data is safe to keep. A nil error means clean.
type Scanner interface {
	Scan(ctx context.Context, data []byte) error
}

// Off accepts everything. It is used when scanning is not configured.
type Off struct{}

// Scan always succeeds.
func (Off) Scan(context.Context, []byte) error { return nil }

// Clam talks to a clamd instance over TCP.
type Clam struct {
	Addr    string
	Timeout time.Duration
}

// NewClam returns a scanner for the clamd at host:port. A timeout of zero means 30 seconds.
func NewClam(addr string, timeout time.Duration) *Clam {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Clam{Addr: addr, Timeout: timeout}
}

const chunk = 64 << 10

// Scan streams data to clamd (zINSTREAM) and reads the verdict.
func (c *Clam) Scan(ctx context.Context, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.Addr)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	r := bytes.NewReader(data)
	buf := make([]byte, chunk)
	var size [4]byte
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			binary.BigEndian.PutUint32(size[:], uint32(n)) // #nosec G115 -- n is at most chunk (64 KiB)
			if _, err := conn.Write(size[:]); err != nil {
				return fmt.Errorf("%w: %v", ErrUnavailable, err)
			}
			if _, err := conn.Write(buf[:n]); err != nil {
				return fmt.Errorf("%w: %v", ErrUnavailable, err)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	binary.BigEndian.PutUint32(size[:], 0)
	if _, err := conn.Write(size[:]); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	reply, err := io.ReadAll(io.LimitReader(conn, 4096))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return verdict(string(reply))
}

// verdict turns clamd's reply ("stream: OK", "stream: Name FOUND", "... ERROR") into an error.
func verdict(reply string) error {
	reply = strings.TrimRight(reply, "\x00\r\n ")
	switch {
	case strings.HasSuffix(reply, " OK"):
		return nil
	case strings.HasSuffix(reply, " FOUND"):
		return ErrInfected
	default:
		return fmt.Errorf("%w: scanner said %q", ErrUnavailable, reply)
	}
}
