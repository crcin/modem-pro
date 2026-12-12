//go:build !windows

package kernel

import (
	"testing"
	"time"
)

// TestZombieResetDue 僵尸态射频复位的三条保险：连续失败够 3 轮、不在复位中、距上次 ≥10 分钟。
func TestZombieResetDue(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name      string
		streak    int
		lastReset time.Time
		busy      bool
		want      bool
	}{
		{"从没失败过", 0, time.Time{}, false, false},
		{"失败 2 轮还不够", 2, time.Time{}, false, false},
		{"失败 3 轮且从没复位过", 3, time.Time{}, false, true},
		{"复位还在跑", 3, time.Time{}, true, false},
		{"距上次复位不足 10 分钟", 5, now.Add(-9 * time.Minute), false, false},
		{"距上次复位超过 10 分钟", 3, now.Add(-11 * time.Minute), false, true},
	}
	for _, c := range cases {
		if got := zombieResetDue(c.streak, c.lastReset, now, c.busy); got != c.want {
			t.Errorf("%s: zombieResetDue = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestCGATTAttached 只认 `+CGATT: 1`：0 / 报文缺失都算没附着。
func TestCGATTAttached(t *testing.T) {
	if !cgattAttached([]string{"+CGATT: 1", "OK"}) {
		t.Error("+CGATT: 1 该判成已附着")
	}
	if cgattAttached([]string{"+CGATT: 0", "OK"}) {
		t.Error("+CGATT: 0 不该判成已附着")
	}
	if cgattAttached([]string{"ERROR"}) {
		t.Error("没有 +CGATT 行时不该判成已附着")
	}
}
