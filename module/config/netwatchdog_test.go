package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSetNetWatchdogConfig(t *testing.T) {
	oldPath := ConfigPath
	oldNet := Cfg.Net
	tmp := filepath.Join(t.TempDir(), "config.toml")
	orig := "[net]\n# keep comment\nnet_watchdog = false\nnet_watchdog_interval = \"5s\"\nnet_watchdog_target_v4 = \"223.5.5.5\"\nnet_watchdog_target_v6 = \"2400:3200::1\"\n"
	if err := os.WriteFile(tmp, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	ConfigPath = tmp
	defer func() {
		ConfigPath = oldPath
		Cfg.Net = oldNet
	}()

	if err := SetNetWatchdogConfig(7, "1.1.1.1", "2400:4864:20::1"); err != nil {
		t.Fatalf("合法配置写入失败: %v", err)
	}
	if Cfg.Net.NetWatchdogInterval != 7*time.Second || Cfg.Net.NetWatchdogTargetV4 != "1.1.1.1" || Cfg.Net.NetWatchdogTargetV6 != "2400:4864:20::1" {
		t.Fatalf("内存配置未同步: %+v", Cfg.Net)
	}
	b, _ := os.ReadFile(tmp)
	text := string(b)
	for _, want := range []string{
		`net_watchdog_interval = "7s"`,
		`net_watchdog_target_v4 = "1.1.1.1"`,
		`net_watchdog_target_v6 = "2400:4864:20::1"`,
		`# keep comment`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("配置文件缺少 %q:\n%s", want, text)
		}
	}

	if err := SetNetWatchdog(true); err != nil {
		t.Fatalf("开关写入失败: %v", err)
	}
	if !Cfg.Net.NetWatchdog {
		t.Fatal("内存开关未同步")
	}
	b, _ = os.ReadFile(tmp)
	if !strings.Contains(string(b), "net_watchdog = true") {
		t.Fatalf("配置文件未写入开关:\n%s", string(b))
	}

	bad := []struct {
		sec    int
		v4, v6 string
	}{
		{0, "1.1.1.1", "2400:3200::1"},
		{3601, "1.1.1.1", "2400:3200::1"},
		{5, "not-ip", "2400:3200::1"},
		{5, "1.1.1.1", "223.5.5.5"},
	}
	for _, c := range bad {
		if err := SetNetWatchdogConfig(c.sec, c.v4, c.v6); err == nil {
			t.Fatalf("无效配置应报错: %+v", c)
		}
	}
}

func TestTailFileFilter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "modemd.log")
	lines := []string{
		`{"msg":"signal update"}`,
		`{"msg":"net watchdog: started","every":5}`,
		`{"msg":"signal update"}`,
		`{"msg":"net watchdog: uplink ok","iface":"eth1"}`,
		`{"msg":"other"}`,
		`{"msg":"net watchdog: uplink DOWN","iface":"eth1"}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	keep := func(s string) bool { return strings.Contains(s, `"msg":"net watchdog:`) }
	got, err := TailFileFilter(path, 2, keep)
	if err != nil {
		t.Fatalf("TailFileFilter error: %v", err)
	}
	if len(got) != 2 || got[0] != lines[3] || got[1] != lines[5] {
		t.Fatalf("TailFileFilter = %#v, want 后两条看门狗日志", got)
	}
	all, err := TailFile(path, 2)
	if err != nil {
		t.Fatalf("TailFile error: %v", err)
	}
	if len(all) != 2 || all[0] != lines[4] || all[1] != lines[5] {
		t.Fatalf("TailFile = %#v, want 最后两行原文", all)
	}
}
