package ssh

import (
	"errors"
	"testing"
)

func TestIsTransientDialError(t *testing.T) {
	transient := []string{
		"连接SSH服务器失败: ssh: handshake failed: read tcp 192.168.31.207:52873->103.236.84.213:49384: wsarecv: An existing connection was forcibly closed by the remote host.",
		"连接SSH服务器失败: ssh: handshake failed: EOF",
		"连接SSH服务器失败: ssh: handshake failed: read tcp 10.0.0.2:5000->10.0.0.9:22: read: connection reset by peer",
		"连接SSH服务器失败: ssh: handshake failed: write tcp 10.0.0.2:5000->10.0.0.9:22: write: broken pipe",
	}
	for _, s := range transient {
		if !isTransientDialError(errors.New(s)) {
			t.Errorf("应判定为可重试，实际否可重试: %s", s)
		}
	}

	permanent := []string{
		"连接SSH服务器失败: ssh: handshake failed: ssh: unable to authenticate, attempted methods [none password], no supported methods remain",
		"连接SSH服务器失败: ssh: handshake failed: ssh: no common algorithm for client to server cipher; we offered: [aes128-gcm@openssh.com], peer offered: [aes128-cbc]",
		"连接SSH服务器失败: ssh: handshake failed: knownhosts: key mismatch",
		"dial tcp 1.2.3.4:22: i/o timeout",
		"dial tcp 1.2.3.4:22: connect: connection refused",
		"连接SSH服务器失败: ssh: handshake failed: 打开 known_hosts 失败: Access is denied",
	}
	for _, s := range permanent {
		if isTransientDialError(errors.New(s)) {
			t.Errorf("不应判定为可重试，实际被判定为可重试: %s", s)
		}
	}

	if isTransientDialError(nil) {
		t.Error("nil 不应判定为可重试")
	}
}
