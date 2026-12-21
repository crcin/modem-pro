//go:build windows

package kernel

import "time"

// Windows 上不做内建上行看门狗（OpenWrt 专用的数据网卡/拨号路径）。
func NetWatchdogEnabled() bool { return false }

// NetWatchdogLoop Windows 上空转，保留同名接口供 main 跨平台调用。
func NetWatchdogLoop(mgr *ModemManager, every time.Duration) {}
