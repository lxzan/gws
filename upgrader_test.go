package gws

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/lxzan/gws/internal"
	"github.com/stretchr/testify/assert"
)

func nextPort() string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	defer ln.Close()
	return fmt.Sprint(ln.Addr().(*net.TCPAddr).Port)
}

func newHttpWriter() *httpWriter {
	server, client := net.Pipe()
	var r = bytes.NewBuffer(nil)
	var w = bytes.NewBuffer(nil)
	var brw = bufio.NewReadWriter(bufio.NewReader(r), bufio.NewWriter(w))

	go func() {
		for {
			var p [1024]byte
			if _, err := client.Read(p[0:]); err != nil {
				return
			}
		}
	}()

	return &httpWriter{
		conn: server,
		brw:  brw,
	}
}

type httpWriter struct {
	conn net.Conn
	brw  *bufio.ReadWriter
}

func (c *httpWriter) Header() http.Header {
	return http.Header{}
}

func (c *httpWriter) Write(i []byte) (int, error) {
	return 0, nil
}

func (c *httpWriter) WriteHeader(statusCode int) {}

func (c *httpWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return c.conn, c.brw, nil
}

type httpWriterWrapper1 struct {
	*httpWriter
}

func (c *httpWriterWrapper1) Hijack() {}

type httpWriterWrapper2 struct {
	*httpWriter
}

func (c *httpWriterWrapper2) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return c.conn, nil, errors.New("test")
}

func TestNoDelay(t *testing.T) {
	t.Run("tcp conn", func(t *testing.T) {
		conn := &Conn{conn: &net.TCPConn{}}
		conn.SetNoDelay(false)
	})

	t.Run("tls conn", func(t *testing.T) {
		tlsConn := tls.Client(&net.TCPConn{}, nil)
		conn := &Conn{conn: tlsConn}
		conn.SetNoDelay(false)
	})

	t.Run("other", func(t *testing.T) {
		conn, _ := net.Pipe()
		socket := &Conn{conn: conn}
		socket.SetNoDelay(false)
	})
}

func TestAccept(t *testing.T) {
	var upgrader = NewUpgrader(new(webSocketMocker), &ServerOption{
		PermessageDeflate: PermessageDeflate{Enabled: true},
		ReadBufferSize:    1024,
		WriteBufferSize:   1024,
		ResponseHeader: http.Header{
			"Server": []string{"gws"},
		},
	})

	t.Run("ok", func(t *testing.T) {
		upgrader.option.PermessageDeflate.Enabled = true
		upgrader.option.SubProtocols = []string{"chat"}
		var request = &http.Request{
			Header: http.Header{},
			Method: http.MethodGet,
		}
		request.Header.Set("Connection", "Upgrade")
		request.Header.Set("Upgrade", "websocket")
		request.Header.Set("Sec-WebSocket-Version", "13")
		request.Header.Set("Sec-WebSocket-Key", "3tTS/Y+YGaM7TTnPuafHng==")
		request.Header.Set("Sec-WebSocket-Extensions", "permessage-deflate")
		request.Header.Set("Sec-WebSocket-Protocol", "chat")
		_, err := upgrader.Upgrade(newHttpWriter(), request)
		assert.NoError(t, err)
	})

	t.Run("fail Sec-WebSocket-Version", func(t *testing.T) {
		var request = &http.Request{
			Header: http.Header{},
			Method: http.MethodGet,
		}
		request.Header.Set("Connection", "Upgrade")
		request.Header.Set("Upgrade", "websocket")
		request.Header.Set("Sec-WebSocket-Version", "14")
		request.Header.Set("Sec-WebSocket-Key", "3tTS/Y+YGaM7TTnPuafHng==")
		request.Header.Set("Sec-WebSocket-Extensions", "client_max_window_bits")
		_, err := upgrader.Upgrade(newHttpWriter(), request)
		assert.Error(t, err)
	})

	t.Run("fail method", func(t *testing.T) {
		var request = &http.Request{
			Header: http.Header{},
			Method: http.MethodPost,
		}
		_, err := upgrader.Upgrade(newHttpWriter(), request)
		assert.Error(t, err)
	})

	t.Run("fail Connection", func(t *testing.T) {
		var request = &http.Request{
			Header: http.Header{},
			Method: http.MethodGet,
		}
		request.Header.Set("Connection", "up")
		request.Header.Set("Upgrade", "websocket")
		request.Header.Set("Sec-WebSocket-Version", "13")
		_, err := upgrader.Upgrade(newHttpWriter(), request)
		assert.Error(t, err)
	})

	t.Run("fail Connection", func(t *testing.T) {
		var request = &http.Request{
			Header: http.Header{},
			Method: http.MethodGet,
		}
		request.Header.Set("Connection", "Upgrade")
		request.Header.Set("Upgrade", "ws")
		request.Header.Set("Sec-WebSocket-Version", "13")
		_, err := upgrader.Upgrade(newHttpWriter(), request)
		assert.Error(t, err)
	})

	t.Run("fail Sec-WebSocket-Key", func(t *testing.T) {
		var request = &http.Request{
			Header: http.Header{},
			Method: http.MethodGet,
		}
		request.Header.Set("Connection", "Upgrade")
		request.Header.Set("Upgrade", "websocket")
		request.Header.Set("Sec-WebSocket-Version", "13")
		_, err := upgrader.Upgrade(newHttpWriter(), request)
		assert.Error(t, err)
	})

	t.Run("fail check origin", func(t *testing.T) {
		upgrader.option.PermessageDeflate.Enabled = true
		upgrader.option.Authorize = func(r *http.Request, session SessionStorage) bool {
			return false
		}
		var request = &http.Request{
			Header: http.Header{},
			Method: http.MethodGet,
		}
		request.Header.Set("Connection", "Upgrade")
		request.Header.Set("Upgrade", "websocket")
		request.Header.Set("Sec-WebSocket-Version", "13")
		request.Header.Set("Sec-WebSocket-Key", "3tTS/Y+YGaM7TTnPuafHng==")
		request.Header.Set("Sec-WebSocket-Extensions", "permessage-deflate")
		_, err := upgrader.Upgrade(newHttpWriter(), request)
		assert.Error(t, err)
	})
}

