package kernel

import (
	"modemd/module/atparse"
	"modemd/module/config"
	"modemd/module/httpx"
	"net/http"
	"sort"
	"strings"

	"go.uber.org/zap"
)

// ====================== 运营商默认 APN 映射 API ======================
//
//	GET  /api/apn/operators       读取 [apn.operators] + 当前 SIM 归属 PLMN
//	POST /api/apn/operators/set   覆盖保存 [apn.operators]（立即生效，无需重启）

type apnOperatorRow struct {
	PLMN string   `json:"plmn"`
	APNs []string `json:"apns"`
}

type apnOperatorsResp struct {
	Operators   []apnOperatorRow `json:"operators"`
	CurrentPLMN string           `json:"current_plmn"`
}

func apnOperatorsView(mgr *ModemManager) apnOperatorsResp {
	m := config.OperatorAPNMap()
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	rows := make([]apnOperatorRow, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, apnOperatorRow{PLMN: k, APNs: m[k]})
	}
	resp := apnOperatorsResp{Operators: rows}
	if mgr != nil {
		for _, mod := range mgr.listModems() {
			if mod == nil {
				continue
			}
			if p := mod.operatorPLMN(false); p != "" {
				resp.CurrentPLMN = p
				break
			}
		}
	}
	return resp
}

func apiAPNOperators(mgr *ModemManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, 0, apnOperatorsView(mgr), "ok")
	}
}

func apiSetAPNOperators(mgr *ModemManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Operators map[string][]string `json:"operators"`
		}
		if err := httpx.DecodeBody(r, &req); err != nil {
			httpx.WriteJSON(w, -1, nil, err.Error())
			return
		}
		norm := make(map[string][]string, len(req.Operators))
		for k, list := range req.Operators {
			plmn := digitsOnly(k)
			if !ValidPLMN(plmn) {
				httpx.WriteJSON(w, -1, nil, "PLMN "+k+" 格式不正确：必须是 5~6 位数字（MCC+MNC，如 46011）")
				return
			}
			if _, dup := norm[plmn]; dup {
				httpx.WriteJSON(w, -1, nil, "PLMN "+plmn+" 重复")
				return
			}
			seen := map[string]bool{}
			var apns []string
			for _, a := range list {
				a = strings.TrimSpace(a)
				if a == "" {
					continue
				}
				if !ValidAPN(a) {
					httpx.WriteJSON(w, -1, nil, "PLMN "+plmn+" 的 APN "+a+" 非法（只允许字母、数字和 . - _）")
					return
				}
				if atparse.IsInternal(a) {
					httpx.WriteJSON(w, -1, nil, "PLMN "+plmn+" 的 APN "+a+" 是内部 APN（ims/sos），不能作为上网默认 APN")
					return
				}
				lk := strings.ToLower(a)
				if seen[lk] {
					continue
				}
				seen[lk] = true
				apns = append(apns, a)
			}
			if len(apns) == 0 {
				httpx.WriteJSON(w, -1, nil, "PLMN "+plmn+" 至少填写一个 APN")
				return
			}
			norm[plmn] = apns
		}
		if err := config.SetOperatorAPNs(norm); err != nil {
			httpx.WriteJSON(w, -1, nil, "保存运营商 APN 映射失败："+err.Error())
			return
		}
		logger.Info("apn operators saved", zap.Int("operators", len(norm)))
		httpx.WriteJSON(w, 0, apnOperatorsView(mgr), "运营商 APN 映射已保存，下一轮自动拨号生效")
	}
}
