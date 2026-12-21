package kernel

// NetWatchdogInfo 上行看门狗配置与运行状态（页面展示 / API 返回）。
type NetWatchdogInfo struct {
	Supported         bool   `json:"supported"`
	Enabled           bool   `json:"enabled"`
	Running           bool   `json:"running"`
	IntervalSec       int    `json:"interval_sec"`
	TargetV4          string `json:"target_v4"`
	TargetV6          string `json:"target_v6"`
	FailThreshold     int    `json:"fail_threshold"`
	RedialCooldownSec int    `json:"redial_cooldown_sec"`
}
