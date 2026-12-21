package config

import (
	"os"
	"path/filepath"
	"reflect"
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
