package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pengcunfu/sigxor-router/internal/config"
)

func TestDashboardPricingAPI(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	raw := `{
  "default_provider": "p",
  "models": { "m1": { "provider": "p" } },
  "providers": { "p": { "base_url": "https://example.com", "model": "up" } },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	holder := config.NewConfigHolder(cfgPath, cfg)
	handler, err := NewHandler(filepath.Join(dir, "calls.db"), WithConfig(holder))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	// 初始没有 pricing.json，应返回空规则表。
	res, err := http.Get(srv.URL + "/dashboard/api/pricing")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Rules []map[string]any `json:"rules"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(got.Rules) != 0 {
		t.Fatalf("初始规则数 = %d, want 0", len(got.Rules))
	}

	// 保存规则。
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/dashboard/api/pricing",
		strings.NewReader(`{"rules":[{"name":"std","input":1,"output":2}]}`))
	req.Header.Set("Content-Type", "application/json")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("保存计费规则状态码 = %d: %s", res.StatusCode, body)
	}
	if _, err := os.Stat(holder.PricingPath()); err != nil {
		t.Fatalf("pricing.json 未生成: %v", err)
	}

	// 给模型绑定规则。
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/dashboard/api/model-pricing",
		strings.NewReader(`{"model":"m1","pricing":"std"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var st modelState
	if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("绑定模型计费规则状态码 = %d", res.StatusCode)
	}
	if len(st.Models) != 1 || st.Models[0].Pricing != "std" {
		t.Errorf("模型计费规则 = %+v, want std", st.Models)
	}
	if len(st.PricingRules) != 1 || st.PricingRules[0] != "std" {
		t.Errorf("模型页规则列表 = %v, want [std]", st.PricingRules)
	}
}
