package scan

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// fakeClamd answers one INSTREAM request: it reads the command and every chunk, then sends reply. got receives the bytes it was sent.
func fakeClamd(t *testing.T, reply string, hang bool) (addr string, got chan []byte) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got = make(chan []byte, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		cmd := make([]byte, len("zINSTREAM\x00"))
		if _, err := io.ReadFull(conn, cmd); err != nil || string(cmd) != "zINSTREAM\x00" {
			got <- nil
			return
		}
		var all []byte
		for {
			var n [4]byte
			if _, err := io.ReadFull(conn, n[:]); err != nil {
				got <- nil
				return
			}
			size := binary.BigEndian.Uint32(n[:])
			if size == 0 {
				break
			}
			b := make([]byte, size)
			if _, err := io.ReadFull(conn, b); err != nil {
				got <- nil
				return
			}
			all = append(all, b...)
		}
		got <- all
		if hang {
			time.Sleep(3 * time.Second)
			return
		}
		_, _ = conn.Write([]byte(reply))
	}()
	return l.Addr().String(), got
}

func TestCleanFileIsAccepted(t *testing.T) {
	addr, got := fakeClamd(t, "stream: OK\x00", false)
	data := make([]byte, 3*chunk+17) // more than one chunk, not a multiple of the chunk size
	for i := range data {
		data[i] = byte(i)
	}
	if err := NewClam(addr, 5*time.Second).Scan(context.Background(), data); err != nil {
		t.Fatalf("clean file refused: %v", err)
	}
	if recv := <-got; len(recv) != len(data) || string(recv) != string(data) {
		t.Fatalf("scanner received %d bytes, want the %d bytes unchanged", len(recv), len(data))
	}
}

func TestInfectedFileIsRefused(t *testing.T) {
	addr, _ := fakeClamd(t, "stream: Eicar-Test-Signature FOUND\x00", false)
	if err := NewClam(addr, 5*time.Second).Scan(context.Background(), []byte("x")); !errors.Is(err, ErrInfected) {
		t.Fatalf("got %v, want ErrInfected", err)
	}
}

func TestScannerErrorReplyFailsClosed(t *testing.T) {
	addr, _ := fakeClamd(t, "INSTREAM size limit exceeded. ERROR\x00", false)
	if err := NewClam(addr, 5*time.Second).Scan(context.Background(), []byte("x")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v, want ErrUnavailable", err)
	}
}

func TestUnreachableScannerFailsClosed(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close() // nothing listens there now
	if err := NewClam(addr, time.Second).Scan(context.Background(), []byte("x")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v, want ErrUnavailable", err)
	}
}

func TestSlowScannerFailsClosed(t *testing.T) {
	addr, _ := fakeClamd(t, "", true)
	start := time.Now()
	if err := NewClam(addr, 300*time.Millisecond).Scan(context.Background(), []byte("x")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v, want ErrUnavailable", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("the timeout was not applied")
	}
}

func TestOffAcceptsEverything(t *testing.T) {
	if err := (Off{}).Scan(context.Background(), []byte("anything")); err != nil {
		t.Fatal(err)
	}
}
