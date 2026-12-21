package ssh

import (
	"path/filepath"
	"testing"
	"time"
)

func newTestService(t *testing.T) *SSHService {
	t.Helper()
	dir := t.TempDir()
	gm := &GroupManager{
		groups:   map[string]*SSHGroup{"group-1": {ID: "group-1", Name: "默认分组", IsDefault: true}},
		nextID:   2,
		dataFile: filepath.Join(dir, "groups.json"),
	}
	return &SSHService{
		clients: make(map[string]*SSHClient),
		storage: &StorageManager{
			connections: make(map[string]*ConnectionInfo),
			dataFile:    filepath.Join(dir, "connections.json"),
			cipher:      &aesCipher{key: make([]byte, 32)},
		},
		groupManager:     gm,
		reconnectConfigs: make(map[string]*SSHConfig),
		reconnecting:     make(map[string]bool),
		shellSessions:    make(map[string]bool),
	}
}

// 连接「已保存的连接」时应复用原记录，不能再新建一条重复记录。
// 之前每次 quickConnect 都用 generateConnectionID() 新建，导致同一台服务器在
// 保存区出现多条（用户反馈的「保存区混乱」）。
func TestFindSavedConnectionReusesRecord(t *testing.T) {
	s := newTestService(t)

	saved := &ConnectionInfo{
		ID:       "conn_saved_1",
		Name:     "生产服务器",
		Host:     "192.0.2.30",
		Port:     22,
		Username: "root",
		Saved:    true,
	}
	if err := s.storage.AddConnection(saved); err != nil {
		t.Fatalf("AddConnection 失败: %v", err)
	}
	if err := s.storage.MarkAsSaved(saved.ID); err != nil {
		t.Fatalf("MarkAsSaved 失败: %v", err)
	}

	got := s.findReusableConnection("192.0.2.30", 22, "root")
	if got == nil {
		t.Fatal("应能找到已保存的记录")
	}
	if got.ID != saved.ID {
		t.Fatalf("应复用已保存记录的 ID，实际拿到 %s", got.ID)
	}

	// 未保存过的连接找不到，会走临时连接
	if s.findReusableConnection("192.0.2.31", 22, "root") != nil {
		t.Fatal("未保存过的地址不应命中已有记录")
	}
}

// 同一台服务器已有临时记录时，再次连接也应复用它，不再新建一条
// （否则「缓存」区会越连越多）。
func TestFindReusableConnectionReusesCached(t *testing.T) {
	s := newTestService(t)

	temp := &ConnectionInfo{ID: "conn_temp_1", Host: "192.0.2.60", Port: 22, Username: "root"}
	if err := s.storage.AddConnection(temp); err != nil { // Saved=false
		t.Fatalf("AddConnection 失败: %v", err)
	}

	got := s.findReusableConnection("192.0.2.60", 22, "root")
	if got == nil || got.ID != temp.ID {
		t.Fatalf("应复用已有的临时记录 %s，实际 %v", temp.ID, got)
	}
}

// 已保存的连接在线状态必须按真实 connID 判定：
// 同 host:port:username 的其他历史记录不应该被标成 connected。
func TestGetAllConnectionsOnlineByConnID(t *testing.T) {
	s := newTestService(t)

	// 两条已保存记录指向同一台服务器（历史遗留的重复记录）
	a := &ConnectionInfo{ID: "conn_a", Host: "192.0.2.40", Port: 22, Username: "root"}
	b := &ConnectionInfo{ID: "conn_b", Host: "192.0.2.40", Port: 22, Username: "root"}
	for _, c := range []*ConnectionInfo{a, b} {
		if err := s.storage.AddConnection(c); err != nil {
			t.Fatalf("AddConnection 失败: %v", err)
		}
		if err := s.storage.MarkAsSaved(c.ID); err != nil {
			t.Fatalf("MarkAsSaved 失败: %v", err)
		}
	}

	// 只有 conn_a 真的连上了
	s.clients["conn_a"] = &SSHClient{config: &SSHConfig{Host: "192.0.2.40", Port: 22, Username: "root"}}

	got := map[string]string{}
	for _, c := range s.GetAllConnections() {
		got[c.ID] = c.Status
	}
	if got["conn_a"] != "connected" {
		t.Errorf("conn_a 应为 connected，实际 %s", got["conn_a"])
	}
	if got["conn_b"] != "disconnected" {
		t.Errorf("conn_b 未被连接，应为 disconnected，实际 %s", got["conn_b"])
	}
}