func TestFailHijack(t *testing.T) {
	var upgrader = NewUpgrader(new(webSocketMocker), &ServerOption{
		ResponseHeader: http.Header{"Server": []string{"gws"}},
	})
	var request = &http.Request{
		Header: http.Header{},
		Method: http.MethodGet,
	}
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Version", "13")
	request.Header.Set("Sec-WebSocket-Key", "3tTS/Y+YGaM7TTnPuafHng==")
	request.Header.Set("Sec-WebSocket-Extensions", "permessage-deflate")
	_, err := upgrader.Upgrade(&httpWriterWrapper1{httpWriter: newHttpWriter()}, request)
	assert.Error(t, err)

	_, err = upgrader.Upgrade(&httpWriterWrapper2{httpWriter: newHttpWriter()}, request)
	assert.Error(t, err)
}

func TestNewServer(t *testing.T) {
	var as = assert.New(t)

	t.Run("ok 1", func(t *testing.T) {
		var addr = ":" + nextPort()
		var server = NewServer(new(BuiltinEventHandler), &ServerOption{PermessageDeflate: PermessageDeflate{
			Enabled:               true,
			ServerContextTakeover: true,
			ClientContextTakeover: true,
			ServerMaxWindowBits:   10,
			ClientMaxWindowBits:   10,
		}})
		go server.Run(addr)

		time.Sleep(100 * time.Millisecond)
		client, _, err := NewClient(new(BuiltinEventHandler), &ClientOption{
			Addr: "ws://localhost" + addr,
			PermessageDeflate: PermessageDeflate{
				Enabled:               true,
				ServerContextTakeover: true,
				ClientContextTakeover: true,
			},
		})
		as.NoError(err)
		client.WriteMessage(OpcodeText, internal.AlphabetNumeric.Generate(300*1024))
		client.WriteMessage(OpcodeText, internal.AlphabetNumeric.Generate(300*1024))
	})

	t.Run("ok 2", func(t *testing.T) {
		var addr = ":" + nextPort()
		var server = NewServer(new(BuiltinEventHandler), &ServerOption{PermessageDeflate: PermessageDeflate{
			Enabled:               true,
			ServerContextTakeover: true,
			ClientContextTakeover: true,
			ServerMaxWindowBits:   10,
			ClientMaxWindowBits:   10,
		}})
		go server.Run(addr)

		time.Sleep(100 * time.Millisecond)
		_, _, err := NewClient(new(BuiltinEventHandler), &ClientOption{
			Addr: "ws://localhost" + addr,
			PermessageDeflate: PermessageDeflate{
				Enabled:               true,
				ServerContextTakeover: true,
				ClientContextTakeover: true,
				ClientMaxWindowBits:   10,
			},
		})
		as.NoError(err)
	})

	t.Run("ok 3", func(t *testing.T) {
		var addr = ":" + nextPort()
		var server = NewServer(new(BuiltinEventHandler), &ServerOption{PermessageDeflate: PermessageDeflate{
			Enabled:               true,
			ServerContextTakeover: true,
			ClientContextTakeover: true,
			ServerMaxWindowBits:   10,
			ClientMaxWindowBits:   10,
		}})
		go server.Run(addr)

		time.Sleep(100 * time.Millisecond)
		client, _, err := NewClient(new(BuiltinEventHandler), &ClientOption{
			Addr: "ws://localhost" + addr,
			PermessageDeflate: PermessageDeflate{
				Enabled:               true,
				ServerContextTakeover: true,
				ClientContextTakeover: true,
				ServerMaxWindowBits:   10,
				ClientMaxWindowBits:   10,
			},
		})
		as.NoError(err)
		client.WriteMessage(OpcodeText, internal.AlphabetNumeric.Generate(300*1024))
		client.WriteMessage(OpcodeText, internal.AlphabetNumeric.Generate(300*1024))
	})

	t.Run("tls", func(t *testing.T) {
		var addr = ":" + nextPort()
		var server = NewServer(new(BuiltinEventHandler), &ServerOption{PermessageDeflate: PermessageDeflate{
			Enabled:               true,
			ServerContextTakeover: true,
			ClientContextTakeover: true,
		}})
		var dir = os.Getenv("PWD")
		go server.RunTLS(addr, dir+"/examples/wss/cert/server.crt", dir+"/examples/wss/cert/server.pem")
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		<-ctx.Done()
	})

	t.Run("fail 1", func(t *testing.T) {
		var addr = ":" + nextPort()
		var wg = sync.WaitGroup{}
		wg.Add(1)
		var server = NewServer(new(BuiltinEventHandler), nil)
		server.OnError = func(conn net.Conn, err error) {
			wg.Done()
		}
		go server.Run(addr)

		time.Sleep(100 * time.Millisecond)
		client, err := net.Dial("tcp", "localhost"+addr)
		as.NoError(err)
		var payload = fmt.Sprintf("POST ws://localhost%s HTTP/1.1\r\n\r\n", addr)
		client.Write([]byte(payload))
		wg.Wait()
	})

	t.Run("fail 2", func(t *testing.T) {
		var addr = ":" + nextPort()
		var wg = sync.WaitGroup{}
		wg.Add(1)
		var server = NewServer(new(BuiltinEventHandler), nil)
		server.OnError = func(conn net.Conn, err error) {
			wg.Done()
		}
		go server.Run(addr)

		time.Sleep(100 * time.Millisecond)
		client, err := net.Dial("tcp", "localhost"+addr)
		as.NoError(err)
		var payload = fmt.Sprintf("GET ws://localhost%s HTTP/1.1 GWS\r\n\r\n", addr)
		client.Write([]byte(payload))
		wg.Wait()
	})

	t.Run("fail 3", func(t *testing.T) {
		var server = NewServer(new(BuiltinEventHandler), nil)
		var addr = ":" + nextPort()
		go server.Run(addr)

		time.Sleep(100 * time.Millisecond)
		as.Error(NewServer(new(BuiltinEventHandler), nil).Run(addr))
		as.Error(NewServer(new(BuiltinEventHandler), nil).RunTLS(addr, "", ""))
		{
			server := NewServer(new(BuiltinEventHandler), nil)
			var dir = "./"
			go server.RunTLS(":"+nextPort(), dir+"/examples/wss/cert/server.crt", dir+"/examples/wss/cert/server.pem")
			time.Sleep(100 * time.Millisecond)
			as.Error(server.RunTLS(addr, dir+"/examples/wss/cert/server.crt", dir+"/examples/wss/cert/server.pem"))
		}
	})
}

