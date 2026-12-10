package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ccproxy/internal/config"
	"ccproxy/internal/keys"
)

func TestKeyAPI(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	raw := `{
  "listen": "127.0.0.1:4169",
  "default_provider": "deepseek",
  "models": {
    "deepseek-flash": "deepseek",
    "minimax-m3": "minimax"
  },
  "providers": {
    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" },
    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
  },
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
	ks, err := keys.Load(filepath.Join(dir, "keys.json"))
	if err != nil {
		t.Fatal(err)
	}

	handler, err := NewHandler(filepath.Join(dir, "calls.jsonl"), WithConfig(holder), WithKeys(ks))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	getState := func() keyState {
		t.Helper()
		res, err := http.Get(srv.URL + "/dashboard/api/keys")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(res.Body)
			t.Fatalf("GET keys = %d: %s", res.StatusCode, body)
		}
		var st keyState
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}

	st := getState()
	if !st.Available || st.Enforced {
		t.Fatalf("初始状态 = %+v", st)
	}
	if len(st.Keys) != 0 {
		t.Fatalf("初始凭证数 = %d, want 0", len(st.Keys))
	}
	if !st.RequireKey {
		t.Error("省略 require_key 时应默认开启")
	}
	if st.Connect.BaseURL != "http://127.0.0.1:4169" {
		t.Errorf("base_url = %q", st.Connect.BaseURL)
	}
	if st.Connect.OpenAIBaseURL != "http://127.0.0.1:4169/v1" {
		t.Errorf("openai_base_url = %q", st.Connect.OpenAIBaseURL)
	}
	if len(st.Connect.Models) != 3 || st.Connect.Models[0] != "auto" {
		t.Errorf("models = %v", st.Connect.Models)
	}

	expires := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	res, err := http.Post(srv.URL+"/dashboard/api/keys", "application/json",
		strings.NewReader(`{"name":"我的客户端","expires_at":"`+expires+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("POST keys = %d: %s", res.StatusCode, body)
	}
	var created struct {
		Ok    bool     `json:"ok"`
		Key   keyView  `json:"key"`
		State keyState `json:"state"`
	}
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if !created.Ok || created.Key.Token == "" {
		t.Fatalf("创建结果 = %+v", created)
	}
	if !strings.HasPrefix(created.Key.Token, keys.TokenPrefix) {
		t.Errorf("token = %q", created.Key.Token)
	}
	if !created.State.Enforced {
		t.Fatal("创建凭证后应开启鉴权")
	}
	if created.Key.Status != keys.StatusActive {
		t.Errorf("新凭证状态 = %q", created.Key.Status)
	}
	if created.Key.ExpiresAt == nil {
		t.Error("应返回到期时间")
	}

	// 用生成的 token 能通过代理校验。
	if _, reason := ks.Validate(created.Key.Token); reason != "" {
		t.Fatalf("Validate reason = %q", reason)
	}

	res, err = http.Post(srv.URL+"/dashboard/api/keys/"+created.Key.ID+"/revoke", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("吊销 = %d: %s", res.StatusCode, body)
	}
	var revoked struct {
		Key keyView `json:"key"`
	}
	if err := json.NewDecoder(res.Body).Decode(&revoked); err != nil {
		t.Fatal(err)
	}
	if revoked.Key.Status != keys.StatusRevoked {
		t.Errorf("吊销后状态 = %q", revoked.Key.Status)
	}
	if _, reason := ks.Validate(created.Key.Token); reason != keys.ReasonRevoked {
		t.Errorf("吊销后 Validate reason = %q", reason)
	}

	res, err = http.Post(srv.URL+"/dashboard/api/keys", "application/json",
		strings.NewReader(`{"name":"过去","expires_at":"2000-01-01T00:00:00Z"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("过去时间 status = %d, want 400", res.StatusCode)
	}

	// 开关：关闭后即使存在凭证记录也不再拦截，重新打开立即恢复。
	putEnforcement := func(value bool) keyState {
		t.Helper()
		req, err := http.NewRequest("PUT", srv.URL+"/dashboard/api/keys/enforcement",
			strings.NewReader(fmt.Sprintf(`{"require_key":%t}`, value)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(res.Body)
			t.Fatalf("PUT enforcement = %d: %s", res.StatusCode, body)
		}
		var out struct {
			Ok    bool     `json:"ok"`
			State keyState `json:"state"`
		}
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if !out.Ok {
			t.Fatal("切换开关未返回 ok")
		}
		return out.State
	}

	if st := putEnforcement(false); st.RequireKey || st.Enforced {
		t.Fatalf("关闭开关后状态 = %+v", st)
	}
	// 开关写进配置文件，重新加载后仍然是关闭的。
	reloaded, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.RequireKeyEnabled() {
		t.Error("配置文件中的 require_key 未关闭")
	}

	if st := putEnforcement(true); !st.RequireKey || !st.Enforced {
		t.Fatalf("重新开启后状态 = %+v", st)
	}
}
