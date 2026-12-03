package web

import (
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ccproxy/internal/stats"
)

// recordCache 缓存面板要用的调用记录快照。
//
// SQLite 存储按自增 id 做增量追加：每次刷新只读新增记录，
// 不必把整张表重新扫一遍（3 万行全表读取约 120ms，而 SSE 会在每条记录后触发刷新）。
// 旧版 JSONL 存储没有 id，退化为每次完整读取。
//
// 并发：records 只在本文件的方法里、持锁追加；对外返回后只读。
// 后续 append 即使复用底层数组，也只会写到调用方切片长度之外的位置，
// 不会改动调用方已经拿到的元素。
type recordCache struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	records []stats.CallRecord

	// firstID / lastID 是快照覆盖的 id 范围；与库里的 MIN/MAX 比对，
	// 能发现「清空」「旧记录被删」「库被替换」等情况，从而整体重建。
	firstID int64
	lastID  int64

	// recorderVer 是上次同步时 record 的写入版本。桌面应用里 recorder 就在本进程，
	// 版本没变时连 COUNT/MAX 都不用查，直接返回快照（零 IO）。
	recorderVer uint64
	hasRecorder bool

	// sig 是上次同步时库文件的大小 / 修改时间。
	// 外部进程（CLI 清空、另一个实例）改库时签名会变，据此重建快照。
	sig string

	// gen 每次快照变化（重建或追加）时自增，供外层判断聚合缓存是否过期。
	gen uint64
}

// Generation 返回快照版本号。
func (c *recordCache) Generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// Records 返回当前统计库的全部记录。
//
// recorderVer 是进程内写入记录的版本号，hasVer 为 false 表示没有进程内 recorder
// （独立 web 模式），此时每次都向库里确认一下。
func (c *recordCache) Records(path string, recorderVer uint64, hasVer bool) []stats.CallRecord {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.loaded || c.path != path {
		c.reloadLocked(path)
		c.syncVersion(recorderVer, hasVer)
		return c.records
	}
	// 进程内版本没变，且库文件签名也没变：不可能有新记录，直接命中。
	// 签名比较能兜住「外部进程写库 / CLI 清空」——此时 recorder 版本不会变。
	sig := stats.StoreSignature(path)
	if hasVer && c.hasRecorder && c.recorderVer == recorderVer && c.sig == sig {
		return c.records
	}
	if strings.EqualFold(filepath.Ext(path), ".jsonl") {
		// 旧格式没有 id，只能每次重读；这类文件通常很小。
		c.reloadLocked(path)
		c.syncVersion(recorderVer, hasVer)
		return c.records
	}

	count, minID, maxID, err := stats.CallRecordCounts(path)
	if err != nil {
		// 库暂时读不到（例如正在迁移）：保持上次快照，避免面板闪成空。
		return c.records
	}
	// 没有新增记录：更新版本标记后直接返回快照。
	if maxID == c.lastID && count == int64(len(c.records)) && minID == c.firstID {
		c.sig = sig
		c.syncVersion(recorderVer, hasVer)
		return c.records
	}
	// 记录被清空 / 删减 / 库被替换时整体重建。
	if maxID < c.lastID || minID != c.firstID || count < int64(len(c.records)) {
		c.reloadLocked(path)
		c.syncVersion(recorderVer, hasVer)
		return c.records
	}
	// 正常追加：只读 id 之后新增的记录。
	added, newMax, err := stats.ReadCallRecordsAfterID(path, c.lastID)
	if err != nil {
		return c.records
	}
	if len(added) > 0 {
		c.records = append(c.records, added...)
		c.lastID = newMax
		c.gen++
	}
	c.sig = sig
	c.syncVersion(recorderVer, hasVer)
	return c.records
}

// syncVersion 记下本次同步使用的进程内版本号。调用方持有锁。
func (c *recordCache) syncVersion(ver uint64, has bool) {
	c.recorderVer = ver
	c.hasRecorder = has
}

// reloadLocked 全量读取。调用方持有锁。
func (c *recordCache) reloadLocked(path string) {
	if strings.EqualFold(filepath.Ext(path), ".jsonl") {
		// 旧格式没有 id；文件很小，直接读。
		records, err := stats.ReadCallRecordsSince(path, time.Time{})
		if err != nil {
			if !c.loaded || c.path != path {
				c.records = nil
			}
			c.path = path
			c.loaded = true
			return
		}
		c.records = records
		c.path = path
		c.loaded = true
		c.firstID, c.lastID = 0, 0
		c.sig = stats.StoreSignature(path)
		c.gen++
		return
	}

	// id 和记录必须出自同一次查询：分开查的话，两次查询之间新写入的记录
	// 会因为 lastID 已经前进而被永久跳过。
	records, minID, maxID, err := stats.ReadCallRecordsWithIDs(path)
	if err != nil {
		// 读失败保留旧快照（首次则为空），等下一次刷新重试。
		if !c.loaded || c.path != path {
			c.records = nil
		}
		c.path = path
		c.loaded = true
		return
	}
	c.records = records
	c.path = path
	c.loaded = true
	c.firstID, c.lastID = minID, maxID
	c.sig = stats.StoreSignature(path)
	c.gen++
}
