package kernel

import "testing"

func TestAutoDialAttemptsOperatorMap(t *testing.T) {
	ctxs := []Context{
		{CID: 3, PDPType: "IPV4V6", APN: "ctnet", Active: true},
		{CID: 2, PDPType: "IPV4V6", APN: "ctiot"},
		{CID: 1, PDPType: "IPV4V6", APN: "IMS", Internal: true},
	}
	prof := dialProfile{CID: 3, APN: "ctnet", PDPType: "IPV4V6", PLMN: "46011"}

	got := AutoDialAttempts(ctxs, prof, []string{"ctnet", "ctiot", "ctwap"})
	want := []AutoDialAttempt{
		{CID: 3, APN: "ctnet"},
		{CID: 3, APN: "ctiot"},
		{CID: 3, APN: "ctwap"},
	}
	if len(got) != len(want) {
		t.Fatalf("attempts = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("attempts[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAutoDialAttemptsChangedOperatorUsesConfiguredOrder(t *testing.T) {
	// 旧档案还是电信 ctnet，新卡匹配移动映射：不能先试旧 APN，按配置顺序来。
	ctxs := []Context{{CID: 3, PDPType: "IPV4V6", APN: "ctnet", Active: true}}
	prof := dialProfile{CID: 3, APN: "ctnet", PDPType: "IPV4V6", PLMN: "46011"}

	got := AutoDialAttempts(ctxs, prof, []string{"cmnet", "cmwap"})
	if len(got) != 2 || got[0] != (AutoDialAttempt{CID: 3, APN: "cmnet"}) ||
		got[1] != (AutoDialAttempt{CID: 3, APN: "cmwap"}) {
		t.Fatalf("attempts = %+v", got)
	}
}

func TestAutoDialAttemptsMapOrderOverridesProfile(t *testing.T) {
	// 映射第一个是 ctlet，上次成功是 ctnet：必须严格按配置顺序先试 ctlet。
	prof := dialProfile{CID: 3, APN: "ctnet", PDPType: "IPV4V6"}
	got := AutoDialAttempts(nil, prof, []string{"ctlet", "ctnet", "ctiot"})
	want := []AutoDialAttempt{
		{CID: 3, APN: "ctlet"},
		{CID: 3, APN: "ctnet"},
		{CID: 3, APN: "ctiot"},
	}
	if len(got) != len(want) {
		t.Fatalf("attempts = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("attempts[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAutoDialAttemptsWithoutMapKeepsOldBehavior(t *testing.T) {
	ctxs := []Context{
		{CID: 3, PDPType: "IPV4V6", APN: "ctnet", Active: true},
		{CID: 2, PDPType: "IPV4V6", APN: "ctiot"},
		{CID: 1, PDPType: "IPV4V6", APN: "IMS", Internal: true},
	}
	prof := dialProfile{CID: 3, APN: "ctnet", PDPType: "IPV4V6", PLMN: "46011"}

	got := AutoDialAttempts(ctxs, prof, nil)
	want := []AutoDialAttempt{
		{CID: 3, APN: "ctnet"},
		{CID: 2, APN: "ctiot"},
		{CID: 1, APN: "IMS"},
	}
	if len(got) != len(want) {
		t.Fatalf("attempts = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("attempts[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAutoDialAttemptsFiltersInvalidAndDuplicates(t *testing.T) {
	got := AutoDialAttempts(nil, dialProfile{}, []string{"ctnet", "", "bad apn", "IMS", "CTNET", "ctiot"})
	want := []AutoDialAttempt{
		{CID: DefaultDataCID, APN: "ctnet"},
		{CID: DefaultDataCID, APN: "ctiot"},
	}
	if len(got) != len(want) {
		t.Fatalf("attempts = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("attempts[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAutoDialAttemptsCapped(t *testing.T) {
	mapped := []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8"}
	got := AutoDialAttempts(nil, dialProfile{}, mapped)
	if len(got) != autoDialMaxAttempts {
		t.Fatalf("len(attempts) = %d, want %d", len(got), autoDialMaxAttempts)
	}
}
