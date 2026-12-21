//go:build windows

package kernel

import "fmt"

// Windows 上不做内建上行看门狗（OpenWrt 专用的数据网卡/拨号路径）。

func NetWatchdogSupported() bool { return false }

func InitNetWatchdog(*ModemManager) {}

func NetWatchdogSetEnabled(bool) error {
	return fmt.Errorf("当前平台不支持内建看门狗（仅 Linux + OpenWrt）")
}

func NetWatchdogSetConfig(int, string, string) error {
	return fmt.Errorf("当前平台不支持内建看门狗（仅 Linux + OpenWrt）")
}

func NetWatchdogStatus() NetWatchdogInfo {
	return NetWatchdogInfo{Supported: false}
}
