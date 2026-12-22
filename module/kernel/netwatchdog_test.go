//go:build !windows

package kernel

import (
	"modemd/module/config"
	"modemd/module/dial"
	"testing"
	"time"
)

func TestWatchdogDialRequestsUseMapOrder(t *testing.T) {
	oldOps := config.Cfg.APN.Operators
	config.Cfg.APN.Operators = map[string][]string{"46011": {"ctlet", "ctnet"}}
	defer func() { config.Cfg.APN.Operators = oldOps }()

	mod := &Modem{ID: 78}
	mod.simIdent.IMSI = "460110123456789"
	st := &dial.DialState{State: dial.DialConnected, CID: 3, APN: "ctnet", PDPType: "IPV4V6"}
	reqs := watchdogDialRequests(mod, st)
	if len(reqs) != 2 {
		t.Fatalf("reqs = %+v", reqs)
	}
	if reqs[0].APN != "ctlet" || reqs[1].APN != "ctnet" {
		t.Fatalf("候选顺序不符：%+v", reqs)
	}
	for _, r := range reqs {
		if !r.Reconnect || r.CID != 3 || r.PDPType != "IPV4V6" {
			t.Fatalf("重拨请求不符：%+v", r)
		}
	}
}

func TestNetWatchdogRedialFlow(t *testing.T) {
	oldIface := config.Cfg.Net.NetWatchdogIface
	config.Cfg.Net.NetWatchdogIface = ""
	defer func() { config.Cfg.Net.NetWatchdogIface = oldIface }()

	oldTarget, oldProbe, oldDial := netWatchdogTargetFn, netWatchdogProbeFn, netWatchdogDialFn
	defer func() {
		netWatchdogTargetFn, netWatchdogProbeFn, netWatchdogDialFn = oldTarget, oldProbe, oldDial
	}()

	mod := &Modem{ID: 77}
	mod.dialState = dial.DialState{State: dial.DialConnected, CID: 3, APN: "ctnet", PDPType: "IPV4V6"}
	mod.mu.Lock()
	mod.isRunning = true
	mod.mu.Unlock()

	netWatchdogTargetFn = func(*ModemManager) (*Modem, string) { return mod, "eth1" }
	ok4, ok6 := false, false
	netWatchdogProbeFn = func(iface, target4, target6 string) (bool, bool) { return ok4, ok6 }

	dialCh := make(chan dial.DialRequest, 4)
	netWatchdogDialFn = func(m *Modem, req dial.DialRequest) (*dial.DialState, error) {
		dialCh <- req
		return &dial.DialState{State: dial.DialConnected, CID: req.CID, IPv4: "10.0.0.1"}, nil
	}

	w := &netWatchdog{
		interval: 5 * time.Second, threshold: 2, cooldown: 60 * time.Second,
		target4: "223.5.5.5", target6: "2400:3200::1",
	}

	w.tick(nil)
	select {
	case <-dialCh:
		t.Fatal("首轮失败未达到阈值，不应重拨")
	default:
	}

	w.tick(nil)
	select {
	case req := <-dialCh:
		if !req.Reconnect || req.CID != 3 || req.APN != "ctnet" || req.PDPType != "IPV4V6" {
			t.Fatalf("重拨请求不符：%+v", req)
		}
	case <-time.After(time.Second):
		t.Fatal("连续失败达到阈值后应触发重拨")
	}

	// 冷却期内再失败一轮不应再次重拨。
	w.tick(nil)
	select {
	case req := <-dialCh:
		t.Fatalf("冷却期内不应重拨：%+v", req)
	case <-time.After(50 * time.Millisecond):
	}

	// 恢复后应清掉冷却，下一次断网可立即重拨。
	ok4, ok6 = true, true
	w.tick(nil)
	for i := 0; i < 100 && w.redialingFlg.Load(); i++ {
		time.Sleep(time.Millisecond)
	}
	ok4, ok6 = false, false
	w.tick(nil)
	w.tick(nil)
	select {
	case <-dialCh:
	case <-time.After(time.Second):
		t.Fatal("恢复后再次断网应重新允许重拨")
	}
}
