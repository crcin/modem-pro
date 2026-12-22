//go:build !windows

package kernel

// ====================== 上行连通性看门狗（内建自动重拨） ======================
//
// 从 openwrt 外置脚本 /usr/lib/modem-netwatch.sh 迁进 modemd：
//   · 每 NetWatchdogInterval（默认 5 秒）经模组数据网卡 ping IPv4 / IPv6 各一次；
//   · 两者都失败连续 NetWatchdogFailThreshold（默认 2）轮 ⇒ 判定断网；
//   · 断网后调用 modemd 自己的拨号逻辑（mod.Dial，Reconnect=true = 先断后连），
//     不碰模组硬件、不重启模组；
//   · 断网期间两次重拨至少间隔 NetWatchdogRedialCooldown（默认 60 秒）；
//   · 恢复后记录断网时长。
//
// 只在 Linux + OpenWrt 上生效（NetWatchdogEnabled）；Windows 是空实现。

import (
	"context"
	"fmt"
	"modemd/module/config"
	"modemd/module/dial"
	"modemd/module/hostnic"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

const (
	defaultNetWatchdogInterval       = 5 * time.Second
	defaultNetWatchdogFailThreshold  = 2
	defaultNetWatchdogRedialCooldown = 60 * time.Second
	defaultNetWatchdogTargetV4       = "223.5.5.5"
	defaultNetWatchdogTargetV6       = "2400:3200::1"
	netWatchdogPingTimeout           = 2 * time.Second
)

// NetWatchdogSupported 当前平台是否支持内建看门狗（仅 Linux + OpenWrt）。
func NetWatchdogSupported() bool {
	return runtime.GOOS == "linux" && hostnic.IsOpenWrt()
}

// NetWatchdogEnabled 配置上是否开启看门狗（并受平台限制）。
func NetWatchdogEnabled() bool {
	return config.Cfg.Net.NetWatchdog && NetWatchdogSupported()
}

type netWatchdogController struct {
	mu      sync.Mutex
	mgr     *ModemManager
	cancel  context.CancelFunc
	done    chan struct{}
	running bool
}

var netWatchdogCtl netWatchdogController

// InitNetWatchdog 初始化看门狗控制器：按配置 [net] net_watchdog 决定是否启动。
// 由 main 在 Linux + OpenWrt 上调用（即使初始关闭也要初始化，页面之后才能启动）。
func InitNetWatchdog(mgr *ModemManager) {
	if !NetWatchdogSupported() {
		return
	}
	netWatchdogCtl.mu.Lock()
	netWatchdogCtl.mgr = mgr
	netWatchdogCtl.mu.Unlock()
	if config.Cfg.Net.NetWatchdog {
		netWatchdogCtl.start(mgr)
	}
}

// NetWatchdogSetEnabled 启停看门狗：写回 [net] net_watchdog 并立即生效。
func NetWatchdogSetEnabled(on bool) error {
	if !NetWatchdogSupported() {
		return fmt.Errorf("当前平台不支持内建看门狗（仅 Linux + OpenWrt）")
	}
	netWatchdogCtl.mu.Lock()
	mgr := netWatchdogCtl.mgr
	netWatchdogCtl.mu.Unlock()
	if on && mgr == nil {
		return fmt.Errorf("看门狗尚未初始化（模组管理器未就绪）")
	}
	if err := config.SetNetWatchdog(on); err != nil {
		return err
	}
	if on {
		netWatchdogCtl.start(mgr)
	} else {
		netWatchdogCtl.stop()
	}
	return nil
}

// NetWatchdogSetConfig 修改 ping 频率与 IPv4/IPv6 探测地址：写回配置并热重载。
func NetWatchdogSetConfig(intervalSec int, targetV4, targetV6 string) error {
	if !NetWatchdogSupported() {
		return fmt.Errorf("当前平台不支持内建看门狗（仅 Linux + OpenWrt）")
	}
	if err := config.SetNetWatchdogConfig(intervalSec, targetV4, targetV6); err != nil {
		return err
	}
	netWatchdogCtl.mu.Lock()
	running, mgr := netWatchdogCtl.running, netWatchdogCtl.mgr
	netWatchdogCtl.mu.Unlock()
	if running && mgr != nil {
		netWatchdogCtl.stop()
		netWatchdogCtl.start(mgr)
	}
	return nil
}

// NetWatchdogStatus 返回看门狗配置与运行状态（给页面显示）。
func NetWatchdogStatus() NetWatchdogInfo {
	st := NetWatchdogInfo{
		Supported:         NetWatchdogSupported(),
		Enabled:           config.Cfg.Net.NetWatchdog,
		IntervalSec:       int(config.Cfg.Net.NetWatchdogInterval / time.Second),
		TargetV4:          strings.TrimSpace(config.Cfg.Net.NetWatchdogTargetV4),
		TargetV6:          strings.TrimSpace(config.Cfg.Net.NetWatchdogTargetV6),
		FailThreshold:     config.Cfg.Net.NetWatchdogFailThreshold,
		RedialCooldownSec: int(config.Cfg.Net.NetWatchdogRedialCooldown / time.Second),
	}
	if st.IntervalSec <= 0 {
		st.IntervalSec = int(defaultNetWatchdogInterval / time.Second)
	}
	if st.TargetV4 == "" {
		st.TargetV4 = defaultNetWatchdogTargetV4
	}
	if st.TargetV6 == "" {
		st.TargetV6 = defaultNetWatchdogTargetV6
	}
	if st.FailThreshold <= 0 {
		st.FailThreshold = defaultNetWatchdogFailThreshold
	}
	if st.RedialCooldownSec <= 0 {
		st.RedialCooldownSec = int(defaultNetWatchdogRedialCooldown / time.Second)
	}
	netWatchdogCtl.mu.Lock()
	st.Running = netWatchdogCtl.running
	netWatchdogCtl.mu.Unlock()
	return st
}

func (c *netWatchdogController) start(mgr *ModemManager) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if mgr != nil {
		c.mgr = mgr
	}
	if c.running || c.mgr == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c.cancel, c.done, c.running = cancel, done, true
	go func(m *ModemManager) {
		defer close(done)
		netWatchdogLoop(ctx, m)
	}(c.mgr)
}