// 侧边栏「关闭连接」：连接的 connID 用的是已保存记录的 ID，Disconnect 必须能命中，
// 断开后状态回到 disconnected，但记录本身不能被删掉。
func TestDisconnectBySavedConnID(t *testing.T) {
	s := newTestService(t)

	saved := &ConnectionInfo{ID: "conn_saved_x", Host: "192.0.2.70", Port: 22, Username: "root"}
	if err := s.storage.AddConnection(saved); err != nil {
		t.Fatal(err)
	}
	if err := s.storage.MarkAsSaved(saved.ID); err != nil {
		t.Fatal(err)
	}

	// 连接「已保存的连接」时复用记录 ID 作为 connID
	s.mu.Lock()
	s.clients[saved.ID] = &SSHClient{config: &SSHConfig{Host: "192.0.2.70", Port: 22, Username: "root"}}
	s.mu.Unlock()

	statusOf := func(id string) string {
		for _, c := range s.GetAllConnections() {
			if c.ID == id {
				return c.Status
			}
		}
		return ""
	}
	if st := statusOf(saved.ID); st != "connected" {
		t.Fatalf("应为 connected，实际 %s", st)
	}

	if err := s.Disconnect(saved.ID); err != nil {
		t.Fatalf("Disconnect 失败: %v", err)
	}
	if st := statusOf(saved.ID); st != "disconnected" {
		t.Fatalf("断开后应为 disconnected，实际 %s", st)
	}
	if _, err := s.storage.GetConnection(saved.ID); err != nil {
		t.Fatalf("已保存记录不应在断开后被删除: %v", err)
	}
}

// Disconnect 曾在持有 s.mu 写锁的情况下调用 broadcastConnections
// -> GetAllConnections -> s.mu.RLock()，Go 的 RWMutex 不可重入 → 永久阻塞，
// 侧边栏「关闭连接」点了没反应就是这个原因。这里防止回归。
func TestDisconnectDoesNotDeadlock(t *testing.T) {
	s := newTestService(t)
	c := &ConnectionInfo{ID: "conn_lock_test", Host: "192.0.2.80", Port: 22, Username: "root"}
	if err := s.storage.AddConnection(c); err != nil {
		t.Fatal(err)
	}
	s.clients[c.ID] = &SSHClient{config: &SSHConfig{Host: "192.0.2.80", Port: 22, Username: "root"}}

	done := make(chan struct{})
	go func() {
		_ = s.Disconnect(c.ID)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Disconnect 超时未返回（疑似持锁重入死锁）")
	}

	// 锁应已释放
	acquired := make(chan struct{})
	go func() {
		s.mu.RLock()
		s.mu.RUnlock()
		close(acquired)
	}()
	select {
	case <-acquired:
	case <-time.After(2 * time.Second):
		t.Fatal("Disconnect 后 s.mu 未释放")
	}
}

