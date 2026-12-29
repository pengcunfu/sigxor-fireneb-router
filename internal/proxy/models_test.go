package proxy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fireneb/fireneb-router/internal/logx"
)

// newModelsTestProxy 构造一份含多个模型映射的代理，供模型列表接口测试使用。
func newModelsTestProxy(t *testing.T) http.Handler {
	t.Helper()
	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "auto_model": "auto",
	  "models": {
	    "deepseek-flash": { "provider": "p", "context_length": 128000 },
	    "minimax-m3": { "provider": "q" }
	  },
	  "providers": {
	    "p": { "protocols": { "chat": { "base_url": "http://p.example" } } },
	    "q": { "protocols": { "chat": { "base_url": "http://q.example" } } }
	  },
	  "windows": []
	}`)
	return NewProxy(cfg, logx.NewWriterLogger(io.Discard))
}

func TestModelListOpenAI(t *testing.T) {
	h := newModelsTestProxy(t)
	for _, path := range []string{"/v1/models", "/models"} {
		t.Run(path, func(t *testing.T) {
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
			}
			if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
				t.Errorf("Content-Type = %q", ct)
			}
			var got openAIModelList
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
				t.Fatalf("响应不是合法 JSON: %v (%s)", err, rr.Body.String())
			}
			if got.Object != "list" {
				t.Errorf("object = %q, want list", got.Object)
			}
			wantIDs := []string{"auto", "deepseek-flash", "minimax-m3"}
			if len(got.Data) != len(wantIDs) {
				t.Fatalf("模型数 = %d, want %d: %+v", len(got.Data), len(wantIDs), got.Data)
			}
			for i, want := range wantIDs {
				if got.Data[i].ID != want {
					t.Errorf("data[%d].id = %q, want %q", i, got.Data[i].ID, want)
				}
				if got.Data[i].Object != "model" {
					t.Errorf("data[%d].object = %q, want model", i, got.Data[i].Object)
				}
			}
			if got.Data[0].OwnedBy != "fireneb-router" {
				t.Errorf("auto 的 owned_by = %q, want fireneb-router", got.Data[0].OwnedBy)
			}
			if got.Data[1].OwnedBy != "p" {
				t.Errorf("deepseek-flash 的 owned_by = %q, want p", got.Data[1].OwnedBy)
			}
			if got.Data[1].ContextLength != 128000 {
				t.Errorf("deepseek-flash 的 context_length = %d, want 128000", got.Data[1].ContextLength)
			}
		})
	}
}

func TestModelListAnthropic(t *testing.T) {
	h := newModelsTestProxy(t)
	req := httptest.NewRequest("GET", "/v1/models", nil)
	req.Header.Set("anthropic-version", "2023-06-01")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	var got anthropicModelList
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("响应不是合法 JSON: %v (%s)", err, rr.Body.String())
	}
	if len(got.Data) != 3 {
		t.Fatalf("模型数 = %d, want 3: %+v", len(got.Data), got.Data)
	}
	if got.HasMore {
		t.Error("has_more = true, want false")
	}
	if got.FirstID == nil || *got.FirstID != "auto" {
		t.Errorf("first_id = %v, want auto", got.FirstID)
	}
	if got.LastID == nil || *got.LastID != "minimax-m3" {
		t.Errorf("last_id = %v, want minimax-m3", got.LastID)
	}
	for _, m := range got.Data {
		if m.Type != "model" {
			t.Errorf("%s 的 type = %q, want model", m.ID, m.Type)
		}
		if m.DisplayName != m.ID {
			t.Errorf("%s 的 display_name = %q", m.ID, m.DisplayName)
		}
		if m.CreatedAt == "" {
			t.Errorf("%s 缺少 created_at", m.ID)
		}
	}
}

func TestAnthropicModelListPagination(t *testing.T) {
	h := newModelsTestProxy(t)
	req := httptest.NewRequest("GET", "/v1/models?limit=1&after_id=auto", nil)
	req.Header.Set("anthropic-version", "2023-06-01")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	var got anthropicModelList
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Data) != 1 || got.Data[0].ID != "deepseek-flash" {
		t.Fatalf("分页结果 = %+v, want [deepseek-flash]", got.Data)
	}
	if !got.HasMore {
		t.Error("has_more = false, want true")
	}
	if got.FirstID == nil || *got.FirstID != "deepseek-flash" || got.LastID == nil || *got.LastID != "deepseek-flash" {
		t.Errorf("分页游标不对: first=%v last=%v", got.FirstID, got.LastID)
	}
}

func TestModelDetail(t *testing.T) {
	h := newModelsTestProxy(t)

	t.Run("OpenAI 已知模型大小写不敏感", func(t *testing.T) {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", "/v1/models/MiniMax-M3", nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
		}
		var got openAIModelItem
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.ID != "minimax-m3" || got.Object != "model" {
			t.Errorf("详情 = %+v", got)
		}
	})

	t.Run("OpenAI 未知模型", func(t *testing.T) {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", "/v1/models/nope", nil))
		if rr.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rr.Code)
		}
		var got struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Error.Code != "model_not_found" {
			t.Errorf("error.code = %q, want model_not_found", got.Error.Code)
		}
	})

	t.Run("Anthropic 未知模型", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/v1/models/nope", nil)
		req.Header.Set("anthropic-version", "2023-06-01")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rr.Code)
		}
		var got struct {
			Type  string `json:"type"`
			Error struct {
				Type string `json:"type"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Type != "error" || got.Error.Type != "not_found_error" {
			t.Errorf("错误结构 = %+v", got)
		}
	})
}

func TestModelListIncludesCustomAutoAlias(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "auto_model": "fast",
	  "models": { "deepseek-flash": "p" },
	  "providers": { "p": { "protocols": { "chat": { "base_url": "http://p.example" } } } }
	}`)
	h := NewProxy(cfg, logx.NewWriterLogger(io.Discard))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/v1/models", nil))
	var got openAIModelList
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []string{"auto", "fast", "deepseek-flash"}
	if len(got.Data) != len(want) {
		t.Fatalf("模型列表 = %+v, want %v", got.Data, want)
	}
	for i := range want {
		if got.Data[i].ID != want[i] {
			t.Errorf("data[%d].id = %q, want %q", i, got.Data[i].ID, want[i])
		}
	}
}
