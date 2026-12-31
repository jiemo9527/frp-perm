package client

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fatedier/frp/internal/adbport"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
)

func TestDynamicHealth(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	p := l.Addr().(*net.TCPAddr).Port
	input := &msg.ManagedConfig{Publish: []msg.ManagedPublish{{Name: "wadb", Type: "stcp", Port: p, Secret: "test"}, {Name: "web", Type: "stcp", Port: p, Secret: "test"}}}
	proxies, _, err := managedConfigs(&v1.ClientCommonConfig{}, input)
	require.NoError(t, err)
	s := &managedSnapshot{proxies: proxies}
	adbport.Local.Enable("wadb")
	defer adbport.Local.Enable("")
	probe := func(want string) {
		t.Helper()
		status := probeManaged(t.Context(), s)
		require.Equal(t, want, status["wadb"])
		require.Equal(t, "ok", status["web"])
	}
	route := strconv.Itoa(p) + "\n"
	const (
		valid int32 = iota
		badVersion
		httpListener
		rediscovered
	)
	var mode atomic.Int32
	// The fixed TCP check opens and closes a separate connection without data.
	var want bytes.Buffer
	banner := "host::\x00"
	require.NoError(t, binary.Write(&want, binary.LittleEndian, [6]uint32{0x4e584e43, 0x01000001, 1 << 20, 7, 562, 0xb1a7b1bc}))
	want.WriteString(banner)
	done := make(chan struct{})
	defer func() { l.Close(); <-done }()
	go func() {
		defer close(done)
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.SetDeadline(time.Now().Add(2 * time.Second))
			got := make([]byte, want.Len())
			if _, err := io.ReadFull(c, got); err == nil && bytes.Equal(got, want.Bytes()) {
				reply := [6]uint32{0x534c5453, 0x01000000, 0, 0, 0, 0xacb3abac}
				switch mode.Load() {
				case badVersion:
					reply[1] = 0 // Not an ADB TLS listener, despite the command and magic.
				case httpListener:
					c.Write([]byte("HTTP/1.1 200 OK\r\n\r\nextra"))
					c.Close()
					continue
				case rediscovered:
					adbport.Local.Follow(strings.NewReader("0\n" + route))
				}
				binary.Write(c, binary.LittleEndian, reply)
			}
			c.Close()
		}
	}()
	probe("unreachable")
	adbport.Local.Follow(strings.NewReader(route))
	probe("ok")
	mode.Store(badVersion)
	probe("unreachable")
	mode.Store(httpListener)
	probe("unreachable")
	mode.Store(rediscovered)
	probe("unreachable")
	mode.Store(valid)
	probe("ok")
	adbport.Local.Follow(strings.NewReader("0\n"))
	probe("unreachable")
}
