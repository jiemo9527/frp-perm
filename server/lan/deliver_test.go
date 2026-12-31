package lan

import (
	"testing"
	"time"

	"github.com/fatedier/frp/pkg/msg"
)

func TestDeliveryFollowsPolicy(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	apply := func(e Edit) {
		t.Helper()
		if err := g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []Edit{{Op: "add", ID: "home", LAN: true}, {Op: "add", ID: "pc"}, {Op: "add", ID: "phone"}} {
		apply(e)
	}
	watch := func(run, id string) func(publish, visit int) *msg.ManagedConfig {
		ch := make(chan *msg.ManagedConfig, 20)
		if err := g.Reserve(&msg.Login{RunID: run, User: id, Metas: map[string]string{"perm_loopback": "2"}}, "127.0.0.1:88", g.Token(id)); err != nil {
			t.Fatal(err)
		}
		if !g.StartReserved(run, id, true, func(c *msg.ManagedConfig) error { ch <- c; return nil }) {
			t.Fatal("not started")
		}
		t.Cleanup(func() { g.Offline(run, "test end") })
		return func(publish, visit int) *msg.ManagedConfig {
			t.Helper()
			for {
				select {
				case c := <-ch:
					if len(c.Publish) == publish && len(c.Visit) == visit {
						return c
					}
				case <-time.After(2 * time.Second):
					t.Fatalf("%s never received %d/%d", id, publish, visit)
				}
			}
		}
	}
	home, pc, phone := watch("1", "home"), watch("2", "pc"), watch("3", "phone")
	home(0, 0)
	pc(0, 0)
	phone(0, 0)
	apply(Edit{Op: "service", ID: "phone", Service: "wadb", Protocol: "tcp", Port: 5001, Bind: 24567})
	if p := phone(1, 0).Publish[0]; p.Port != 5001 || p.Name != "wadb" {
		t.Fatal(p)
	}
	key := home(0, 1).Visit[0].Secret
	apply(Edit{Op: "grant", From: "pc", Target: "phone.wadb"})
	pc(0, 1)
	apply(Edit{Op: "update", ID: "phone", Previous: "wadb", Service: "wadb", Protocol: "tcp", Port: 5002, Bind: 24567})
	if p := phone(1, 0).Publish[0]; p.Port != 5002 || p.Secret == key {
		t.Fatal("port change must be delivered with a new key")
	}
	pc(0, 1)
	apply(Edit{Op: "disable", ID: "phone"})
	home(0, 0)
	pc(0, 0)
	apply(Edit{Op: "enable", ID: "phone"})
	home(0, 1)
	pc(0, 1)
	apply(Edit{Op: "revoke", From: "pc", Target: "phone.wadb"})
	pc(0, 0)
	g.Offline("1", "test end")
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.peers) != 1 || g.peers["2"] == nil || g.peers["3"] != nil {
		t.Fatal("peer leak")
	}
}
