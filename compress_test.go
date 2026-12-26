package gws

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/lxzan/gws/internal"
	"github.com/stretchr/testify/assert"
)

func TestSlideWindow(t *testing.T) {
	t.Run("", func(t *testing.T) {
		var sw = new(slideWindow).initialize(nil, 3)
		sw.Write([]byte("abc"))
		assert.Equal(t, string(sw.dict), "abc")

		sw.Write([]byte("def"))
		assert.Equal(t, string(sw.dict), "abcdef")

		sw.Write([]byte("ghi"))
		assert.Equal(t, string(sw.dict), "bcdefghi")
	})

	t.Run("", func(t *testing.T) {
		var sw = new(slideWindow).initialize(nil, 3)
		sw.Write([]byte("abc"))
		assert.Equal(t, string(sw.dict), "abc")

		sw.Write([]byte("defgh123456789"))
		assert.Equal(t, string(sw.dict), "23456789")
	})

	t.Run("", func(t *testing.T) {
		const size = 4 * 1024
		var sw = slideWindow{enabled: true, size: size}
		for i := 0; i < 1000; i++ {
			var n = internal.AlphabetNumeric.Intn(100)
			sw.Write(internal.AlphabetNumeric.Generate(n))
		}
		assert.Equal(t, len(sw.dict), size)
	})

	t.Run("", func(t *testing.T) {
		const size = 4 * 1024
		for i := 0; i < 10; i++ {
			var sw = slideWindow{enabled: true, size: size, dict: make([]byte, internal.AlphabetNumeric.Intn(size))}
			for j := 0; j < 1000; j++ {
				var n = internal.AlphabetNumeric.Intn(100)
				sw.Write(internal.AlphabetNumeric.Generate(n))
			}
			assert.Equal(t, len(sw.dict), size)
		}
	})
}

func TestNegotiation(t *testing.T) {
	t.Run("", func(t *testing.T) {
		var pd = permessageNegotiation("permessage-deflate; client_no_context_takeover; client_max_window_bits=9")
		assert.Equal(t, pd.ClientMaxWindowBits, 9)
		assert.Equal(t, pd.ServerMaxWindowBits, 15)
		assert.True(t, pd.ServerContextTakeover)
		assert.False(t, pd.ClientContextTakeover)
	})

	t.Run("", func(t *testing.T) {
		var pd = permessageNegotiation("permessage-deflate; client_max_window_bits=9; server_max_window_bits=10")
		assert.Equal(t, pd.ClientMaxWindowBits, 9)
		assert.Equal(t, pd.ServerMaxWindowBits, 10)
		assert.True(t, pd.ServerContextTakeover)
		assert.True(t, pd.ClientContextTakeover)
	})
}

func newWindowBitsRequest(extensions string) *http.Request {
	var request = &http.Request{Header: http.Header{}, Method: http.MethodGet}
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Version", "13")
	request.Header.Set("Sec-WebSocket-Key", "3tTS/Y+YGaM7TTnPuafHng==")
	request.Header.Set("Sec-WebSocket-Extensions", extensions)
	return request
}

