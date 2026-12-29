package gws

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/lxzan/gws/internal"
	"github.com/stretchr/testify/assert"
)

func testWrite(c *Conn, fin bool, opcode Opcode, payload []byte) error {
	var useCompress = c.pd.Enabled && opcode.isDataFrame() && len(payload) >= c.pd.Threshold
	if useCompress {
		var buf = bytes.NewBufferString("")
		err := c.deflater.Compress(internal.Bytes(payload), buf, c.cpsWindow.dict)
		if err != nil {
			return internal.NewError(internal.CloseInternalErr, err)
		}
		payload = buf.Bytes()
	}
	if len(payload) > c.config.WriteMaxPayloadSize {
		return internal.CloseMessageTooLarge
	}

	var header = frameHeader{}
	var n = len(payload)
	headerLength, maskBytes, _ := header.GenerateHeader(c.isServer, fin, useCompress, opcode, n, c.maskKeyGenerator)
	if !c.isServer {
		internal.MaskXOR(payload, maskBytes)
	}

	var buf = make(net.Buffers, 0, 2)
	buf = append(buf, header[:headerLength])
	if n > 0 {
		buf = append(buf, payload)
	}
	num, err := buf.WriteTo(c.conn)
	if err != nil {
		return err
	}
	if int(num) < headerLength+n {
		return io.ErrShortWrite
	}
	return nil
}

func TestWriteBigMessage(t *testing.T) {
	t.Run("", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{WriteMaxPayloadSize: 16}
		var clientOption = &ClientOption{}
		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()
		var err = server.WriteMessage(OpcodeText, internal.AlphabetNumeric.Generate(128))
		assert.Error(t, err)
	})

	t.Run("", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			WriteMaxPayloadSize: 16,
			PermessageDeflate:   PermessageDeflate{Enabled: true, Threshold: 1},
		}
		var clientOption = &ClientOption{
			PermessageDeflate: PermessageDeflate{Enabled: true},
		}
		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()
		var err = server.WriteMessage(OpcodeText, internal.AlphabetNumeric.Generate(128))
		assert.Error(t, err)
	})

	t.Run("", func(t *testing.T) {
		var wg = &sync.WaitGroup{}
		wg.Add(1)
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		serverHandler.onClose = func(socket *Conn, err error) {
			assert.True(t, errors.Is(err, internal.CloseMessageTooLarge))
			wg.Done()
		}
		var serverOption = &ServerOption{
			ReadMaxPayloadSize: 128,
			PermessageDeflate:  PermessageDeflate{Enabled: true, Threshold: 1},
		}
		var clientOption = &ClientOption{
			ReadMaxPayloadSize: 128 * 1024,
			PermessageDeflate:  PermessageDeflate{Enabled: true, Threshold: 1},
		}
		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var buf = bytes.NewBufferString("")
		for i := 0; i < 64*1024; i++ {
			buf.WriteString("a")
		}
		var err = client.WriteMessage(OpcodeText, buf.Bytes())
		assert.NoError(t, err)
		wg.Wait()
	})
}

func TestWriteClose(t *testing.T) {
	var as = assert.New(t)

	t.Run("", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{}
		var clientOption = &ClientOption{}

		var wg = sync.WaitGroup{}
		wg.Add(1)
		serverHandler.onClose = func(socket *Conn, err error) {
			as.Error(err)
			wg.Done()
		}
		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()
		server.WriteClose(1000, []byte("goodbye"))
		wg.Wait()
		var socket = &Conn{closed: 1, config: server.config}
		socket.WriteMessage(OpcodeText, nil)
		socket.WriteAsync(OpcodeText, nil, nil)
	})

	t.Run("", func(t *testing.T) {
		var pd = PermessageDeflate{
			Enabled: true,
		}
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: pd,
		}
		var clientOption = &ClientOption{
			PermessageDeflate: pd,
		}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		serverHandler.onClose = func(socket *Conn, err error) {
			if v, ok := err.(*CloseError); ok && string(v.Reason) == "goodbye" {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = client.WriteClose(1006, []byte("goodbye"))
		assert.NoError(t, err)
		err = client.WriteClose(1006, []byte("goodbye"))
		assert.True(t, errors.Is(err, ErrConnClosed))
		wg.Wait()
	})

	t.Run("", func(t *testing.T) {
		var pd = PermessageDeflate{
			Enabled: true,
		}
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: pd,
		}
		var clientOption = &ClientOption{
			PermessageDeflate: pd,
		}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		serverHandler.onClose = func(socket *Conn, err error) {
			if v, ok := err.(*CloseError); ok && len(v.Reason) == 123 {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = client.WriteClose(1006, internal.AlphabetNumeric.Generate(1024))
		assert.NoError(t, err)
		wg.Wait()
	})
}

func TestConn_WriteAsyncError(t *testing.T) {
	t.Run("write async", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{}
		var clientOption = &ClientOption{}
		server, _ := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		server.closed = 1
		server.WriteAsync(OpcodeText, nil, nil)
	})

	t.Run("", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{CheckUtf8Enabled: true}
		var clientOption = &ClientOption{}
		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go client.ReadLoop()
		server.WriteAsync(OpcodeText, flateTail, func(err error) {
			assert.Error(t, err)
		})
	})
}