func (c *netWatchdogController) stop() {
	c.mu.Lock()
	cancel, done := c.cancel, c.done
	c.cancel, c.done, c.running = nil, nil, false
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
}

func netWatchdogLoop(ctx context.Context, mgr *ModemManager) {
	cfg := config.Cfg.Net
	every := cfg.NetWatchdogInterval
	if every <= 0 {
		every = defaultNetWatchdogInterval
	}
	threshold := cfg.NetWatchdogFailThreshold
	if threshold <= 0 {
		threshold = defaultNetWatchdogFailThreshold
	}
	cooldown := cfg.NetWatchdogRedialCooldown
	if cooldown <= 0 {
		cooldown = defaultNetWatchdogRedialCooldown
	}
	target4 := strings.TrimSpace(cfg.NetWatchdogTargetV4)
	if target4 == "" {
		target4 = defaultNetWatchdogTargetV4
	}
	target6 := strings.TrimSpace(cfg.NetWatchdogTargetV6)
	if target6 == "" {
		target6 = defaultNetWatchdogTargetV6
	}

	w := &netWatchdog{
		interval:  every,
		threshold: threshold,
		cooldown:  cooldown,
		target4:   target4,
		target6:   target6,
	}
	logger.Info("net watchdog: started",
		zap.Duration("every", every), zap.Int("threshold", threshold),
		zap.Duration("redial_cooldown", cooldown),
		zap.String("target_v4", target4), zap.String("target_v6", target6),
		zap.String("iface", strings.TrimSpace(cfg.NetWatchdogIface)))

	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			logger.Info("net watchdog: stopped")
			return
		case <-t.C:
			w.tick(mgr)
		}
	}
}

type netWatchdog struct {
	interval  time.Duration
	threshold int
	cooldown  time.Duration
	target4   string
	target6   string

	failStreak    int
	downSince     time.Time
	lastRedial    time.Time
	lastIface     string
	lastHeartbeat time.Time
	waitingLog    bool
	redialingFlg  atomic.Bool
}

// 可注入函数（单测用；生产走真实实现）
var (
	netWatchdogTargetFn = watchdogTarget
	netWatchdogProbeFn  = watchdogProbe
	netWatchdogDialFn   = func(mod *Modem, req dial.DialRequest) (*dial.DialState, error) {
		return mod.Dial(req)
	}
)

