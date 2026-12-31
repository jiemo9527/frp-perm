package proxy

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fatedier/frp/internal/adbport"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
	"github.com/fatedier/frp/pkg/util/xlog"
)

func adbPacket(cmd, arg0, arg1 uint32, body string) []byte {
	var sum uint32
	for _, b := range []byte(body) {
		sum += uint32(b)
	}
	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, [6]uint32{cmd, arg0, arg1, uint32(len(body)), sum, ^cmd})
	buf.WriteString(body)
	return buf.Bytes()
}

var (
	hostHello  = adbPacket(0x4e584e43, 0x01000001, 1<<20, "host::features=shell_v2,cmd,sendrecv_v2,delayed_ack")
	tlsRequest = adbPacket(0x534c5453, 0x01000000, 0, "")
)

func adbWork(t *testing.T, name string, port int) net.Conn {
	t.Helper()
	b := &v1.ProxyBaseConfig{Name: name, Type: "stcp"}
	b.LocalIP, b.LocalPort = "127.0.0.1", port
	p := &BaseProxy{baseCfg: b, xl: xlog.New()}
	a, c := net.Pipe()
	t.Cleanup(func() { c.Close(); a.Close() })
	require.NoError(t, c.SetDeadline(time.Now().Add(5*time.Second)))
	go p.HandleTCPWorkConnection(a, &msg.StartWorkConn{}, nil)
	return c
}

func useADB(port int) { adbport.Local.Follow(strings.NewReader(fmt.Sprintln(port))) }

func readADB(c net.Conn, want []byte) bool {
	got := make([]byte, len(want))
	_, err := io.ReadFull(c, got)
	return err == nil && bytes.Equal(got, want)
}

func TestAdbLocalPortSwitch(t *testing.T) {
	listen := func(marker byte) int {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				c.SetDeadline(time.Now().Add(3 * time.Second))
				if marker == 'F' {
					_, _ = c.Write([]byte{marker})
				} else if readADB(c, hostHello) {
					c.Write(tlsRequest)
					if readADB(c, tlsRequest) && readADB(c, []byte("\x16\x03\x01client")) {
						c.Write([]byte{0x16, 0x03, 0x03, marker})
					}
				}
				c.Close()
			}
		}()
		return l.Addr().(*net.TCPAddr).Port
	}
	fixed, p1, p2 := listen('F'), listen('A'), listen('B')
	dial := func(name string) byte {
		c := adbWork(t, name, fixed)
		defer c.Close()
		var v [1]byte
		n, err := c.Read(v[:])
		if n == 0 {
			require.ErrorContains(t, err, "EOF")
		}
		return v[0]
	}
	tunnel := func() byte {
		c := adbWork(t, "wadb", fixed)
		defer c.Close()
		_, err := c.Write(hostHello)
		require.NoError(t, err)
		require.True(t, readADB(c, tlsRequest))
		_, err = c.Write(append(bytes.Clone(tlsRequest), []byte("\x16\x03\x01client")...))
		require.NoError(t, err)
		var reply [4]byte
		_, err = io.ReadFull(c, reply[:])
		require.NoError(t, err)
		require.Equal(t, []byte{0x16, 0x03, 0x03}, reply[:3])
		return reply[3]
	}
	require.Equal(t, byte('F'), dial("wadb"))
	adbport.Local.Enable("wadb")
	defer adbport.Local.Enable("")
	useADB(0)
	require.Zero(t, dial("wadb"))
	useADB(p1)
	require.Equal(t, byte('A'), tunnel())
	useADB(p2)
	require.Equal(t, byte('B'), tunnel())
	require.Equal(t, byte('F'), dial("other"))
	useADB(0)
	require.Zero(t, dial("wadb"))
}

func adbLoopback(t *testing.T) (int, func(*testing.T) (net.Conn, net.Conn)) {
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	port := l.Addr().(*net.TCPAddr).Port
	adbport.Local.Enable("wadb")
	t.Cleanup(func() { adbport.Local.Enable("") })
	useADB(port)
	return port, func(t *testing.T) (net.Conn, net.Conn) {
		c := adbWork(t, "wadb", port)
		require.NoError(t, l.SetDeadline(time.Now().Add(3*time.Second)))
		dst, err := l.AcceptTCP()
		require.NoError(t, err)
		t.Cleanup(func() { dst.Close() })
		require.NoError(t, dst.SetDeadline(time.Now().Add(4*time.Second)))
		return c, dst
	}
}