func TestConn_WriteInvalidUTF8(t *testing.T) {
	var as = assert.New(t)
	var serverHandler = new(webSocketMocker)
	var clientHandler = new(webSocketMocker)
	var serverOption = &ServerOption{CheckUtf8Enabled: true}
	var clientOption = &ClientOption{}
	server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
	go server.ReadLoop()
	go client.ReadLoop()
	var payload = []byte{1, 2, 255}
	as.Error(server.WriteMessage(OpcodeText, payload))
}

func TestConn_WriteClose(t *testing.T) {
	var wg = sync.WaitGroup{}
	wg.Add(3)
	var serverHandler = new(webSocketMocker)
	var clientHandler = new(webSocketMocker)
	var serverOption = &ServerOption{CheckUtf8Enabled: true}
	var clientOption = &ClientOption{}
	server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
	clientHandler.onClose = func(socket *Conn, err error) {
		wg.Done()
	}
	clientHandler.onMessage = func(socket *Conn, message *Message) {
		wg.Done()
	}
	go server.ReadLoop()
	go client.ReadLoop()

	server.WriteMessage(OpcodeText, nil)
	server.WriteMessage(OpcodeText, []byte("hello"))
	server.WriteMessage(OpcodeCloseConnection, []byte{1})
	wg.Wait()
}