func TestBuiltinEventEngine(t *testing.T) {
	{
		var ev = &webSocketMocker{}
		_, ok := any(ev).(Event)
		assert.Equal(t, true, ok)

		ev.OnOpen(nil)
		ev.OnClose(nil, nil)
		ev.OnMessage(nil, &Message{})
		ev.OnPing(nil, nil)
		ev.OnPong(nil, nil)
	}

	{
		var ev = &BuiltinEventHandler{}
		ev.OnMessage(nil, &Message{})
		ev.OnPong(nil, nil)
	}
}

func TestSubprotocol(t *testing.T) {
	t.Run("server close", func(t *testing.T) {
		var addr = "127.0.0.1:" + nextPort()
		app := NewServer(new(BuiltinEventHandler), &ServerOption{SubProtocols: []string{"chat"}})
		go func() { app.Run(addr) }()

		time.Sleep(100 * time.Millisecond)
		_, _, err := NewClient(new(BuiltinEventHandler), &ClientOption{Addr: "ws://" + addr})
		assert.Error(t, err)
	})

	t.Run("client close", func(t *testing.T) {
		var addr = "127.0.0.1:" + nextPort()
		app := NewServer(new(BuiltinEventHandler), &ServerOption{})
		go func() { app.Run(addr) }()

		time.Sleep(100 * time.Millisecond)
		rh := http.Header{}
		rh.Set("Sec-WebSocket-Protocol", "chat")
		_, _, err := NewClient(new(BuiltinEventHandler), &ClientOption{
			Addr:          "ws://" + addr,
			RequestHeader: rh,
		})
		assert.Error(t, err)
	})

	t.Run("ok", func(t *testing.T) {
		var addr = "127.0.0.1:" + nextPort()
		app := NewServer(new(BuiltinEventHandler), &ServerOption{SubProtocols: []string{"chat"}})
		go func() { app.Run(addr) }()

		time.Sleep(100 * time.Millisecond)
		rh := http.Header{}
		rh.Set("Sec-WebSocket-Protocol", "chat")
		_, _, err := NewClient(new(BuiltinEventHandler), &ClientOption{
			Addr:          "ws://" + addr,
			RequestHeader: rh,
		})
		assert.NoError(t, err)
	})
}