// 服务端响应必须符合客户端声明的窗口参数
// The server response must respect the window parameters offered by the client
func TestWindowBitsNegotiation(t *testing.T) {
	var cases = []struct {
		name       string
		serverBits int
		clientBits int
		offer      string
		response   string
	}{
		{"client bits not offered", 12, 12, "permessage-deflate", "permessage-deflate; server_max_window_bits=12"},
		{"client bits offered", 12, 12, "permessage-deflate; client_max_window_bits", "permessage-deflate; server_max_window_bits=12; client_max_window_bits=12"},
		{"client bits offered with value", 12, 12, "permessage-deflate; client_max_window_bits=15", "permessage-deflate; server_max_window_bits=12; client_max_window_bits=12"},
		{"client bits offered with smaller value", 12, 12, "permessage-deflate; client_max_window_bits=9", "permessage-deflate; server_max_window_bits=12"},
		{"client bits not limited", 15, 15, "permessage-deflate; client_max_window_bits", "permessage-deflate"},
		{"server bits equal", 12, 15, "permessage-deflate; server_max_window_bits=12", "permessage-deflate; server_max_window_bits=12"},
		{"server bits larger", 12, 15, "permessage-deflate; server_max_window_bits=15", "permessage-deflate; server_max_window_bits=12"},
		{"server bits offered as default", 15, 15, "permessage-deflate; server_max_window_bits=15", "permessage-deflate; server_max_window_bits=15"},
		{"server bits smaller", 12, 15, "permessage-deflate; server_max_window_bits=10", ""},
		{"server bits smaller than default", 15, 15, "permessage-deflate; server_max_window_bits=12", ""},
		{"first offer is used", 12, 12, "permessage-deflate; server_max_window_bits=15, permessage-deflate; server_max_window_bits=10; client_max_window_bits", "permessage-deflate; server_max_window_bits=12"},
		{"first offer is declined", 12, 12, "permessage-deflate; server_max_window_bits=10, permessage-deflate; client_max_window_bits", "permessage-deflate; server_max_window_bits=12; client_max_window_bits=12"},
		{"other extension", 12, 12, "other; server_max_window_bits=10; client_max_window_bits, permessage-deflate", "permessage-deflate; server_max_window_bits=12"},
		{"only another extension", 12, 12, "x-permessage-deflate", ""},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			var upgrader = NewUpgrader(new(BuiltinEventHandler), &ServerOption{PermessageDeflate: PermessageDeflate{
				Enabled:               true,
				ServerContextTakeover: true,
				ClientContextTakeover: true,
				ServerMaxWindowBits:   item.serverBits,
				ClientMaxWindowBits:   item.clientBits,
			}})
			s, c := net.Pipe()
			defer s.Close()
			defer c.Close()
			go upgrader.UpgradeFromConn(s, bufio.NewReader(s), newWindowBitsRequest(item.offer))

			resp, err := http.ReadResponse(bufio.NewReader(c), nil)
			if !assert.NoError(t, err) {
				return
			}
			assert.Equal(t, http.StatusSwitchingProtocols, resp.StatusCode)
			assert.Equal(t, item.response, resp.Header.Get("Sec-WebSocket-Extensions"))
		})
	}
}

// 未声明 client_max_window_bits 的客户端会使用 32KB 窗口, 服务端必须能够解压
// A client that did not offer client_max_window_bits uses a 32KB window, which the server must be able to decompress
func TestClientWindowNotOffered(t *testing.T) {
	const count = 10
	var serverHandler, clientHandler = new(webSocketMocker), new(webSocketMocker)
	serverHandler.onMessage = func(socket *Conn, message *Message) {
		_ = socket.WriteMessage(message.Opcode, message.Bytes())
	}
	var received = make(chan string, count)
	clientHandler.onMessage = func(socket *Conn, message *Message) { received <- message.Data.String() }

	var upgrader = NewUpgrader(serverHandler, &ServerOption{PermessageDeflate: PermessageDeflate{
		Enabled:               true,
		ServerContextTakeover: true,
		ClientContextTakeover: true,
	}})
	s, c := net.Pipe()
	defer s.Close()
	defer c.Close()
	go func() {
		if socket, err := upgrader.UpgradeFromConn(s, bufio.NewReader(s), newWindowBitsRequest("permessage-deflate")); err == nil {
			socket.ReadLoop()
		}
	}()

	var br = bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if !assert.NoError(t, err) {
		return
	}
	var clientOption = initClientOption(&ClientOption{})
	var pd = permessageNegotiation(resp.Header.Get("Sec-WebSocket-Extensions"))
	pd.Enabled, pd.Level, pd.PoolSize = true, defaultCompressLevel, 1
	pd.ClientMaxWindowBits = 15
	var client = serveWebSocket(false, clientOption.getConfig(), newSmap(), c, br, clientHandler, true, "", pd)
	client.cpsWindow.initialize(nil, pd.ClientMaxWindowBits)
	client.dpsWindow.initialize(nil, pd.ServerMaxWindowBits)
	go client.ReadLoop()

	// 重复的内容相距 20000 字节, 超出 4KB 窗口
	// The repeated content is 20000 bytes apart, beyond a 4KB window
	var payload = internal.AlphabetNumeric.Generate(20000)
	for i := 0; i < count; i++ {
		assert.NoError(t, client.WriteMessage(OpcodeText, payload))
		select {
		case message := <-received:
			assert.Equal(t, string(payload), message)
		case <-time.After(3 * time.Second):
			t.Fatalf("message %d was not echoed", i)
		}
	}
}

