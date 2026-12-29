// Package keys 管理 SigXorRouter 燧岚路由 的访问凭证。
//
// 凭证独立保存在配置文件同目录的 JSON 文件里，不写进 config.json：
// 既能随时复制给其他客户端，也不会在面板编辑配置时被一起带出去。
package keys

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ccproxy/internal/brand"
	"ccproxy/internal/confedit"
)

// FileVersion 是凭证文件格式版本，便于以后迁移。
const FileVersion = 1

// TokenPrefix 是生成的凭证前缀，方便在日志或配置里一眼认出来。
const TokenPrefix = "sxr_"

// localKeyName 是一键接入自动创建的本机凭证名。
const localKeyName = "本机接入（自动创建）"

// 凭证状态。
const (
	StatusActive  = "active"
	StatusExpired = "expired"
	StatusRevoked = "revoked"
)

// 校验失败原因。日志里用这些值，不要把 token 写进日志。
const (
	ReasonMissing = "missing"
	ReasonInvalid = "invalid"
	ReasonExpired = "expired"
	ReasonRevoked = "revoked"
)

// ErrNotFound 表示按 id 找不到凭证。
var ErrNotFound = errors.New("凭证不存在")

// Key 是一张访问凭证。
//
// Token 以明文保存在本机文件里，面板才能随时再次复制；
// 文件只对当前用户可读，接口也只接受本机请求。
type Key struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Token      string     `json:"token"`
	Local      bool       `json:"local,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// Status 返回凭证当前状态。
func (k Key) Status(now time.Time) string {
	if k.RevokedAt != nil {
		return StatusRevoked
	}
	if k.ExpiresAt != nil && !now.Before(*k.ExpiresAt) {
		return StatusExpired
	}
	return StatusActive
}

// Active 判断凭证当前是否可用。
func (k Key) Active(now time.Time) bool {
	return k.Status(now) == StatusActive
}

// fileData 是凭证文件的磁盘结构。
type fileData struct {
	Version int   `json:"version"`
	Keys    []Key `json:"keys"`
}

// Store 是线程安全的凭证集合，变更会立即落盘。
type Store struct {
	mu   sync.RWMutex
	path string
	keys []Key

	// lastTouchSave 控制最近使用时间的落盘频率，避免每个请求都写文件。
	lastTouchSave time.Time
}

// KeysFileName 是凭证文件名，与配置文件放在同一目录。
const KeysFileName = "keys.json"

// PathForConfig 返回与配置文件配套的凭证文件路径：配置文件同目录的 keys.json。
// 旧版 fireneb-router-<配置名>-keys.json 会在首次访问时自动迁移为 keys.json。
func PathForConfig(cfgPath string) string {
	dir := filepath.Dir(cfgPath)
	cur := filepath.Join(dir, KeysFileName)
	migrateLegacyKeys(cfgPath, cur)
	return cur
}

// LegacyPathForConfig 返回上一版凭证文件路径，例如
// config.json → fireneb-router-config-keys.json。
func LegacyPathForConfig(cfgPath string) string {
	return legacyKeysPathForPrefix(cfgPath, brand.LegacyPIDPrefix)
}

// legacyKeysPathForPrefix 返回指定旧前缀的凭证文件路径。
func legacyKeysPathForPrefix(cfgPath, prefix string) string {
	base := filepath.Base(cfgPath)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	if base == "" {
		base = "config"
	}
	return filepath.Join(filepath.Dir(cfgPath), prefix+"-"+base+"-keys.json")
}

// migrateLegacyKeys 在 keys.json 不存在时把旧版凭证文件改名过去，
// 避免升级后找不到凭证导致强制校验失效。
func migrateLegacyKeys(cfgPath, cur string) {
	if _, err := os.Stat(cur); err == nil {
		return
	}
	for _, old := range []string{
		LegacyPathForConfig(cfgPath),
		legacyKeysPathForPrefix(cfgPath, brand.OlderPIDPrefix),
	} {
		if old == cur {
			continue
		}
		if _, err := os.Stat(old); err != nil {
			continue
		}
		_ = os.Rename(old, cur)
		if _, err := os.Stat(old + ".bak"); err == nil {
			if _, err := os.Stat(cur + ".bak"); os.IsNotExist(err) {
				_ = os.Rename(old+".bak", cur+".bak")
			}
		}
		return
	}
}

// Load 读取凭证文件。文件不存在时返回空集合，不会创建文件。
func Load(path string) (*Store, error) {
	s := &Store{path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, fmt.Errorf("读取凭证文件失败: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return s, nil
	}
	var fd fileData
	if err := json.Unmarshal(data, &fd); err != nil {
		return nil, fmt.Errorf("解析凭证文件 %s 失败: %w", path, err)
	}
	for _, k := range fd.Keys {
		if strings.TrimSpace(k.ID) == "" || strings.TrimSpace(k.Token) == "" {
			continue
		}
		k.Name = strings.TrimSpace(k.Name)
		k.Token = strings.TrimSpace(k.Token)
		s.keys = append(s.keys, k)
	}
	return s, nil
}

// Path 返回凭证文件路径。
func (s *Store) Path() string {
	return s.path
}

// Enforced 表示凭证文件里是否出现过凭证记录。
//
// 只要存在过记录（包括已吊销、已过期）就为 true：
// 吊销最后一张凭证后代理仍会拒绝请求，不会悄悄退回无鉴权状态。
// 是否真正校验还取决于配置项 require_key；要彻底关闭校验，
// 在面板关掉开关，或停止程序后删除凭证文件。
func (s *Store) Enforced() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.keys) > 0
}

// List 返回全部凭证，新创建的在前。
func (s *Store) List() []Key {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Key, len(s.keys))
	copy(out, s.keys)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

// Create 新建一张凭证。expiresAt 为 nil 表示永不过期。
func (s *Store) Create(name string, expiresAt *time.Time) (Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createLocked(name, expiresAt, false)
}

// EnsureLocalToken 返回一键接入使用的本机凭证，没有可用凭证时自动创建。
//
// 自动创建的凭证会出现在面板列表里，可以单独吊销；
// 吊销后再次一键接入会生成一张新的本机凭证。
func (s *Store) EnsureLocalToken() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for i := range s.keys {
		if s.keys[i].Local && s.keys[i].Active(now) {
			return s.keys[i].Token, nil
		}
	}
	k, err := s.createLocked(localKeyName, nil, true)
	if err != nil {
		return "", err
	}
	return k.Token, nil
}

// Revoke 吊销一张凭证。重复吊销不会报错。
func (s *Store) Revoke(id string) (Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.keys {
		if s.keys[i].ID != id {
			continue
		}
		if s.keys[i].RevokedAt != nil {
			return s.keys[i], nil
		}
		now := time.Now()
		s.keys[i].RevokedAt = &now
		if err := s.saveLocked(); err != nil {
			s.keys[i].RevokedAt = nil
			return Key{}, err
		}
		return s.keys[i], nil
	}
	return Key{}, ErrNotFound
}

// Validate 校验 token，成功时返回对应凭证。
// reason 为空表示通过，否则是 ReasonMissing / ReasonInvalid / ReasonExpired / ReasonRevoked。
func (s *Store) Validate(token string) (Key, string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Key{}, ReasonMissing
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	for i := range s.keys {
		k := &s.keys[i]
		if !secureEqual(k.Token, token) {
			continue
		}
		switch k.Status(now) {
		case StatusActive:
			return *k, ""
		case StatusRevoked:
			return *k, ReasonRevoked
		case StatusExpired:
			return *k, ReasonExpired
		}
	}
	return Key{}, ReasonInvalid
}

// Touch 记录凭证最近一次被使用的时间。
// 写盘最多每分钟一次，避免模型请求把磁盘写满。
func (s *Store) Touch(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	found := false
	for i := range s.keys {
		if s.keys[i].ID == id {
			s.keys[i].LastUsedAt = &now
			found = true
			break
		}
	}
	if !found || now.Sub(s.lastTouchSave) < time.Minute {
		return
	}
	s.lastTouchSave = now
	_ = s.saveLocked()
}

// createLocked 在已持锁的情况下生成并保存一张凭证。
func (s *Store) createLocked(name string, expiresAt *time.Time, local bool) (Key, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "访问凭证"
	}
	if r := []rune(name); len(r) > 64 {
		name = string(r[:64])
	}
	token, err := newToken()
	if err != nil {
		return Key{}, fmt.Errorf("生成凭证失败: %w", err)
	}
	id, err := newID()
	if err != nil {
		return Key{}, fmt.Errorf("生成凭证 ID 失败: %w", err)
	}
	now := time.Now()
	k := Key{
		ID:        id,
		Name:      name,
		Token:     token,
		Local:     local,
		CreatedAt: now,
	}
	if expiresAt != nil {
		if !expiresAt.After(now) {
			return Key{}, fmt.Errorf("到期时间必须晚于当前时间")
		}
		at := *expiresAt
		k.ExpiresAt = &at
	}
	s.keys = append([]Key{k}, s.keys...)
	if err := s.saveLocked(); err != nil {
		s.keys = s.keys[1:]
		return Key{}, err
	}
	return k, nil
}

// saveLocked 把当前凭证写入磁盘。调用方必须持写锁。
func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(fileData{Version: FileVersion, Keys: s.keys}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if dir := filepath.Dir(s.path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("创建凭证目录失败: %w", err)
		}
	}
	if old, err := os.ReadFile(s.path); err == nil && len(old) > 0 {
		_ = os.WriteFile(s.path+".bak", old, 0o600)
	}
	if err := confedit.WriteFileAtomic(s.path, data); err != nil {
		return fmt.Errorf("写入凭证文件失败: %w", err)
	}
	return nil
}

// newToken 生成 sxr_ 前缀的随机凭证（32 字节随机数）。
func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return TokenPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// newID 生成 8 字节随机 ID，用于列表操作。
func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// secureEqual 以常量时间比较 token，避免按字符提前返回。
func secureEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
