package kernel

import (
	"encoding/json"
	"modemd/module/config"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func postJSON(t *testing.T, h http.HandlerFunc, target, body string) (int, map[string]any, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d", rec.Code)
	}
	var resp struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
		Msg  string         `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("bad json: %v (%s)", err, rec.Body.String())
	}
	return resp.Code, resp.Data, resp.Msg
}

func TestAPIOperatorsGetAndSet(t *testing.T) {
	oldPath, oldCfg := config.ConfigPath, config.Cfg
	defer func() { config.ConfigPath, config.Cfg = oldPath, oldCfg }()

	f := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(f, []byte("[apn.operators]\n\"46011\" = [\"ctnet\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config.ConfigPath = f
	config.Cfg = config.Config{}
	if err := config.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}

	code, data, msg := doRequest(t, apiAPNOperators(nil), "/api/apn/operators")
	if code != 0 {
		t.Fatalf("GET code = %d, msg = %s", code, msg)
	}
	raw, _ := json.Marshal(data)
	if !strings.Contains(string(raw), `"46011"`) || !strings.Contains(string(raw), `"ctnet"`) {
		t.Fatalf("GET 响应缺映射：%s", raw)
	}

	body := `{"operators":{"46000":["cmnet","cmwap"],"46011":["ctnet","ctiot"]}}`
	code, postData, msg := postJSON(t, apiSetAPNOperators(nil), "/api/apn/operators/set", body)
	if code != 0 {
		t.Fatalf("POST code = %d, msg = %s", code, msg)
	}
	raw, _ = json.Marshal(postData)
	if !strings.Contains(string(raw), `"cmwap"`) || !strings.Contains(string(raw), `"ctiot"`) {
		t.Fatalf("POST 返回未包含新映射：%s", raw)
	}
	b, _ := os.ReadFile(f)
	if !strings.Contains(string(b), `"46000" = ["cmnet", "cmwap"]`) {
		t.Fatalf("未写回文件：\n%s", b)
	}

	// 非法 APN 与内部 APN 必须拒绝
	for _, bad := range []string{
		`{"operators":{"46011":["bad apn"]}}`,
		`{"operators":{"46011":["ims"]}}`,
		`{"operators":{"4601":["ctnet"]}}`,
	} {
		code, _, _ := postJSON(t, apiSetAPNOperators(nil), "/api/apn/operators/set", bad)
		if code == 0 {
			t.Fatalf("非法请求 %s 应失败", bad)
		}
	}
}
