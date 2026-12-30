package keys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPathForConfig(t *testing.T) {
	cases := map[string]string{
		filepath.Join("a", "config.json"): filepath.Join("a", "keys.json"),
		filepath.Join("a", "router.json"): filepath.Join("a", "keys.json"),
		filepath.Join("a", "config.toml"): filepath.Join("a", "keys.json"),
	}
	for in, want := range cases {
		if got := PathForConfig(in); got != want {
			t.Errorf("PathForConfig(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPathForConfigMigratesLegacyFile(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	legacy := LegacyPathForConfig(cfgPath)
	if legacy != filepath.Join(dir, "fireneb-router-config-keys.json") {
		t.Fatalf("LegacyPathForConfig = %q", legacy)
	}
	if err := os.WriteFile(legacy, []byte(`{"version":1,"keys":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := PathForConfig(cfgPath)
	want := filepath.Join(dir, "keys.json")
	if got != want {
		t.Fatalf("PathForConfig = %q, want %q", got, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("旧凭证文件未导入到 keys.json: %v", err)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Errorf("旧凭证文件 %s 应保持原样（只读导入）: %v", legacy, err)
	}
}

func TestCreateValidateRevoke(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Enforced() {
		t.Fatal("空凭证文件不应开启鉴权")
	}

	k, err := s.Create("我的客户端", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(k.Token, TokenPrefix) {
		t.Fatalf("token = %q，缺少前缀", k.Token)
	}
	if !s.Enforced() {
		t.Fatal("创建凭证后应开启鉴权")
	}

	got, reason := s.Validate(k.Token)
	if reason != "" || got.ID != k.ID {
		t.Fatalf("Validate = %+v, %q", got, reason)
	}
	if _, reason := s.Validate(""); reason != ReasonMissing {
		t.Fatalf("空 token reason = %q, want %q", reason, ReasonMissing)
	}
	if _, reason := s.Validate("sxr_wrong"); reason != ReasonInvalid {
		t.Fatalf("错误 token reason = %q, want %q", reason, ReasonInvalid)
	}

	if _, err := s.Revoke(k.ID); err != nil {
		t.Fatal(err)
	}
	if _, reason := s.Validate(k.Token); reason != ReasonRevoked {
		t.Fatalf("吊销后 reason = %q, want %q", reason, ReasonRevoked)
	}
	if !s.Enforced() {
		t.Fatal("全部吊销后仍应保持鉴权开启")
	}
	if _, err := s.Revoke("missing"); err != ErrNotFound {
		t.Fatalf("吊销不存在的凭证 err = %v, want ErrNotFound", err)
	}

	// 重新加载后状态保持不变。
	s2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, reason := s2.Validate(k.Token); reason != ReasonRevoked {
		t.Fatalf("重新加载后 reason = %q, want %q", reason, ReasonRevoked)
	}
	if len(s2.List()) != 1 {
		t.Fatalf("凭证数量 = %d, want 1", len(s2.List()))
	}
}

func TestExpiry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	k, err := s.Create("短效", nil)
	if err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Second)
	k.ExpiresAt = &expired
	// 直接改内存里的过期时间，模拟时间到期。
	s.mu.Lock()
	s.keys[0] = k
	s.mu.Unlock()

	if _, reason := s.Validate(k.Token); reason != ReasonExpired {
		t.Fatalf("过期后 reason = %q, want %q", reason, ReasonExpired)
	}
	if k.Status(time.Now()) != StatusExpired {
		t.Fatalf("Status = %q, want %q", k.Status(time.Now()), StatusExpired)
	}

	if _, err := s.Create("过去", &expired); err == nil {
		t.Fatal("到期时间早于当前时间时应报错")
	}
}

func TestEnsureLocalToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	tok1, err := s.EnsureLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	tok2, err := s.EnsureLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	if tok1 != tok2 {
		t.Fatalf("重复获取本机凭证应复用同一个 token: %q != %q", tok1, tok2)
	}
	list := s.List()
	if len(list) != 1 || !list[0].Local {
		t.Fatalf("本机凭证列表 = %+v", list)
	}
	if _, reason := s.Validate(tok1); reason != "" {
		t.Fatalf("本机凭证应可用, reason = %q", reason)
	}

	k, reason := s.Validate(tok1)
	if reason != "" {
		t.Fatal(reason)
	}
	if _, err := s.Revoke(k.ID); err != nil {
		t.Fatal(err)
	}
	tok3, err := s.EnsureLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	if tok3 == tok1 {
		t.Fatal("本机凭证吊销后应重新生成")
	}
}

func TestLoadMalformedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	if err := os.WriteFile(path, []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("损坏的凭证文件应返回错误，避免静默关闭鉴权")
	}
}