func TestNewBroadcaster(t *testing.T) {
	var as = assert.New(t)

	t.Run("", func(t *testing.T) {
		var handler = &broadcastHandler{sockets: &sync.Map{}, wg: &sync.WaitGroup{}}
		var addr = "127.0.0.1:" + nextPort()
		app := NewServer(new(BuiltinEventHandler), &ServerOption{
			PermessageDeflate: PermessageDeflate{Enabled: true},
		})

		app.OnRequest = func(netConn net.Conn, br *bufio.Reader, r *http.Request) {
			socket, err := app.GetUpgrader().UpgradeFromConn(netConn, br, r)
			if err != nil {
				return
			}
			handler.sockets.Store(socket, struct{}{})
			socket.ReadLoop()
		}
		go func() {
			if err := app.Run(addr); err != nil {
				as.NoError(err)
				return
			}
		}()

		time.Sleep(100 * time.Millisecond)

		var count = 100
		for i := 0; i < count; i++ {
			compress := i%2 == 0
			client, _, err := NewClient(handler, &ClientOption{
				Addr:              "ws://" + addr,
				PermessageDeflate: PermessageDeflate{Enabled: compress},
			})
			if err != nil {
				as.NoError(err)
				return
			}
			_ = client.WritePing(nil)
			go client.ReadLoop()
		}

		handler.wg.Add(count)
		var b = NewBroadcaster(OpcodeText, internal.AlphabetNumeric.Generate(1000))
		handler.sockets.Range(func(key, value any) bool {
			_ = b.Broadcast(key.(*Conn), nil)
			return true
		})
		b.Close()
		handler.wg.Wait()
	})

	t.Run("", func(t *testing.T) {
		var handler = &broadcastHandler{sockets: &sync.Map{}, wg: &sync.WaitGroup{}}
		var addr = "127.0.0.1:" + nextPort()
		app := NewServer(new(BuiltinEventHandler), &ServerOption{
			PermessageDeflate:   PermessageDeflate{Enabled: true},
			WriteMaxPayloadSize: 1000,
			Authorize: func(r *http.Request, session SessionStorage) bool {
				session.Store("name", 1)
				session.Store("name", 2)
				return true
			},
		})

		app.OnRequest = func(netConn net.Conn, br *bufio.Reader, r *http.Request) {
			socket, err := app.GetUpgrader().UpgradeFromConn(netConn, br, r)
			if err != nil {
				return
			}
			name, _ := socket.Session().Load("name")
			as.Equal(2, name)
			handler.sockets.Store(socket, struct{}{})
			socket.ReadLoop()
		}

		go func() {
			if err := app.Run(addr); err != nil {
				as.NoError(err)
				return
			}
		}()

		time.Sleep(100 * time.Millisecond)

		var count = 100
		for i := 0; i < count; i++ {
			compress := i%2 == 0
			client, _, err := NewClient(handler, &ClientOption{
				Addr:              "ws://" + addr,
				PermessageDeflate: PermessageDeflate{Enabled: compress},
			})
			if err != nil {
				as.NoError(err)
				return
			}
			go client.ReadLoop()
		}

		var b = NewBroadcaster(OpcodeText, testdata)
		handler.sockets.Range(func(key, value any) bool {
			if err := b.Broadcast(key.(*Conn), nil); err == nil {
				handler.wg.Add(1)
			}
			return true
		})
		time.Sleep(500 * time.Millisecond)
		b.Close()
		handler.wg.Wait()
	})

	t.Run("conn closed", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{}
		var clientOption = &ClientOption{}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		serverHandler.onClose = func(socket *Conn, err error) {
			as.Error(err)
			wg.Done()
		}
		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		server.WriteClose(0, nil)
		var broadcaster = NewBroadcaster(OpcodeText, internal.AlphabetNumeric.Generate(16))
		_ = broadcaster.Broadcast(server, nil)
		wg.Wait()
	})
}

// 客户端连接生成广播帧时会使用掩码生成器, 必须持有 Conn.mu,
// 否则与同一连接上的其它写操作并发时会数据竞争.
// A client connection uses its mask key generator while generating a broadcast frame, so it
// must hold Conn.mu, otherwise it races with other writes on the same connection.
func TestBroadcaster_GeneratesUnderConnLock(t *testing.T) {
	var conn = &Conn{
		conn:             &benchConn{},
		config:           initClientOption(nil).getConfig(),
		maskKeyGenerator: internal.NewMaskKeyGenerator(),
		writeQueue:       workerQueue{maxConcurrency: 1},
	}
	var broadcaster = NewBroadcaster(OpcodeText, []byte("hello"))

	conn.mu.Lock()
	var done = make(chan error, 1)
	go func() { done <- broadcaster.Broadcast(conn, nil) }()

	select {
	case err := <-done:
		conn.mu.Unlock()
		t.Fatalf("Broadcast generated the frame without holding Conn.mu: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	conn.mu.Unlock()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("Broadcast did not return after the lock was released")
	}
	_ = broadcaster.Close()
}

func TestBroadcaster_ServerDoesNotBlockOnConnLock(t *testing.T) {
	// 服务端生成广播帧时不读写连接的压缩字典和掩码生成器, 因此不应获取 Conn.mu:
	// 否则某条慢连接正在写(长期持有 mu)时, sync.Once 会让整个广播被它阻塞.
	// Server connections do not touch the connection dictionary or mask key generator while
	// generating a broadcast frame, so they must not take Conn.mu: otherwise a slow write on
	// one connection would block the whole broadcast through sync.Once.
	var conn = &Conn{
		isServer:   true,
		conn:       &benchConn{},
		config:     initServerOption(nil).getConfig(),
		writeQueue: workerQueue{maxConcurrency: 1},
	}
	var broadcaster = NewBroadcaster(OpcodeText, []byte("hello"))

	conn.mu.Lock()
	var done = make(chan error, 1)
	go func() { done <- broadcaster.Broadcast(conn, nil) }()

	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(time.Second):
		conn.mu.Unlock()
		t.Fatal("Broadcast blocked on Conn.mu for a server connection")
	}
	conn.mu.Unlock()
	_ = broadcaster.Close()
}