func (w *netWatchdog) tick(mgr *ModemManager) {
	now := time.Now()
	mod, iface := netWatchdogTargetFn(mgr)
	if iface == "" {
		if !w.waitingLog {
			logger.Info("net watchdog: waiting for modem data interface")
			w.waitingLog = true
		}
		return
	}
	w.waitingLog = false
	if w.lastIface != "" && w.lastIface != iface {
		logger.Info("net watchdog: data interface changed",
			zap.String("from", w.lastIface), zap.String("to", iface))
		w.failStreak = 0
	}
	w.lastIface = iface

	ok4, ok6 := netWatchdogProbeFn(iface, w.target4, w.target6)
	if ok4 || ok6 {
		if !w.downSince.IsZero() {
			downFor := now.Sub(w.downSince)
			logger.Info("net watchdog: uplink UP",
				zap.String("iface", iface), zap.Bool("v4", ok4), zap.Bool("v6", ok6),
				zap.Duration("down_for", downFor.Round(time.Second)),
				zap.Int64("down_seconds", int64(downFor.Seconds())))
			w.downSince = time.Time{}
			w.lastHeartbeat = now
		}
		w.failStreak = 0
		w.lastRedial = time.Time{}
		if w.lastHeartbeat.IsZero() || now.Sub(w.lastHeartbeat) >= time.Minute {
			logger.Info("net watchdog: uplink ok",
				zap.String("iface", iface), zap.Bool("v4", ok4), zap.Bool("v6", ok6))
			w.lastHeartbeat = now
		}
		return
	}

	w.failStreak++
	if w.failStreak < w.threshold {
		return
	}
	if w.downSince.IsZero() {
		w.downSince = now
		logger.Warn("net watchdog: uplink DOWN",
			zap.String("iface", iface), zap.Bool("v4", ok4), zap.Bool("v6", ok6),
			zap.Int("consecutive_fail", w.failStreak), zap.Int("threshold", w.threshold),
			zap.Duration("interval", w.interval))
	}
	if !w.lastRedial.IsZero() && now.Sub(w.lastRedial) < w.cooldown {
		return
	}
	w.lastRedial = now
	w.startRedial(mod, iface)
}

// watchdogTarget 找要盯的模组与数据网卡。
// 配了 net_watchdog_iface 就优先用它；否则按 USB 拓扑从模组数据网卡自动取
// （FM350 这类 ECM/RNDIS 模组通常是 eth1），取不到再退回拨号状态里记的 HostIface。
func watchdogTarget(mgr *ModemManager) (*Modem, string) {
	want := strings.TrimSpace(config.Cfg.Net.NetWatchdogIface)
	if mgr == nil {
		return nil, want
	}
	var fallback *Modem
	var fallbackIface string
	for _, mod := range mgr.listModems() {
		if mod == nil || !mod.isRunningNow() {
			continue
		}
		if fallback == nil {
			fallback = mod
		}
		if dataDev, _, err := pickModemNetdev(mod); err == nil && dataDev != "" {
			if fallbackIface == "" {
				fallbackIface = dataDev
			}
			if want == "" || want == dataDev {
				return mod, dataDev
			}
		}
		if st := mod.DialStatus(); st != nil {
			host := strings.TrimSpace(st.HostIface)
			if host != "" {
				if fallbackIface == "" {
					fallbackIface = host
				}
				if want == "" || want == host {
					return mod, host
				}
			}
		}
	}
	if want != "" {
		return fallback, want
	}
	return fallback, fallbackIface
}

// watchdogProbe 经指定网卡并发探测 IPv4 / IPv6，任一成功即算在线。
func watchdogProbe(iface, target4, target6 string) (bool, bool) {
	if _, err := net.InterfaceByName(iface); err != nil {
		return false, false
	}
	var ok4, ok6 bool
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		ok4 = watchdogPing(iface, target4, false)
	}()
	go func() {
		defer wg.Done()
		ok6 = watchdogPing(iface, target6, true)
	}()
	wg.Wait()
	return ok4, ok6
}

func watchdogPing(iface, target string, v6 bool) bool {
	if iface == "" || target == "" {
		return false
	}
	args := make([]string, 0, 8)
	if v6 {
		args = append(args, "-6")
	}
	args = append(args, "-c", "1", "-W", "1", "-I", iface, target)
	ctx, cancel := context.WithTimeout(context.Background(), netWatchdogPingTimeout)
	defer cancel()
	return exec.CommandContext(ctx, "ping", args...).Run() == nil
}

func (w *netWatchdog) startRedial(mod *Modem, iface string) {
	if !w.redialingFlg.CompareAndSwap(false, true) {
		logger.Warn("net watchdog: redial skipped (previous redial still running)",
			zap.String("iface", iface))
		return
	}
	go func() {
		defer w.redialingFlg.Store(false)
		w.redial(mod, iface)
	}()
}

