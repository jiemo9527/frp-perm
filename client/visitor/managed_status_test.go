package visitor

import (
	"net"
	"testing"
	"time"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
)

func TestManagedStatusRetryOnlyFailedVisitor(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	vm := NewManager(t.Context(), "", &v1.ClientCommonConfig{}, nil, nil, nil)
	vm.checkInterval = time.Hour
	defer vm.Close()
	cfg := &v1.STCPVisitorConfig{}
	cfg.Name, cfg.Type, cfg.BindAddr, cfg.BindPort = "pc.rdp", "stcp", "127.0.0.1", l.Addr().(*net.TCPAddr).Port
	cfgs := []v1.VisitorConfigurer{cfg}
	vm.UpdateAll(cfgs)
	require.Empty(t, vm.visitors)
	require.NoError(t, l.Close())
	vm.UpdateAll(cfgs)
	first := vm.visitors[cfg.Name]
	require.NotNil(t, first)
	vm.UpdateAll(cfgs)
	require.Same(t, first, vm.visitors[cfg.Name])
}