// 侧边栏「关闭连接」后，SSH 页面的标签页来自分组（GetGroupConnectionInfos），
// 所以 Disconnect 必须把连接从分组里摘掉，否则标签页会一直留着。
func TestDisconnectRemovesFromGroup(t *testing.T) {
	s := newTestService(t)

	c := &ConnectionInfo{ID: "conn_group_1", Host: "192.0.2.100", Port: 22, Username: "root", Saved: true}
	if err := s.storage.AddConnection(c); err != nil {
		t.Fatal(err)
	}
	if err := s.storage.MarkAsSaved(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.groupManager.AddConnectionToGroup("group-1", c.ID); err != nil {
		t.Fatal(err)
	}
	s.clients[c.ID] = &SSHClient{config: &SSHConfig{Host: "192.0.2.100", Port: 22, Username: "root"}}

	// 连接在分组里，标签页才会显示
	if infos := s.GetGroupConnectionInfos("group-1"); len(infos) != 1 {
		t.Fatalf("断开前分组应有 1 条连接，实际 %d", len(infos))
	}

	if err := s.Disconnect(c.ID); err != nil {
		t.Fatalf("Disconnect 失败: %v", err)
	}

	if infos := s.GetGroupConnectionInfos("group-1"); len(infos) != 0 {
		t.Fatalf("关闭连接后应从分组摘掉，否则 SSH 标签页还在（实际还剩 %d 条）", len(infos))
	}
	// 分组本身要保留（默认分组不能被删掉），连接配置也要保留
	if g := s.groupManager.GetGroup("group-1"); g == nil {
		t.Fatal("默认分组不应被删除")
	}
	if _, err := s.storage.GetConnection(c.ID); err != nil {
		t.Fatalf("断开不应删除连接配置: %v", err)
	}
}

// 标签页上的 ✕ 走的是 Disconnect。如果这条连接已经断开（s.clients 里没有，
// 例如网络掉线后再点子标签的 ✕），Disconnect 也必须把它从分组摘掉，
// 否则 500ms 后后端广播 ssh:group-updated 会把它又加回标签页。
func TestDisconnectDetachesAlreadyDisconnected(t *testing.T) {
	s := newTestService(t)

	c := &ConnectionInfo{ID: "conn_group_2", Host: "192.0.2.101", Port: 22, Username: "root", Saved: true}
	if err := s.storage.AddConnection(c); err != nil {
		t.Fatal(err)
	}
	if err := s.storage.MarkAsSaved(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.groupManager.AddConnectionToGroup("group-1", c.ID); err != nil {
		t.Fatal(err)
	}
	// 故意不放进 s.clients：模拟这条连接已经断开

	if err := s.Disconnect(c.ID); err != nil {
		t.Fatalf("Disconnect 失败: %v", err)
	}
	if infos := s.GetGroupConnectionInfos("group-1"); len(infos) != 0 {
		t.Fatalf("已断开的连接也应从分组摘掉（实际还剩 %d 条）", len(infos))
	}
}

// 点标签 ✕ 只应该摘掉「这一条」连接，同组里其他标签不受影响。
func TestDisconnectKeepsOtherGroupMembers(t *testing.T) {
	s := newTestService(t)

	keep := &ConnectionInfo{ID: "conn_keep", Host: "192.0.2.102", Port: 22, Username: "root", Saved: true}
	drop := &ConnectionInfo{ID: "conn_drop", Host: "192.0.2.103", Port: 22, Username: "root", Saved: true}
	for _, c := range []*ConnectionInfo{keep, drop} {
		if err := s.storage.AddConnection(c); err != nil {
			t.Fatal(err)
		}
		if err := s.storage.MarkAsSaved(c.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.groupManager.AddConnectionToGroup("group-1", c.ID); err != nil {
			t.Fatal(err)
		}
		s.clients[c.ID] = &SSHClient{config: &SSHConfig{Host: c.Host, Port: 22, Username: "root"}}
	}

	if err := s.Disconnect(drop.ID); err != nil {
		t.Fatalf("Disconnect 失败: %v", err)
	}

	infos := s.GetGroupConnectionInfos("group-1")
	if len(infos) != 1 || infos[0].ID != keep.ID {
		t.Fatalf("只应摘掉 drop，keep 应保留，实际: %v", infos)
	}
	if g := s.groupManager.GetGroup("group-1"); g == nil {
		t.Fatal("分组本身不应被删除")
	}
}
