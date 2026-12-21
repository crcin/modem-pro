package kernel

import (
	"modemd/module/httpx"
	"net/http"

	"go.uber.org/zap"
)

// ====================== 上行看门狗 API ======================
//
//	GET  /api/netwatchdog          配置 + 运行状态
//	POST /api/netwatchdog/toggle   {"on":true|false}  启动 / 停止（写回 [net] net_watchdog）
//	POST /api/netwatchdog/config   {"interval_sec":5,"target_v4":"223.5.5.5","target_v6":"2400:3200::1"}

func apiNetWatchdog() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, 0, NetWatchdogStatus(), "ok")
	}
}

func apiNetWatchdogToggle() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			On *bool `json:"on"`
		}
		if err := httpx.DecodeBody(r, &req); err != nil {
			httpx.WriteJSON(w, -1, nil, err.Error())
			return
		}
		if req.On == nil {
			httpx.WriteJSON(w, -1, nil, `缺少 on（要 true 或 false）`)
			return
		}
		if err := NetWatchdogSetEnabled(*req.On); err != nil {
			httpx.WriteJSON(w, -1, nil, "设置看门狗失败："+err.Error())
			return
		}
		logger.Info("net watchdog: toggled", zap.Bool("on", *req.On))
		msg := "看门狗已启动（[net] net_watchdog 已写回配置）"
		if !*req.On {
			msg = "看门狗已停止（[net] net_watchdog 已写回配置）：不再探测，断网也不会自动重拨"
		}
		httpx.WriteJSON(w, 0, NetWatchdogStatus(), msg)
	}
}

func apiNetWatchdogConfig() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IntervalSec int    `json:"interval_sec"`
			TargetV4    string `json:"target_v4"`
			TargetV6    string `json:"target_v6"`
		}
		if err := httpx.DecodeBody(r, &req); err != nil {
			httpx.WriteJSON(w, -1, nil, err.Error())
			return
		}
		if err := NetWatchdogSetConfig(req.IntervalSec, req.TargetV4, req.TargetV6); err != nil {
			httpx.WriteJSON(w, -1, nil, "保存看门狗配置失败："+err.Error())
			return
		}
		logger.Info("net watchdog: config changed",
			zap.Int("interval_sec", req.IntervalSec),
			zap.String("target_v4", req.TargetV4), zap.String("target_v6", req.TargetV6))
		msg := "看门狗 ping 配置已保存并立即生效"
		if st := NetWatchdogStatus(); !st.Running {
			msg = "看门狗 ping 配置已保存（看门狗当前已停止，启动后按新配置探测）"
		}
		httpx.WriteJSON(w, 0, NetWatchdogStatus(), msg)
	}
}