func TestBroadcaster_BroadcastCallback(t *testing.T) {
	t.Run("write succeeds", func(t *testing.T) {
		clientHandler := new(webSocketMocker)
		server, client := newPeer(new(webSocketMocker), nil, clientHandler, nil)
		clientHandler.onMessage = func(socket *Conn, message *Message) {
			message.Close()
		}
		t.Cleanup(func() {
			_ = server.NetConn().Close()
			_ = client.NetConn().Close()
		})
		go client.ReadLoop()

		writeCompleted := make(chan error, 1)
		payload := []byte("broadcast payload")
		broadcaster := NewBroadcaster(OpcodeText, payload)
		assert.NoError(t, broadcaster.Broadcast(server, func(err error) {
			writeCompleted <- err
		}))
		broadcaster.Close()

		select {
		case err := <-writeCompleted:
			assert.NoError(t, err)
		case <-time.After(time.Second):
			t.Fatal("broadcast callback was not invoked")
		}
	})

	t.Run("write fails", func(t *testing.T) {
		server, client := newPeer(new(webSocketMocker), nil, new(webSocketMocker), nil)
		t.Cleanup(func() {
			_ = server.NetConn().Close()
			_ = client.NetConn().Close()
		})
		assert.NoError(t, server.NetConn().Close())
		writeCompleted := make(chan error, 1)
		broadcaster := NewBroadcaster(OpcodeText, []byte("broadcast payload"))

		assert.NoError(t, broadcaster.Broadcast(server, func(err error) {
			writeCompleted <- err
		}))
		broadcaster.Close()
		select {
		case err := <-writeCompleted:
			assert.Error(t, err)
		case <-time.After(time.Second):
			t.Fatal("broadcast callback was not invoked")
		}
	})
}

type broadcastHandler struct {
	BuiltinEventHandler
	wg      *sync.WaitGroup
	sockets *sync.Map
}

func (b broadcastHandler) OnMessage(socket *Conn, message *Message) {
	defer message.Close()
	b.wg.Done()
}

func TestRecovery(t *testing.T) {
	var as = assert.New(t)
	var serverHandler = new(webSocketMocker)
	var clientHandler = new(webSocketMocker)
	var serverOption = &ServerOption{Recovery: Recovery}
	var clientOption = &ClientOption{}
	serverHandler.onMessage = func(socket *Conn, message *Message) {
		var m map[string]uint8
		m[""] = 1
	}
	server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
	go server.ReadLoop()
	go client.ReadLoop()
	as.NoError(client.WriteString("hi"))
	time.Sleep(100 * time.Millisecond)
}