func (w *netWatchdog) redial(mod *Modem, iface string) {
	if !config.DialEnabled() {
		logger.Warn("net watchdog: redial skipped (dial disabled)", zap.String("iface", iface))
		return
	}
	if mod == nil || !mod.isRunningNow() {
		logger.Warn("net watchdog: redial skipped (no running modem)", zap.String("iface", iface))
		return
	}
	if mod.AirplaneOn() {
		logger.Warn("net watchdog: redial skipped (airplane mode)", zap.Int("modem", mod.ID))
		return
	}
	if why := RoamBlockReason(mod); why != "" {
		logger.Warn("net watchdog: redial skipped (roaming blocked)",
			zap.Int("modem", mod.ID), zap.String("reason", why))
		return
	}
	if dialInProgress(mod) {
		logger.Warn("net watchdog: redial skipped (dial in progress)", zap.Int("modem", mod.ID))
		return
	}
	st := mod.DialStatus()
	if st != nil && st.State == dial.DialDialing {
		logger.Warn("net watchdog: redial skipped (state dialing)", zap.Int("modem", mod.ID))
		return
	}
	if st != nil && st.ManualStop {
		logger.Warn("net watchdog: redial skipped (manual disconnect)", zap.Int("modem", mod.ID))
		return
	}
	reqs := watchdogDialRequests(mod, st)
	first := reqs[0]
	state := ""
	if st != nil {
		state = st.State
	}
	logger.Info("net watchdog: redial triggered",
		zap.Int("modem", mod.ID), zap.String("iface", iface),
		zap.String("state", state), zap.Int("cid", first.CID),
		zap.String("apn", first.APN), zap.String("pdp_type", first.PDPType),
		zap.Int("candidates", len(reqs)))

	var (
		newSt *dial.DialState
		err   error
		used  dial.DialRequest
	)
	for i, req := range reqs {
		used = req
		newSt, err = netWatchdogDialFn(mod, req)
		if err == nil {
			break
		}
		if i+1 < len(reqs) {
			logger.Warn("net watchdog: redial candidate failed",
				zap.Int("modem", mod.ID), zap.Int("cid", req.CID),
				zap.String("apn", req.APN), zap.Error(err))
		}
	}
	if err != nil {
		logger.Warn("net watchdog: redial failed",
			zap.Int("modem", mod.ID), zap.Int("cid", used.CID), zap.Error(err))
		return
	}
	state, ipv4 := "", ""
	if newSt != nil {
		state, ipv4 = newSt.State, newSt.IPv4
	}
	logger.Info("net watchdog: redial ok",
		zap.Int("modem", mod.ID), zap.Int("cid", used.CID),
		zap.String("state", state), zap.String("ipv4", ipv4))
}

// watchdogDialRequests 看门狗重拨的候选请求。
// 当前运营商在 [apn.operators] 有映射时，按配置顺序逐个尝试（先断后连）；
// 没有映射时沿用当前拨号状态 / 上次成功记录的 APN，只重拨一次。
func watchdogDialRequests(mod *Modem, st *dial.DialState) []dial.DialRequest {
	base := watchdogDialRequest(mod, st)
	if mod == nil {
		return []dial.DialRequest{base}
	}
	mapped := operatorAPNs(mod.operatorPLMN(false))
	if len(mapped) == 0 {
		return []dial.DialRequest{base}
	}
	out := make([]dial.DialRequest, 0, len(mapped))
	for _, apn := range mapped {
		r := base
		r.APN = apn
		r.Reconnect = true
		out = append(out, r)
	}
	return out
}

// watchdogDialRequest 复用当前拨号状态（或上次成功记录）构造「先断后连」请求。
func watchdogDialRequest(mod *Modem, st *dial.DialState) dial.DialRequest {
	cid, apn, pdp := 0, "", ""
	if st != nil {
		cid = st.CID
		apn = strings.TrimSpace(st.APN)
		pdp = strings.TrimSpace(st.PDPType)
	}
	if mod != nil {
		prof := preferredDialProfile(mod.ID)
		if prof.IMEI != "" && mod.IMEI != "" && prof.IMEI != mod.IMEI {
			prof = dialProfile{}
		}
		if cid <= 0 {
			cid = prof.CID
		}
		if apn == "" {
			apn = strings.TrimSpace(prof.APN)
		}
		if pdp == "" {
			pdp = strings.TrimSpace(prof.PDPType)
		}
	}
	if cid <= 0 {
		cid = DefaultDataCID
	}
	if apn != "" && !ValidAPN(apn) {
		apn = ""
	}
	pdp = strings.ToUpper(pdp)
	if pdp != "" && !ValidPDPType(pdp) {
		pdp = ""
	}
	return dial.DialRequest{CID: cid, APN: apn, PDPType: pdp, Reconnect: true}
}
