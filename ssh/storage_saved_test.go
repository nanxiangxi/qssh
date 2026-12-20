package ssh

import (
	"os"
	"path/filepath"
	"testing"
)

// issue #17：连接服务器后关闭软件，连接配置没有保存下来。
// 根因是 StorageManager.AddConnection 强制把 Saved 置为 false，
// 覆盖了 CreateAndConnectWithGroup 传入的 Saved: true，
// 导致 saveLocked() 直接跳过该连接（未保存的临时连接不落盘）。
func TestAddConnectionKeepsSavedFlag(t *testing.T) {
	dir := t.TempDir()
	sm := &StorageManager{
		connections: make(map[string]*ConnectionInfo),
		dataFile:    filepath.Join(dir, "connections.json"),
		cipher:      &aesCipher{key: make([]byte, 32)},
	}

	conn := &ConnectionInfo{
		ID:       "conn_test_saved",
		Name:     "测试连接",
		Host:     "192.0.2.10",
		Port:     22,
		Username: "tester",
		Password: "secret",
		Saved:    true, // CreateAndConnectWithGroup 的意图：连接创建即保存
	}
	if err := sm.AddConnection(conn); err != nil {
		t.Fatalf("AddConnection 失败: %v", err)
	}

	if !sm.connections[conn.ID].Saved {
		t.Fatal("AddConnection 把 Saved 改回了 false —— 新建连接不会落盘，就是 issue #17")
	}

	data, err := os.ReadFile(sm.dataFile)
	if err != nil {
		t.Fatalf("连接文件未生成: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("连接文件为空，连接没有真正落盘")
	}
}

// 未保存（临时）连接仍然不应该落盘，保持原有语义。
func TestAddConnectionUnsavedNotPersisted(t *testing.T) {
	dir := t.TempDir()
	sm := &StorageManager{
		connections: make(map[string]*ConnectionInfo),
		dataFile:    filepath.Join(dir, "connections.json"),
		cipher:      &aesCipher{key: make([]byte, 32)},
	}

	conn := &ConnectionInfo{ID: "conn_test_temp", Host: "192.0.2.11", Port: 22, Username: "t", Saved: false}
	if err := sm.AddConnection(conn); err != nil {
		t.Fatalf("AddConnection 失败: %v", err)
	}
	if sm.connections[conn.ID].Saved {
		t.Fatal("临时连接的 Saved 不应被改成 true")
	}
	data, err := os.ReadFile(sm.dataFile)
	if err == nil && len(data) > 0 && string(data) != "null" {
		t.Fatalf("临时连接不应落盘，实际写入了: %s", string(data))
	}
}