// Inject application bytes in the same write as CNXN to catch any read-ahead or early Join.
func TestAdbReusedPort(t *testing.T) {
	port, connect := adbLoopback(t)
	corrupt := func(packet []byte, offset int) []byte {
		changed := bytes.Clone(packet)
		changed[offset] ^= 1
		return changed
	}
	for _, tc := range []struct {
		name         string
		hello, reply []byte
		stale        bool
	}{
		{"wrong protocol", []byte("GET / HTTP/1.0\r\n\r\n"), nil, false},
		{"forged features", adbPacket(0x4e584e43, 0x01000001, 1<<20, "host::features=shell_v2,private_message"), nil, false},
		{"bad magic", corrupt(hostHello, 20), nil, false},
		{"bad checksum", corrupt(hostHello, 16), nil, false},
		{"version", corrupt(hostHello, 6), nil, false},
		{"maxdata", corrupt(hostHello, 8), nil, false},
		{"oversized length", corrupt(hostHello, 15), nil, false},
		{"embedded NUL", adbPacket(0x4e584e43, 0x01000001, 1<<20, "host::\x00hidden"), nil, false},
		{"device", adbPacket(0x4e584e43, 0x01000001, 1<<20, "device::"), nil, false},
		{"repeated feature", adbPacket(0x4e584e43, 0x01000001, 1<<20, "host::features=cmd,cmd"), nil, false},
		{"STLS magic", hostHello, corrupt(tlsRequest, 20), false},
		{"STLS length", hostHello, corrupt(tlsRequest, 12), false},
		{"STLS checksum", hostHello, corrupt(tlsRequest, 16), false},
		{"other listener", hostHello, []byte("HTTP/1.1 200 OK\r\n\r\nextra"), false},
		{"malformed STLS", hostHello, adbPacket(0x534c5453, 0x01000000, 1, ""), false},
		{"lost then rediscovered", hostHello, tlsRequest, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, dst := connect(t)
			go func() { c.Write(append(bytes.Clone(tc.hello), []byte("PRIVATE-APPLICATION-DATA")...)) }()
			if tc.reply != nil {
				require.True(t, readADB(dst, hostHello))
				if tc.stale {
					useADB(0)
					useADB(port)
				}
				_, err := dst.Write(tc.reply)
				require.NoError(t, err)
			}
			// Peer must close both directions; a timeout is not a rejection.
			var leaked [1]byte
			n, err := dst.Read(leaked[:])
			require.Zero(t, n, "leaked bytes to local listener")
			require.ErrorIs(t, err, io.EOF)
			got, err := io.ReadAll(c)
			require.Empty(t, got, "relayed unverified reply")
			require.NoError(t, err)
		})
	}
}

// Keep the route unchanged across connections: a previous valid STLS is not
// authority for a later listener on the very same port.
func TestAdbSocketIdentity(t *testing.T) {
	_, connect := adbLoopback(t)
	for _, banner := range []string{"host::\x00", "host::features=", "host::features=cmd,shell_v2;\x00"} {
		t.Run(banner, func(t *testing.T) {
			c, dst := connect(t)
			hello := adbPacket(0x4e584e43, 0x01000001, 1<<20, banner)
			clear(hello[16:20]) // A_VERSION_SKIP_CHECKSUM
			for _, part := range [][]byte{hello[:7], hello[7:25], hello[25:]} {
				_, err := c.Write(part)
				require.NoError(t, err)
			}
			require.True(t, readADB(dst, hello))
			_, err := dst.Write(tlsRequest[:9])
			require.NoError(t, err)
			_, err = dst.Write(tlsRequest[9:])
			require.NoError(t, err)
			require.True(t, readADB(c, tlsRequest))
		})
	}
	t.Run("silent replacement", func(t *testing.T) {
		c, dst := connect(t)
		go func() { c.Write(append(bytes.Clone(hostHello), []byte("PRIVATE")...)) }()
		require.True(t, readADB(dst, hostHello))
		var b [1]byte
		n, err := dst.Read(b[:])
		require.Zero(t, n)
		require.ErrorIs(t, err, io.EOF)
		n, err = c.Read(b[:])
		require.Zero(t, n)
		require.ErrorIs(t, err, io.EOF)
	})
}

func TestAdbPartialHelloTimeout(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the host handshake deadline")
	}
	_, connect := adbLoopback(t)
	c, dst := connect(t)
	deadline := time.Now().Add(8 * time.Second)
	require.NoError(t, c.SetDeadline(deadline))
	require.NoError(t, dst.SetDeadline(deadline))
	_, err := c.Write(hostHello[:len(hostHello)-1])
	require.NoError(t, err)
	for _, peer := range []net.Conn{dst, c} {
		var b [1]byte
		n, err := peer.Read(b[:])
		require.Zero(t, n)
		require.ErrorIs(t, err, io.EOF)
	}
}

// A slow first socket cannot authorize a concurrent connection, nor survive
// a discovery loss while it is still awaiting STLS.
func TestAdbConcurrentHandshake(t *testing.T) {
	_, connect := adbLoopback(t)
	first, old := connect(t)
	_, err := first.Write(hostHello)
	require.NoError(t, err)
	require.True(t, readADB(old, hostHello))
	second, current := connect(t)
	_, err = second.Write(hostHello)
	require.NoError(t, err)
	require.True(t, readADB(current, hostHello))
	_, err = current.Write(tlsRequest)
	require.NoError(t, err)
	require.True(t, readADB(second, tlsRequest))
	useADB(0)
	_, err = old.Write(tlsRequest)
	require.NoError(t, err)
	got, err := io.ReadAll(first)
	require.Empty(t, got)
	require.NoError(t, err)
}
