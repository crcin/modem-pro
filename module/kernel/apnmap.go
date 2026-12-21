package kernel

import (
	"modemd/module/atparse"
	"modemd/module/common"
	"modemd/module/config"
	"strconv"
	"strings"
)

// ====================== 运营商默认 APN 映射（[apn.operators]） ======================
//
// 配置里按 MCC+MNC（PLMN，如 "46011"）列一组 APN，自动拨号时用当前 SIM 归属运营商
// 匹配，按列表顺序逐个尝试（写 APN → 激活 PDP），拨通为止。
// 表里没有该运营商或列表为空时，保持原有逻辑（沿用模组已有上下文 / 上次成功的 APN）。

// autoDialMaxAttempts 一轮自动拨号最多尝试几个候选（cid+APN），别把循环拖太久。
const autoDialMaxAttempts = 6

// AutoDialAttempt 一次自动拨号尝试。
type AutoDialAttempt struct {
	CID int
	APN string
}

// operatorPLMN 当前 SIM 归属运营商的 PLMN（MCC+MNC）。
//
// 优先缓存里的 IMSI（SIM 巡检 / 模组状态）；allowAT=true 时缓存没有就发一条 AT+CIMI。
// 仍拿不到再看当前注册网 PLMN（同一运营商时就是归属 PLMN；漫游时是拜访网）。
func (mod *Modem) operatorPLMN(allowAT bool) string {
	if mod == nil {
		return ""
	}
	if imsi := mod.homeIMSI(); imsi != "" {
		if mcc, mnc := atparse.IMSIPLMN(imsi); mcc != "" {
			return mcc + mnc
		}
	}
	if allowAT {
		if resp, err := mod.SendAT("AT+CIMI"); err == nil && !common.RespHasError(resp) {
			if imsi := atparse.ParseIMSI(resp); imsi != "" {
				if mcc, mnc := atparse.IMSIPLMN(imsi); mcc != "" {
					return mcc + mnc
				}
			}
		}
	}
	mod.mu.Lock()
	defer mod.mu.Unlock()
	if mod.networkStatus != nil {
		if p := digitsOnly(mod.networkStatus.PLMN); p != "" {
			return p
		}
		if mod.networkStatus.MCC != "" && mod.networkStatus.MNC != "" {
			return mod.networkStatus.MCC + mod.networkStatus.MNC
		}
	}
	if mod.urcOp.ok() {
		return mod.urcOp.mcc + mod.urcOp.mnc
	}
	return ""
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// operatorAPNs 查 [apn.operators] 并清洗：去掉非法 APN、内部 APN（ims/sos）与重复项。
func operatorAPNs(plmn string) []string {
	raw := config.OperatorAPNs(plmn)
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, a := range raw {
		a = strings.TrimSpace(a)
		if !ValidAPN(a) || atparse.IsInternal(a) {
			continue
		}
		k := strings.ToLower(a)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, a)
	}
	return out
}

func containsAPNFold(list []string, apn string) bool {
	for _, a := range list {
		if strings.EqualFold(a, apn) {
			return true
		}
	}
	return false
}

// AutoDialAttempts 生成自动拨号的 (cid, APN) 尝试列表（纯逻辑）。
//
// 优先级：
//  1. 上次拨成功的 APN（仅当它仍在当前运营商的映射列表里，或该运营商没有配置映射）；
//  2. 当前运营商映射列表里的 APN，按配置顺序，写在同一个数据 cid 上；
//  3. 原有候选：模组里现有的数据上下文（APN 为空表示沿用模组配置）。
func AutoDialAttempts(ctxs []Context, prof dialProfile, mapped []string) []AutoDialAttempt {
	cands := AutoDialCandidates(ctxs, prof.CID)

	var list []string
	seenAPN := map[string]bool{}
	for _, a := range mapped {
		a = strings.TrimSpace(a)
		if !ValidAPN(a) || atparse.IsInternal(a) {
			continue
		}
		k := strings.ToLower(a)
		if seenAPN[k] {
			continue
		}
		seenAPN[k] = true
		list = append(list, a)
	}

	var out []AutoDialAttempt
	seen := map[string]bool{}
	add := func(cid int, apn string) {
		if len(out) >= autoDialMaxAttempts || cid <= 0 || !ValidCID(cid) {
			return
		}
		apn = strings.TrimSpace(apn)
		if apn != "" && !ValidAPN(apn) {
			apn = ""
		}
		key := strconv.Itoa(cid) + "|" + strings.ToLower(apn)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, AutoDialAttempt{CID: cid, APN: apn})
	}

	// 映射用的数据 cid：优先上次成功的 cid，其次现有候选的第一条，最后默认 cid 1。
	mapCID := prof.CID
	if mapCID <= 0 || !ValidCID(mapCID) {
		if len(cands) > 0 {
			mapCID = cands[0]
		} else {
			mapCID = DefaultDataCID
		}
	}

	profAPNValid := ValidAPN(prof.APN) && !atparse.IsInternal(prof.APN)
	if len(list) > 0 {
		// 有运营商映射：以映射列表为准（用户可在配置里增删 APN）。
		// 上次成功的 APN 仍在列表里就优先它（顺序稳定），否则严格按配置顺序。
		if prof.CID > 0 && profAPNValid && containsAPNFold(list, prof.APN) {
			add(prof.CID, prof.APN)
		}
		for _, a := range list {
			add(mapCID, a)
		}
		return out
	}

	// 表里没有该运营商：沿用原有逻辑（上次成功的 cid/APN + 模组现有上下文）。
	if prof.CID > 0 && profAPNValid {
		add(prof.CID, prof.APN)
	}
	for _, cid := range cands {
		apn := APNForCID(ctxs, cid)
		if !ValidAPN(apn) && cid == prof.CID {
			apn = prof.APN
		}
		if !ValidAPN(apn) {
			apn = ""
		}
		add(cid, apn)
	}
	return out
}