func TestConn_Writev(t *testing.T) {
	t.Run("", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{}
		var clientOption = &ClientOption{}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		serverHandler.onMessage = func(socket *Conn, message *Message) {
			if bytes.Equal(message.Bytes(), []byte("hello, world!")) {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = client.Writev(OpcodeText, [][]byte{
			[]byte("he"),
			[]byte("llo"),
			[]byte(", world!"),
		}...)
		assert.NoError(t, err)
		wg.Wait()
	})

	t.Run("", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{}
		var clientOption = &ClientOption{}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		serverHandler.onMessage = func(socket *Conn, message *Message) {
			if bytes.Equal(message.Bytes(), []byte("hello, world!")) {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		client.WritevAsync(OpcodeText, [][]byte{
			[]byte("he"),
			[]byte("llo"),
			[]byte(", world!"),
		}, func(err error) {
			assert.NoError(t, err)
		})
		wg.Wait()
	})

	t.Run("", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: PermessageDeflate{
				Enabled:               true,
				ServerContextTakeover: true,
				ClientContextTakeover: true,
				Threshold:             1,
			},
		}
		var clientOption = &ClientOption{
			PermessageDeflate: PermessageDeflate{
				Enabled:               true,
				ServerContextTakeover: true,
				ClientContextTakeover: true,
				Threshold:             1,
			},
		}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		serverHandler.onMessage = func(socket *Conn, message *Message) {
			if bytes.Equal(message.Bytes(), []byte("hello, world!")) {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = client.Writev(OpcodeText, [][]byte{
			[]byte("he"),
			[]byte("llo"),
			[]byte(", world!"),
		}...)
		assert.NoError(t, err)
		wg.Wait()
	})

	t.Run("", func(t *testing.T) {
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: PermessageDeflate{
				Enabled:               true,
				ServerContextTakeover: true,
				ClientContextTakeover: true,
				Threshold:             1,
			},
		}
		var clientOption = &ClientOption{
			CheckUtf8Enabled: true,
			PermessageDeflate: PermessageDeflate{
				Enabled:               true,
				ServerContextTakeover: true,
				ClientContextTakeover: true,
				Threshold:             1,
			},
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = client.Writev(OpcodeText, [][]byte{
			[]byte("山高月小"),
			[]byte("水落石出")[2:],
		}...)
		assert.NoError(t, err)
	})
}

func TestConn_Async(t *testing.T) {
	var conn = &Conn{writeQueue: workerQueue{maxConcurrency: 1}}
	var wg = sync.WaitGroup{}
	wg.Add(100)
	var arr1, arr2 []int64
	var mu = &sync.Mutex{}
	for i := 1; i <= 100; i++ {
		var x = int64(i)
		arr1 = append(arr1, x)
		conn.Async(func() {
			mu.Lock()
			arr2 = append(arr2, x)
			mu.Unlock()
			wg.Done()
		})
	}
	wg.Wait()
	assert.True(t, internal.IsSameSlice(arr1, arr2))
}

func TestConn_SplitReaderFillsSegment(t *testing.T) {
	var content = bytes.Repeat([]byte{1}, segmentSize+3)
	var reader = &fixedChunkReader{data: content, size: 7}
	var sizes []int
	var eofs []bool

	err := new(Conn).splitReader(reader, func(index int, eof bool, p []byte) error {
		sizes = append(sizes, len(p))
		eofs = append(eofs, eof)
		return nil
	})

	assert.NoError(t, err)
	assert.Equal(t, []int{segmentSize, 3}, sizes)
	assert.Equal(t, []bool{false, true}, eofs)
}

type fixedChunkReader struct {
	data []byte
	size int
}

func (c *fixedChunkReader) Read(p []byte) (int, error) {
	if len(c.data) == 0 {
		return 0, io.EOF
	}
	if len(p) > c.size {
		p = p[:c.size]
	}
	if len(p) > len(c.data) {
		p = p[:len(c.data)]
	}
	n := copy(p, c.data)
	c.data = c.data[n:]
	return n, nil
}

func TestConn_WriteFile(t *testing.T) {
	t.Run("context_take_over 1", func(t *testing.T) {
		var pd = PermessageDeflate{
			Enabled:               true,
			ServerContextTakeover: true,
			ClientContextTakeover: true,
			Threshold:             1,
		}
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: pd,
		}
		var clientOption = &ClientOption{
			PermessageDeflate: pd,
		}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		var content = internal.AlphabetNumeric.Generate(512 * 1024)
		clientHandler.onMessage = func(socket *Conn, message *Message) {
			if bytes.Equal(message.Bytes(), content) {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = server.WriteFile(OpcodeBinary, bytes.NewReader(content))
		assert.NoError(t, err)
		wg.Wait()
	})

	t.Run("context_take_over 2", func(t *testing.T) {
		var pd = PermessageDeflate{
			Enabled:               true,
			ServerContextTakeover: true,
			ClientContextTakeover: true,
			ServerMaxWindowBits:   15,
			ClientMaxWindowBits:   15,
			Threshold:             1,
		}
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: pd,
		}
		var clientOption = &ClientOption{
			PermessageDeflate: pd,
		}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		var content = internal.AlphabetNumeric.Generate(512 * 1024)
		clientHandler.onMessage = func(socket *Conn, message *Message) {
			if bytes.Equal(message.Bytes(), content) {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = server.WriteFile(OpcodeBinary, bytes.NewReader(content))
		assert.NoError(t, err)
		wg.Wait()
	})

	t.Run("context_take_over 3", func(t *testing.T) {
		var pd = PermessageDeflate{
			Enabled:               true,
			ServerContextTakeover: true,
			ClientContextTakeover: true,
			ServerMaxWindowBits:   15,
			ClientMaxWindowBits:   15,
			Threshold:             1,
		}
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: pd,
		}
		var clientOption = &ClientOption{
			PermessageDeflate: pd,
		}
		var count = 1000
		var wg = &sync.WaitGroup{}
		wg.Add(count)

		clientHandler.onMessage = func(socket *Conn, message *Message) {
			wg.Done()
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		for i := 0; i < count; i++ {
			var length = 128*1024 + internal.AlphabetNumeric.Intn(10)
			var content = internal.AlphabetNumeric.Generate(length)
			var err = server.WriteFile(OpcodeBinary, bytes.NewReader(content))
			assert.NoError(t, err)
		}
		wg.Wait()
	})

	t.Run("no_context_take_over", func(t *testing.T) {
		var pd = PermessageDeflate{
			Enabled:               true,
			ServerContextTakeover: false,
			ClientContextTakeover: false,
			Threshold:             1,
		}
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: pd,
		}
		var clientOption = &ClientOption{
			PermessageDeflate: pd,
		}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		var content = internal.AlphabetNumeric.Generate(512 * 1024)
		serverHandler.onMessage = func(socket *Conn, message *Message) {
			if bytes.Equal(message.Bytes(), content) {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = client.WriteFile(OpcodeBinary, bytes.NewReader(content))
		assert.NoError(t, err)
		wg.Wait()
	})

	t.Run("no_compress", func(t *testing.T) {
		var pd = PermessageDeflate{
			Enabled: false,
		}
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: pd,
		}
		var clientOption = &ClientOption{
			PermessageDeflate: pd,
		}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		var content = internal.AlphabetNumeric.Generate(512 * 1024)
		serverHandler.onMessage = func(socket *Conn, message *Message) {
			if bytes.Equal(message.Bytes(), content) {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = client.WriteFile(OpcodeBinary, bytes.NewReader(content))
		assert.NoError(t, err)
		wg.Wait()
	})

	t.Run("close 1", func(t *testing.T) {
		var pd = PermessageDeflate{
			Enabled: false,
		}
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: pd,
		}
		var clientOption = &ClientOption{
			PermessageDeflate: pd,
		}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		var content = internal.AlphabetNumeric.Generate(512 * 1024)
		serverHandler.onClose = func(socket *Conn, err error) {
			if ev, ok := err.(*CloseError); ok && ev.Code == 1000 {
				wg.Done()
			}
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		client.WriteClose(1000, nil)
		var err = client.WriteFile(OpcodeBinary, bytes.NewReader(content))
		assert.Error(t, err)
		wg.Wait()
	})

	t.Run("msg too big", func(t *testing.T) {
		var pd = PermessageDeflate{
			Enabled: false,
		}
		var serverHandler = new(webSocketMocker)
		var clientHandler = new(webSocketMocker)
		var serverOption = &ServerOption{
			PermessageDeflate: pd,
		}
		var clientOption = &ClientOption{
			PermessageDeflate:   pd,
			WriteMaxPayloadSize: 1024,
		}
		var wg = &sync.WaitGroup{}
		wg.Add(1)

		var content = internal.AlphabetNumeric.Generate(512 * 1024)
		clientHandler.onClose = func(socket *Conn, err error) {
			wg.Done()
		}

		server, client := newPeer(serverHandler, serverOption, clientHandler, clientOption)
		go server.ReadLoop()
		go client.ReadLoop()

		var err = client.WriteFile(OpcodeBinary, bytes.NewReader(content))
		assert.Error(t, err)
		wg.Wait()
	})

	t.Run("", func(t *testing.T) {
		deflater := newBigDeflater(true, PermessageDeflate{
			Enabled:             true,
			ServerMaxWindowBits: 12,
			ClientMaxWindowBits: 12,
		})
		var fw = &flateWriter{cb: func(index int, eof bool, p []byte) error {
			return nil
		}}
		var reader = &readerWrapper{r: new(writerTo), sw: new(slideWindow)}
		err := deflater.Compress(reader, fw, nil)
		assert.Error(t, err)
	})

	t.Run("", func(t *testing.T) {
		deflater := newBigDeflater(true, PermessageDeflate{
			Enabled:             true,
			ServerMaxWindowBits: 12,
			ClientMaxWindowBits: 12,
		})
		var fw = &flateWriter{cb: func(index int, eof bool, p []byte) error {
			return errors.New("2")
		}}
		var reader = &readerWrapper{r: new(writerTo), sw: new(slideWindow)}
		err := deflater.Compress(reader, fw, nil)
		assert.Error(t, err)
	})

	t.Run("", func(t *testing.T) {
		var fw = &flateWriter{
			cb: func(index int, eof bool, p []byte) error {
				return nil
			},
			buffers: []*bytes.Buffer{
				bytes.NewBufferString("he"),
				bytes.NewBufferString("llo"),
			},
		}
		var err = fw.Flush()
		assert.NoError(t, err)
	})
}

func newTakeoverPeer(t *testing.T, serverHandler, clientHandler Event) (server, client *Conn) {
	var pd = PermessageDeflate{Enabled: true, ServerContextTakeover: true, ClientContextTakeover: true}
	var upgrader = NewUpgrader(serverHandler, &ServerOption{PermessageDeflate: pd})
	return newDeflatePeer(t, upgrader, clientHandler, pd)
}

func newDeflatePeer(t *testing.T, upgrader *Upgrader, clientHandler Event, pd PermessageDeflate) (server, client *Conn) {
	var s, c = net.Pipe()
	var ch = make(chan *Conn, 1)
	go func() {
		var br = bufio.NewReader(s)
		r, err := http.ReadRequest(br)
		if err != nil {
			ch <- nil
			return
		}
		socket, _ := upgrader.UpgradeFromConn(s, br, r)
		ch <- socket
	}()
	client, _, err := NewClientFromConn(clientHandler, &ClientOption{
		RequestHeader:     http.Header{"Host": []string{"localhost"}},
		PermessageDeflate: pd,
	}, c)
	assert.NoError(t, err)
	server = <-ch
	assert.NotNil(t, server)
	return server, client
}

func TestConn_ControlFrameCompressWindow(t *testing.T) {
	var msg = `{"type":"price_update","symbol":"BTC-USD","bid":"97123.10","ask":"97124.55","volume":"1834.221","exchange":"example","sequence":1048576}`
	var cases = []struct {
		name    string
		control func(socket *Conn) error
	}{
		{"none", func(socket *Conn) error { return nil }},
		{"ping", func(socket *Conn) error { return socket.WritePing([]byte("0123456789")) }},
		{"pong", func(socket *Conn) error { return socket.WritePong([]byte("0123456789")) }},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			var as = assert.New(t)
			var serverHandler = new(webSocketMocker)
			var clientHandler = new(webSocketMocker)
			var received = make(chan string, 2)
			var closed = make(chan error, 1)
			clientHandler.onMessage = func(socket *Conn, message *Message) {
				received <- message.Data.String()
			}
			clientHandler.onClose = func(socket *Conn, err error) {
				closed <- err
			}
			server, client := newTakeoverPeer(t, serverHandler, clientHandler)
			go server.ReadLoop()
			go client.ReadLoop()

			as.NoError(server.WriteMessage(OpcodeBinary, []byte(msg)))
			as.NoError(item.control(server))
			as.NoError(server.WriteString(msg))
			for i := 0; i < 2; i++ {
				select {
				case s := <-received:
					as.Equal(msg, s)
				case err := <-closed:
					as.FailNow("connection closed", "%v", err)
				case <-time.After(time.Second):
					as.FailNow("timeout")
				}
			}
			as.Equal(client.dpsWindow.dict, server.cpsWindow.dict)
			_ = server.NetConn().Close()
		})
	}
}

// 广播控制帧走的是 Broadcaster.writeFrame, 同样不能写入压缩窗口,
// 否则窗口内容与对端的解压窗口不一致.
// Control frames sent through Broadcaster must not enter the compression window either,
// otherwise the window desynchronizes from the peer's decompression window.
func TestBroadcaster_ControlFrameCompressWindow(t *testing.T) {
	var cases = []struct {
		name   string
		opcode Opcode
	}{
		{"ping", OpcodePing},
		{"pong", OpcodePong},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			var as = assert.New(t)
			server, client := newTakeoverPeer(t, new(webSocketMocker), new(webSocketMocker))
			t.Cleanup(func() {
				_ = server.NetConn().Close()
				_ = client.NetConn().Close()
			})
			go client.ReadLoop()

			var done = make(chan error, 1)
			var broadcaster = NewBroadcaster(item.opcode, []byte("0123456789"))
			as.NoError(broadcaster.Broadcast(server, func(err error) { done <- err }))
			broadcaster.Close()
			select {
			case err := <-done:
				as.NoError(err)
			case <-time.After(time.Second):
				as.FailNow("broadcast callback was not invoked")
			}

			// 控制帧不参与压缩, 不应出现在压缩窗口中
			as.Empty(server.cpsWindow.dict)
			as.True(server.cpsWindow.enabled)
		})
	}
}

func TestBroadcaster_CompressWindow(t *testing.T) {
	// Shorter than the default threshold, so a socket without context takeover sends it uncompressed
	var msg = `{"type":"price_update","symbol":"BTC-USD","bid":"97123.10","ask":"97124.55","volume":"1834.221","exchange":"example","sequence":1048576}`
	var takeover = PermessageDeflate{Enabled: true, ServerContextTakeover: true, ClientContextTakeover: true}
	var cases = []struct {
		name       string
		plainFirst bool
	}{
		{"uncompressed frame", true},
		{"compressed frame", false},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			var as = assert.New(t)
			var upgrader = NewUpgrader(new(webSocketMocker), &ServerOption{PermessageDeflate: takeover})
			var received = make(chan string, 2)
			var closed = make(chan error, 1)
			var clientHandler = new(webSocketMocker)
			clientHandler.onMessage = func(socket *Conn, message *Message) {
				received <- message.Data.String()
			}
			clientHandler.onClose = func(socket *Conn, err error) {
				closed <- err
			}
			plainServer, plainClient := newDeflatePeer(t, upgrader, new(webSocketMocker), PermessageDeflate{Enabled: true})
			server, client := newDeflatePeer(t, upgrader, clientHandler, takeover)
			go plainServer.ReadLoop()
			go plainClient.ReadLoop()
			go server.ReadLoop()
			go client.ReadLoop()

			var b = NewBroadcaster(OpcodeText, []byte(msg))
			var done = make(chan error, 2)
			var sockets = []*Conn{server, plainServer}
			if item.plainFirst {
				sockets = []*Conn{plainServer, server}
			}
			for _, socket := range sockets {
				as.NoError(b.Broadcast(socket, func(err error) { done <- err }))
			}
			for i := 0; i < 2; i++ {
				as.NoError(<-done)
			}
			as.NoError(server.WriteString(msg))
			for i := 0; i < 2; i++ {
				select {
				case s := <-received:
					as.Equal(msg, s)
				case err := <-closed:
					as.FailNow("connection closed", "%v", err)
				case <-time.After(time.Second):
					as.FailNow("timeout")
				}
			}
			as.Equal(client.dpsWindow.dict, server.cpsWindow.dict)
			_ = b.Close()
			_ = server.NetConn().Close()
			_ = plainServer.NetConn().Close()
		})
	}
}

// 连接关闭时仍有写操作在进行
// Writes are still in progress while the connection closes
func TestConn_CloseDuringWrite(t *testing.T) {
	var pd = PermessageDeflate{Enabled: true, ServerContextTakeover: true, ClientContextTakeover: true, Threshold: 1}
	var payload = bytes.Repeat([]byte("ab"), 300)
	for i := 0; i < 200; i++ {
		server, client := newPeer(new(BuiltinEventHandler), &ServerOption{PermessageDeflate: pd}, new(BuiltinEventHandler), &ClientOption{PermessageDeflate: pd})
		var wg sync.WaitGroup
		wg.Add(3)
		go func() { defer wg.Done(); server.ReadLoop() }()
		go func() { defer wg.Done(); client.ReadLoop() }()
		go func() {
			defer wg.Done()
			for server.WriteMessage(OpcodeText, payload) == nil {
			}
		}()
		time.Sleep(time.Duration(i) * time.Microsecond)
		go func() { _ = server.WriteClose(1000, nil) }()
		_ = client.NetConn().Close()
		wg.Wait()
	}
}
