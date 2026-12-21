package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadOperatorAPNs(t *testing.T) {
	oldPath, oldCfg := ConfigPath, Cfg
	defer func() { ConfigPath, Cfg = oldPath, oldCfg }()

	f := filepath.Join(t.TempDir(), "config.toml")
	text := `[apn.operators]
"460-11" = [" ctnet ", "ctiot", "ctnet", ""]
"46000" = ["cmnet", "cmwap"]
`
	if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	ConfigPath = f
	Cfg = Config{}
	if err := Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := OperatorAPNs("46011"); !reflect.DeepEqual(got, []string{"ctnet", "ctiot"}) {
		t.Fatalf("OperatorAPNs(46011) = %v", got)
	}
	if got := OperatorAPNs("460-00"); !reflect.DeepEqual(got, []string{"cmnet", "cmwap"}) {
		t.Fatalf("OperatorAPNs(460-00) = %v", got)
	}
	if got := OperatorAPNs("46099"); len(got) != 0 {
		t.Fatalf("未知运营商应为空，实际 %v", got)
	}
}

func TestOperatorAPNsNormalizesKeysOnLookup(t *testing.T) {
	oldCfg := Cfg
	defer func() { Cfg = oldCfg }()

	Cfg = Config{}
	Cfg.APN.Operators = map[string][]string{"460 11": {"ctnet"}}
	if got := OperatorAPNs("46011"); !reflect.DeepEqual(got, []string{"ctnet"}) {
		t.Fatalf("OperatorAPNs(46011) = %v", got)
	}
}

func TestSetOperatorAPNsPersistsAndReplaces(t *testing.T) {
	oldPath, oldCfg := ConfigPath, Cfg
	defer func() { ConfigPath, Cfg = oldPath, oldCfg }()

	f := filepath.Join(t.TempDir(), "config.toml")
	orig := "[net]\nnet_watchdog = true\n\n[apn.operators]\n# 保留注释\n\"46011\" = [\"ctnet\"]\n\n[dial]\nactivate_ims = true\n"
	if err := os.WriteFile(f, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	ConfigPath = f
	Cfg = Config{}
	if err := Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	err := SetOperatorAPNs(map[string][]string{
		"46011": {"ctnet", "ctiot"},
		"46000": {"cmnet", "cmwap"},
	})
	if err != nil {
		t.Fatalf("SetOperatorAPNs: %v", err)
	}
	if got := OperatorAPNs("46011"); !reflect.DeepEqual(got, []string{"ctnet", "ctiot"}) {
		t.Fatalf("内存未同步：%v", got)
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{"# 保留注释", `"46000" = ["cmnet", "cmwap"]`, `"46011" = ["ctnet", "ctiot"]`, "[dial]\nactivate_ims = true", "net_watchdog = true"} {
		if !strings.Contains(text, want) {
			t.Fatalf("写回内容缺少 %q：\n%s", want, text)
		}
	}
	if strings.Count(text, "[apn.operators]") != 1 {
		t.Fatalf("表头重复或丢失：\n%s", text)
	}

	Cfg = Config{}
	if err := Load(); err != nil {
		t.Fatalf("重新 Load: %v", err)
	}
	if got := OperatorAPNs("46000"); !reflect.DeepEqual(got, []string{"cmnet", "cmwap"}) {
		t.Fatalf("重新加载后映射不对：%v", got)
	}
}

func TestSetOperatorAPNsRejectsInvalid(t *testing.T) {
	oldPath, oldCfg := ConfigPath, Cfg
	defer func() { ConfigPath, Cfg = oldPath, oldCfg }()

	f := filepath.Join(t.TempDir(), "config.toml")
	orig := "[apn.operators]\n\"46011\" = [\"ctnet\"]\n"
	if err := os.WriteFile(f, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	ConfigPath = f
	Cfg = Config{}
	if err := Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	cases := []map[string][]string{
		{"4601": {"ctnet"}},
		{"46011": {"bad apn"}},
		{"46011": {}},
	}
	for _, ops := range cases {
		if err := SetOperatorAPNs(ops); err == nil {
			t.Fatalf("非法配置 %v 应该被拒绝", ops)
		}
	}
	b, _ := os.ReadFile(f)
	if string(b) != orig {
		t.Fatalf("非法配置不应改动文件：\n%s", b)
	}
}
