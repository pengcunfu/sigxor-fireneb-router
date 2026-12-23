//go:build windows

package daemon

import "testing"

func TestCompleteUTF8Prefix(t *testing.T) {
	full := []byte("已停止 (PID 1)\n")
	if got := completeUTF8Prefix(full); got != len(full) {
		t.Fatalf("完整字符串应全部返回: got %d, want %d", got, len(full))
	}

	// 截断最后一个多字节字符（「止」取前 2 个字节），只返回前面的完整部分。
	truncated := append([]byte("已停"), []byte("止")[:2]...)
	want := len([]byte("已停"))
	if got := completeUTF8Prefix(truncated); got != want {
		t.Fatalf("截断字符应被保留: got %d, want %d", got, want)
	}
	if got := completeUTF8Prefix([]byte{}); got != 0 {
		t.Fatalf("空切片应返回 0: got %d", got)
	}
}