func TestResponseWriter_Write(t *testing.T) {
	t.Run("", func(t *testing.T) {
		conn, _ := net.Pipe()
		rw := &responseWriter{b: bytes.NewBuffer(nil)}
		conn.Close()
		err := rw.Write(conn, time.Second)
		assert.Error(t, err)
	})

	t.Run("", func(t *testing.T) {
		conn, _ := net.Pipe()
		rw := &responseWriter{b: bytes.NewBuffer(nil)}
		err := rw.Write(conn, time.Nanosecond)
		assert.Error(t, err)
	})
}

func TestServer_RunListener(t *testing.T) {
	var s = NewServer(&BuiltinEventHandler{}, nil)
	var ln, _ = net.Listen("tcp", ":"+nextPort())
	_ = ln.Close()
	go func() {
		log.Default().SetOutput(bytes.NewBuffer(nil))
		s.RunListener(ln)
	}()
	time.Sleep(time.Microsecond)
}

func TestServer_RunListenerHandshakeLimits(t *testing.T) {
	start := func(t *testing.T, timeout time.Duration) (net.Listener, chan error) {
		var server = NewServer(new(BuiltinEventHandler), &ServerOption{HandshakeTimeout: timeout})
		server.OnError = func(conn net.Conn, err error) {}
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		assert.NoError(t, err)
		var done = make(chan error, 1)
		go func() { done <- server.RunListener(listener) }()
		return listener, done
	}

	assertClosed := func(t *testing.T, conn net.Conn) {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, err := io.Copy(io.Discard, conn)
		var netErr net.Error
		assert.False(t, errors.As(err, &netErr) && netErr.Timeout(), "connection was not closed")
	}

	t.Run("listener closed", func(t *testing.T) {
		listener, done := start(t, time.Second)
		_ = listener.Close()
		select {
		case err := <-done:
			assert.ErrorIs(t, err, net.ErrClosed)
		case <-time.After(time.Second):
			t.Fatal("RunListener did not return after the listener was closed")
		}
	})

	t.Run("idle connection", func(t *testing.T) {
		listener, _ := start(t, 200*time.Millisecond)
		defer listener.Close()
		conn, err := net.Dial("tcp", listener.Addr().String())
		assert.NoError(t, err)
		defer conn.Close()
		assertClosed(t, conn)
	})

	t.Run("invalid request returns 400 and closes", func(t *testing.T) {
		listener, _ := start(t, 10*time.Second)
		defer listener.Close()
		conn, err := net.Dial("tcp", listener.Addr().String())
		assert.NoError(t, err)
		defer conn.Close()
		_, _ = conn.Write([]byte("invalid\r\n\r\n"))
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		response, err := io.ReadAll(conn)
		assert.NoError(t, err)
		assert.True(t, bytes.HasPrefix(response, []byte("HTTP/1.1 400 Bad Request")), "unexpected response: %q", response)
	})

	t.Run("malformed header is not echoed back", func(t *testing.T) {
		// http 解析器的错误会带上客户端发送的原始行, 400 响应体不能回显它,
		// 否则攻击者可以把 1MB 的坏请求头变成 1MB 的响应/日志.
		// Parser errors embed the raw request line; the 400 body must not reflect it,
		// otherwise a 1MB bad header turns into a 1MB response and log line.
		listener, _ := start(t, 10*time.Second)
		defer listener.Close()
		conn, err := net.Dial("tcp", listener.Addr().String())
		assert.NoError(t, err)
		defer conn.Close()

		var junk = bytes.Repeat([]byte("a"), 4096)
		_, _ = conn.Write([]byte("GET / HTTP/1.1\r\n"))
		_, _ = conn.Write(junk)
		_, _ = conn.Write([]byte("\r\n\r\n"))

		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		response, err := io.ReadAll(conn)
		assert.NoError(t, err)
		assert.True(t, bytes.HasPrefix(response, []byte("HTTP/1.1 400 Bad Request")), "unexpected response: %q", response)
		assert.Contains(t, string(response), "gws: bad request")
		assert.False(t, bytes.Contains(response, junk), "the 400 response echoed request bytes")
	})

	t.Run("frame pipelined with request", func(t *testing.T) {
		var received = make(chan string, 1)
		var handler = &webSocketMocker{}
		handler.onMessage = func(socket *Conn, message *Message) { received <- message.Data.String() }
		var server = NewServer(handler, nil)
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		assert.NoError(t, err)
		defer listener.Close()
		go server.RunListener(listener)

		conn, err := net.Dial("tcp", listener.Addr().String())
		assert.NoError(t, err)
		defer conn.Close()
		var payload = []byte("hello")
		var h = frameHeader{}
		n, key, _ := h.GenerateHeader(false, true, false, OpcodeText, len(payload), internal.NewMaskKeyGenerator())
		internal.MaskXOR(payload, key)
		var request = "GET / HTTP/1.1\r\nHost: localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" +
			"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n"
		_, err = conn.Write(append(append([]byte(request), h[:n]...), payload...))
		assert.NoError(t, err)

		select {
		case msg := <-received:
			assert.Equal(t, "hello", msg)
		case <-time.After(2 * time.Second):
			t.Fatal("pipelined frame was not delivered")
		}
	})

	t.Run("oversized header", func(t *testing.T) {
		listener, _ := start(t, 10*time.Second)
		defer listener.Close()
		conn, err := net.Dial("tcp", listener.Addr().String())
		assert.NoError(t, err)
		defer conn.Close()
		go func() {
			_, _ = conn.Write([]byte("GET / HTTP/1.1\r\nX-Large: "))
			_, _ = conn.Write(bytes.Repeat([]byte("a"), 2*http.DefaultMaxHeaderBytes))
		}()
		assertClosed(t, conn)
	})

	t.Run("oversized header reports ErrHandshakeHeaderTooLarge", func(t *testing.T) {
		var errCh = make(chan error, 4)
		var server = NewServer(new(BuiltinEventHandler), nil)
		server.OnError = func(conn net.Conn, err error) { errCh <- err }
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		assert.NoError(t, err)
		defer listener.Close()
		go server.RunListener(listener)

		conn, err := net.Dial("tcp", listener.Addr().String())
		assert.NoError(t, err)
		defer conn.Close()
		go func() {
			_, _ = conn.Write([]byte("GET / HTTP/1.1\r\nHost: localhost\r\nX-Large: "))
			_, _ = conn.Write(bytes.Repeat([]byte("a"), http.DefaultMaxHeaderBytes))
		}()

		select {
		case err = <-errCh:
			assert.ErrorIs(t, err, ErrHandshakeHeaderTooLarge)
		case <-time.After(5 * time.Second):
			t.Fatal("expected ErrHandshakeHeaderTooLarge")
		}
	})

	t.Run("oversized header cut on a CRLF boundary", func(t *testing.T) {
		// 构造总长为 limit+1 的请求, 使截断点落在最后的 "\r\n" 中间: HTTP 解析器可能报
		// malformed MIME header 而不是读取错误, 这里仍应归类为请求头超限.
		// Build a request of limit+1 bytes so the cut lands inside the final CRLF: the HTTP
		// parser may report a malformed header instead of the read error, which must still be
		// classified as an oversized header.
		const prefix = "GET / HTTP/1.1\r\nHost: localhost\r\nX-Large: "
		const suffix = "\r\n\r\n"
		var total = http.DefaultMaxHeaderBytes + 1
		var request = make([]byte, 0, total)
		request = append(request, prefix...)
		request = append(request, bytes.Repeat([]byte("a"), total-len(prefix)-len(suffix))...)
		request = append(request, suffix...)

		var errCh = make(chan error, 4)
		var server = NewServer(new(BuiltinEventHandler), nil)
		server.OnError = func(conn net.Conn, err error) { errCh <- err }
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		assert.NoError(t, err)
		defer listener.Close()
		go server.RunListener(listener)

		conn, err := net.Dial("tcp", listener.Addr().String())
		assert.NoError(t, err)
		defer conn.Close()
		go func() { _, _ = conn.Write(request) }()

		select {
		case err = <-errCh:
			assert.ErrorIs(t, err, ErrHandshakeHeaderTooLarge)
		case <-time.After(5 * time.Second):
			t.Fatal("expected ErrHandshakeHeaderTooLarge")
		}
	})

	t.Run("read deadline cleared before OnRequest", func(t *testing.T) {
		var readErr = make(chan error, 1)
		var server = NewServer(new(BuiltinEventHandler), &ServerOption{HandshakeTimeout: 500 * time.Millisecond})
		server.OnRequest = func(conn net.Conn, br *bufio.Reader, r *http.Request) {
			defer conn.Close()
			// 空闲超过 HandshakeTimeout 后仍应能读取, 说明 serveConn 在交给 OnRequest 前清除了读截止时间
			// The connection must still be readable after idling past HandshakeTimeout, which
			// proves serveConn cleared the read deadline before calling OnRequest.
			time.Sleep(700 * time.Millisecond)
			var buf [1]byte
			_, err := conn.Read(buf[:])
			readErr <- err
		}
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		assert.NoError(t, err)
		defer listener.Close()
		go server.RunListener(listener)

		conn, err := net.Dial("tcp", listener.Addr().String())
		assert.NoError(t, err)
		defer conn.Close()
		var request = "GET / HTTP/1.1\r\nHost: localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" +
			"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n"
		_, err = conn.Write([]byte(request))
		assert.NoError(t, err)
		time.Sleep(900 * time.Millisecond)
		_, err = conn.Write([]byte("x"))
		assert.NoError(t, err)

		select {
		case err = <-readErr:
			assert.NoError(t, err)
		case <-time.After(2 * time.Second):
			t.Fatal("the server did not read after the handshake deadline")
		}
	})

	t.Run("listener closed with io.ErrClosedPipe", func(t *testing.T) {
		var server = NewServer(new(BuiltinEventHandler), nil)
		var done = make(chan error, 1)
		go func() { done <- server.RunListener(closedPipeListener{}) }()
		select {
		case err := <-done:
			assert.ErrorIs(t, err, io.ErrClosedPipe)
		case <-time.After(time.Second):
			t.Fatal("RunListener did not return for a closed listener")
		}
	})
}

// closedPipeListener 模拟关闭后返回 io.ErrClosedPipe 的监听器(如 kcp-go)
// simulates a listener that reports io.ErrClosedPipe once closed (e.g. kcp-go)
type closedPipeListener struct{}

func (closedPipeListener) Accept() (net.Conn, error) { return nil, io.ErrClosedPipe }
func (closedPipeListener) Close() error              { return nil }
func (closedPipeListener) Addr() net.Addr            { return &net.TCPAddr{} }
