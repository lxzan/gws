package gws

import (
	"crypto/tls"
	"sync"
	"testing"
	"time"
)

// A shared *tls.Config in ClientOption must not be mutated by NewClient.
func TestNewClientSharedTlsConfig(t *testing.T) {
	addr := ":" + nextPort()
	go NewServer(new(BuiltinEventHandler), nil).RunTLS(addr, "./examples/wss/cert/server.crt", "./examples/wss/cert/server.pem")
	time.Sleep(200 * time.Millisecond)
	cfg := &tls.Config{InsecureSkipVerify: true}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _, err := NewClient(new(BuiltinEventHandler), &ClientOption{Addr: "wss://127.0.0.1" + addr, TlsConfig: cfg})
			if err == nil {
				_ = c.NetConn().Close()
			}
		}()
	}
	wg.Wait()
	if cfg.ServerName != "" {
		t.Fatalf("NewClient mutated the caller's tls.Config: ServerName=%q", cfg.ServerName)
	}
}
