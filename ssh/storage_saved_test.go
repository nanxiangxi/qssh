package ssh

import (
	"os"
	"path/filepath"
	"testing"
)

// 产品设计：连接成功后只进入内存（临时连接），**不做自动保存**。
// 是否落盘完全由用户手工触发（右下角保存按钮 / 侧边栏右键「保存到本地」）。
// 曾经把 AddConnection 的 Saved 强制置 false 去掉过，导致每次连接都自动存一条，
// 保存区越连越多 —— 这个测试防止再次退化。
func TestAddConnectionIsNotAutoSaved(t *testing.T) {
	dir := t.TempDir()
	sm := &StorageManager{
		connections: make(map[string]*ConnectionInfo),
		dataFile:    filepath.Join(dir, "connections.json"),
		cipher:      &aesCipher{key: make([]byte, 32)},
	}

	conn := &ConnectionInfo{
		ID:       "conn_test_new",
		Name:     "新连接",
		Host:     "192.0.2.10",
		Port:     22,
		Username: "tester",
		Password: "secret",
		Saved:    true, // 即便调用方传了 true，也必须被强制成「未保存」
	}
	if err := sm.AddConnection(conn); err != nil {
		t.Fatalf("AddConnection 失败: %v", err)
	}

	if sm.connections[conn.ID].Saved {
		t.Fatal("新建连接被自动标记为已保存 —— 必须由用户手工保存")
	}

	// 不应该落盘（临时连接不写文件）
	data, err := os.ReadFile(sm.dataFile)
	if err == nil && len(data) > 0 && string(data) != "null" {
		t.Fatalf("新建连接不应自动落盘，实际写入了: %s", string(data))
	}
}

// 手工保存之后才应该落盘，并且重启（重新加载）后还在。
func TestMarkAsSavedPersists(t *testing.T) {
	dir := t.TempDir()
	dataFile := filepath.Join(dir, "connections.json")
	sm := &StorageManager{
		connections: make(map[string]*ConnectionInfo),
		dataFile:    dataFile,
		cipher:      &aesCipher{key: make([]byte, 32)},
	}

	conn := &ConnectionInfo{ID: "conn_test_manual", Name: "手工保存", Host: "192.0.2.20", Port: 22, Username: "t", Password: "p"}
	if err := sm.AddConnection(conn); err != nil {
		t.Fatalf("AddConnection 失败: %v", err)
	}
	if err := sm.MarkAsSaved(conn.ID); err != nil {
		t.Fatalf("MarkAsSaved 失败: %v", err)
	}

	if !sm.connections[conn.ID].Saved {
		t.Fatal("MarkAsSaved 之后 Saved 应为 true")
	}
	data, err := os.ReadFile(dataFile)
	if err != nil || len(data) == 0 {
		t.Fatalf("手工保存后应写入连接文件: err=%v len=%d", err, len(data))
	}

	// 重新加载应能读回
	sm2 := &StorageManager{
		connections: make(map[string]*ConnectionInfo),
		dataFile:    dataFile,
		cipher:      &aesCipher{key: make([]byte, 32)},
	}
	sm2.loadConnections()
	if _, ok := sm2.connections[conn.ID]; !ok {
		t.Fatal("手工保存的连接重启后应仍然存在")
	}
}

// v0.4.3 曾误把「连接即保存」当成产品行为，导致同一台服务器在保存区堆出多条
// 重复记录（用户反馈的「保存区混乱」）。加载时应自动清理，保留最早的一条。
func TestLoadConnectionsDedupesSaved(t *testing.T) {
	dir := t.TempDir()
	dataFile := filepath.Join(dir, "connections.json")
	sm := &StorageManager{
		connections: make(map[string]*ConnectionInfo),
		dataFile:    dataFile,
		cipher:      &aesCipher{key: make([]byte, 32)},
	}

	// 三条指向同一台服务器的已保存记录（ID 按时间先后排列）
	for _, id := range []string{"conn_1000_1", "conn_2000_2", "conn_3000_3"} {
		c := &ConnectionInfo{ID: id, Name: "重复服务器", Host: "192.0.2.50", Port: 22, Username: "root", Saved: true}
		if err := sm.AddConnection(c); err != nil {
			t.Fatalf("AddConnection 失败: %v", err)
		}
		if err := sm.MarkAsSaved(id); err != nil {
			t.Fatalf("MarkAsSaved 失败: %v", err)
		}
	}

	// 重新加载（触发去重）
	sm2 := &StorageManager{
		connections: make(map[string]*ConnectionInfo),
		dataFile:    dataFile,
		cipher:      &aesCipher{key: make([]byte, 32)},
	}
	sm2.loadConnections()

	var got []string
	for _, c := range sm2.GetAllConnections() {
		if c.Saved && c.Host == "192.0.2.50" {
			got = append(got, c.ID)
		}
	}
	if len(got) != 1 {
		t.Fatalf("去重后应只剩 1 条，实际 %d: %v", len(got), got)
	}
	if got[0] != "conn_1000_1" {
		t.Fatalf("应保留最早的一条 conn_1000_1，实际保留 %s", got[0])
	}
}