func TestPermessageNegotiation(t *testing.T) {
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
		assert.NoError(t, err)
		assert.Equal(t, client.cpsWindow.size, 1024)
		assert.Equal(t, client.dpsWindow.size, 1024)
		assert.Equal(t, client.pd.ServerContextTakeover, true)
		assert.Equal(t, client.pd.ClientContextTakeover, true)
	})

	t.Run("ok 2", func(t *testing.T) {
		var addr = ":" + nextPort()
		var server = NewServer(new(BuiltinEventHandler), &ServerOption{PermessageDeflate: PermessageDeflate{
			Enabled:               true,
			ServerContextTakeover: false,
			ClientContextTakeover: false,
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
		assert.NoError(t, err)
		assert.Equal(t, client.cpsWindow.size, 0)
		assert.Equal(t, client.dpsWindow.size, 0)
		assert.Equal(t, client.pd.ServerContextTakeover, false)
		assert.Equal(t, client.pd.ClientContextTakeover, false)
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
				ServerContextTakeover: false,
				ClientContextTakeover: false,
			},
		})
		assert.Equal(t, client.cpsWindow.size, 0)
		assert.Equal(t, client.dpsWindow.size, 0)
		assert.Equal(t, client.pd.ServerContextTakeover, false)
		assert.Equal(t, client.pd.ClientContextTakeover, false)
		assert.NoError(t, err)
	})

	t.Run("ok 4", func(t *testing.T) {
		var addr = ":" + nextPort()
		var serverHandler = &webSocketMocker{}
		serverHandler.onOpen = func(socket *Conn) {
			socket.WriteMessage(OpcodeText, internal.AlphabetNumeric.Generate(1024))
		}
		var server = NewServer(serverHandler, &ServerOption{PermessageDeflate: PermessageDeflate{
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
		assert.NoError(t, err)
		client.WriteMessage(OpcodeText, internal.AlphabetNumeric.Generate(1024))
	})

	t.Run("ok 5", func(t *testing.T) {
		var addr = ":" + nextPort()
		var serverHandler = &webSocketMocker{}
		serverHandler.onMessage = func(socket *Conn, message *Message) {
			println(message.Data.String())
		}
		var server = NewServer(serverHandler, &ServerOption{PermessageDeflate: PermessageDeflate{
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
				Threshold:             1,
			},
		})
		assert.NoError(t, err)
		_ = client.WriteString("he")
		assert.Equal(t, string(client.cpsWindow.dict), "he")
		_ = client.WriteString("llo")
		assert.Equal(t, string(client.cpsWindow.dict), "hello")
		_ = client.Writev(OpcodeText, []byte(", "), []byte("world!"))
		assert.Equal(t, string(client.cpsWindow.dict), "hello, world!")
	})

	t.Run("fail", func(t *testing.T) {
		var addr = ":" + nextPort()
		var serverHandler = &webSocketMocker{}
		var server = NewServer(serverHandler, &ServerOption{PermessageDeflate: PermessageDeflate{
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
				Threshold:             1,
			},
		})
		assert.NoError(t, err)
		client.config.CheckUtf8Enabled = true
		err = client.doWrite(OpcodeText, internal.Bytes([]byte{0xff, 0xff}))
		assert.Error(t, err)
	})
}

type writerTo struct{}

func (c *writerTo) CheckEncoding(enabled bool, opcode uint8) bool {
	return true
}

func (c *writerTo) Read(p []byte) (n int, err error) {
	return 0, errors.New("1")
}
