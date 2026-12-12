//go:build !windows

package kernel

// ====================== 僵尸态自动复位（AT 拨号路径） ======================
//
// 2026-12-12 真机（H29K + FM350-GL）：模组自身重启（USB 重新枚举）后偶尔回来是"僵尸态"：
//
//	AT+CGATT: 1、AT+COPS: 46011   ← 附着、选网都正常
//	AT+CREG: 0,0、AT+CSQ: 99,99   ← 注网/信号上报却是坏的
//	PDP 报 active，但 v4/v6 一个包都出不去（ping 全丢）
//
// 自动拨号重试 3 分钟都没用；手工 `AT+CFUN=4` → `AT+CFUN=1`（复位射频，不重启整机）立刻恢复。
//
// 所以：自动拨号**连续失败 ≥3 轮**、且模组**明明附着着**（CGATT=1）⇒ 做一次射频复位。
// 三条保险，避免把"真没信号"当成僵尸态反复折腾模组：
//  1. 连续失败够 3 轮（一轮 = 一次自动拨号重试，间隔 60 秒）；
//  2. CGATT 必须是 1 —— 没附着就是没信号 / SIM 没注册，复位没用；
//  3. 两次复位至少隔 10 分钟。
//
// ⚠️ 复位会掉线 ~30-60 秒（射频重来 + 重新注网），所以只在上面三条同时满足时才做。

import (
	"strings"
	"sync"
	"time"

	"modemd/module/netprov"

	"go.uber.org/zap"
)

const (
	autoDialZombieFails   = 3                // 连续失败多少轮才怀疑僵尸态
	autoDialResetCooldown = 10 * time.Minute // 两次射频复位至少隔这么久
	zombieCFUN4Timeout    = 20 * time.Second
	zombieCFUN1Timeout    = 60 * time.Second
	zombieCFUN4Settle     = 5 * time.Second // AT+CFUN=4 之后停一下，让射频真的放干净
)

var (
	dialFailMu     sync.Mutex
	dialFailStreak = map[int]int{}
	dialResetAt    = map[int]time.Time{}
	dialResetBusy  = map[int]bool{}
)

// zombieResetDue 纯决策：连续失败 streak 次、距上次复位 lastReset、现在 now，该不该复位。
// busy 表示已经有一个复位在跑（别叠第二個）。
func zombieResetDue(streak int, lastReset, now time.Time, busy bool) bool {
	if busy || streak < autoDialZombieFails {
		return false
	}
	return now.Sub(lastReset) >= autoDialResetCooldown
}

// autoDialSucceeded 拨通了：清零连续失败计数。
func autoDialSucceeded(id int) {
	dialFailMu.Lock()
	delete(dialFailStreak, id)
	dialFailMu.Unlock()
}

// autoDialFailedTick 记一次自动拨号失败；够条件时返回 true（并占位，防止并发重复复位）。
func autoDialFailedTick(id int) bool {
	dialFailMu.Lock()
	defer dialFailMu.Unlock()
	dialFailStreak[id]++
	if !zombieResetDue(dialFailStreak[id], dialResetAt[id], time.Now(), dialResetBusy[id]) {
		return false
	}
	dialResetBusy[id] = true
	return true
}

// finishZombieReset 复位流程结束（无论成败）：解除占位、记冷却、计数归零。
func finishZombieReset(id int) {
	dialFailMu.Lock()
	dialResetBusy[id] = false
	dialResetAt[id] = time.Now()
	dialFailStreak[id] = 0
	dialFailMu.Unlock()
}

// maybeResetZombie 自动拨号失败后调用：条件够了就在后台做一次射频复位（不阻塞组网循环）。
func maybeResetZombie(mod *Modem) {
	if mod == nil {
		return
	}
	if !autoDialFailedTick(mod.ID) {
		return
	}
	go func() {
		defer finishZombieReset(mod.ID)
		// QMI 的数据呼叫归主机侧拨号器，复位会打断它，不碰
		if netprov.WANHostDialByDaemon(mod.cachedDialKind()) {
			return
		}
		lines, err := mod.SendATTimeout("AT+CGATT?", 10*time.Second)
		if err != nil || !cgattAttached(lines) {
			logger.Info("auto dial: 连续失败但模组未附着（没信号/未注册），不做射频复位",
				zap.Int("modem", mod.ID))
			return
		}
		logger.Warn("auto dial: 连续失败且模组已附着 —— 疑似僵尸态，AT+CFUN=4 → AT+CFUN=1 复位射频",
			zap.Int("modem", mod.ID), zap.Int("fails", autoDialZombieFails))
		if _, err := mod.SendATTimeout("AT+CFUN=4", zombieCFUN4Timeout); err != nil {
			logger.Warn("auto dial: AT+CFUN=4 没成功，放弃这次射频复位",
				zap.Int("modem", mod.ID), zap.Error(err))
			return
		}
		time.Sleep(zombieCFUN4Settle)
		if _, err := mod.SendATTimeout("AT+CFUN=1", zombieCFUN1Timeout); err != nil {
			logger.Warn("auto dial: AT+CFUN=1 没成功（射频复位没做完）",
				zap.Int("modem", mod.ID), zap.Error(err))
			return
		}
		logger.Info("auto dial: 射频复位完成，等下一轮自动拨号（重新注网要 20~60 秒）",
			zap.Int("modem", mod.ID))
	}()
}

// cgattAttached 解析 `AT+CGATT?` 的应答，判断是否已附着（+CGATT: 1）
func cgattAttached(lines []string) bool {
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "+CGATT:") {
			continue
		}
		return strings.TrimSpace(strings.TrimPrefix(line, "+CGATT:")) == "1"
	}
	return false
}
