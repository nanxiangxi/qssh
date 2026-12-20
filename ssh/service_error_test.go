package ssh

import (
	"errors"
	"testing"
)

func TestFormatSSHError(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			"连接SSH服务器失败: ssh: handshake failed: ssh: unable to authenticate: no supported methods remain",
			"认证失败：用户名或密码错误",
		},
		{
			"连接SSH服务器失败: ssh: handshake failed: knownhosts: key mismatch",
			"主机密钥校验失败：服务器密钥与本地记录不一致（strict 模式下需手动更新 known_hosts）",
		},
		{
			"连接SSH服务器失败: ssh: handshake failed: knownhosts: key is unknown",
			"主机密钥校验失败：未知服务器（strict 模式下拒绝连接）",
		},
		{
			"连接SSH服务器失败: ssh: handshake failed: ssh: no common algorithm for client to server cipher; we offered: [aes128-gcm@openssh.com], peer offered: [aes128-cbc]",
			"加密算法不兼容：服务器与客户端没有共同支持的加密算法，请升级服务器的 SSH 服务",
		},
		{
			"连接SSH服务器失败: ssh: handshake failed: EOF",
			"安全连接失败：服务器关闭了连接（服务器繁忙或不是 SSH 服务），请重试",
		},
		{
			// Windows 上的真实错误：sshd 的 MaxStartups 占满时会随机丢弃新连接
			"连接SSH服务器失败: ssh: handshake failed: read tcp 192.168.31.207:52873->103.236.84.213:49384: wsarecv: An existing connection was forcibly closed by the remote host.",
			"安全连接失败：服务器重置了连接（服务器繁忙或不是 SSH 服务），请重试",
		},
		{
			"连接SSH服务器失败: ssh: handshake failed: read tcp 10.0.0.2:5000->10.0.0.9:22: read: connection reset by peer",
			"安全连接失败：服务器重置了连接（服务器繁忙或不是 SSH 服务），请重试",
		},
		{
			"连接SSH服务器失败: ssh: handshake failed: write tcp 10.0.0.2:5000->10.0.0.9:22: write: broken pipe",
			"安全连接失败：服务器重置了连接（服务器繁忙或不是 SSH 服务），请重试",
		},
		{
			"连接SSH服务器失败: ssh: handshake failed: ssh: disconnect, reason code 2: exceeded max startups",
			"无法与服务器建立安全连接：ssh: disconnect, reason code 2: exceeded max startups",
		},
		{
			"连接SSH服务器失败: ssh: handshake failed: 打开 known_hosts 失败: Access is denied",
			"无法与服务器建立安全连接：打开 known_hosts 失败: Access is denied",
		},
		{
			// 其他握手失败原因也要去掉本机内网地址前缀
			"连接SSH服务器失败: ssh: handshake failed: read tcp 192.168.31.207:52873->103.236.84.213:49384: short read",
			"无法与服务器建立安全连接：short read",
		},
		{
			"dial tcp 1.2.3.4:22: i/o timeout",
			"连接超时：请检查网络连接或服务器地址",
		},
		{
			"dial tcp 1.2.3.4:22: connect: connection refused",
			"连接被拒绝：请检查服务器是否运行SSH服务",
		},
	}

	for _, c := range cases {
		got := formatSSHError(errors.New(c.in)).Error()
		if got != c.want {
			t.Errorf("formatSSHError(%q)\n got: %q\nwant: %q", c.in, got, c.want)
		}
	}
}
