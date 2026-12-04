# Linux 服务端

GOFIPS140=latest CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o bin/proxy.server ./cmd/server

# Mac (darwin arm64) 服务端

CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags="-s -w" -o bin/proxy.server ./cmd/server

# Windows amd64 客户端

GOFIPS140=latest CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o bin/httpd.exe ./cmd/client

# winddows 下cmd进行编译

```bat
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
mkdir bin
go build -ldflags="-s -w" -o bin\httpd.exe ./cmd/client
```
# windows 下powershell进行编译

```powershell
$env:CGO_ENABLED="0"
$env:GOOS="windows"
$env:GOARCH="amd64"
New-Item -ItemType Directory -Force bin
go build -ldflags="-s -w" -o bin\httpd.exe ./cmd/client
```

# Linux arm64 客户端

GOFIPS140=latest CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o bin/httpd ./cmd/client

# test 程序

CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags="-s -w" -o bin/test ./cmd/test

# http2 隧道

./proxy.server -transport http2 -port 8443

# quic 隧道

./proxy.server -transport quic -port 8888

# ssh2 隧道

./proxy.server -transport ssh2 -port 22

Windows client：

# ssh2

httpd.exe -transport ssh2 -server 192.168.1.100:2222 -proto socks5

# quic

httpd.exe -transport quic -proto socks5

httpd.exe -discover=true -transport quic -proto socks5

### 参数说明

- `-transport`：隧道协议，支持 `http2` / `quic` / `ssh2`
- `-proto`：本地代理协议，`socks5` / `connect`
- `-server`：远端隧道地址，自动发现模式下留空
- `-discover`：是否开启内网组播自动发现
- `-discover-timeout`：发现超时时间（秒）

### 放开对应防火墙端口

# ubuntu

sudo ufw allow 10000/tcp

# iptables 原生

sudo iptables -A INPUT -p tcp --dport 10000 -j ACCEPT
sudo iptables -A INPUT -p udp --dport 10000 -j ACCEPT

# 检查设置是否生效

sudo iptables -L IN_work -n
sudo netfilter-persistent save

# macos

# pf 防火墙（mac默认）

sudo pfctl -s rules

# 临时放行简单方案：使用pf配置文件，或者用socket过滤

# 开发调试临时关闭（不推荐长期）

sudo pfctl -d

### 修正 quic 内核UDP buffer 过小的问题

> 2026/12/02 16:18:11 failed to sufficiently increase receive buffer size (was: 208 kiB, wanted: 7168 kiB, got: 416 kiB). See https://github.com/quic-go/quic-go/wiki/UDP-Buffer-Sizes for details.
> 2026/12/02 16:25:50 failed to sufficiently increase send buffer size (was: 208 kiB, wanted: 7168 kiB, got: 416 kiB). See https://github.com/quic-go/quic-go/wiki/UDP-Buffer-Sizes for details.

```bash
# 临时修改生效
sudo sysctl -w net.core.wmem_max=8388608
sudo sysctl -w net.core.wmem_default=8388608
sudo sysctl -w net.core.rmem_max=8388608
sudo sysctl -w net.core.rmem_default=8388608
# 永久生效
sudo nano /etc/sysctl.conf
# 添加两行
net.core.rmem_max = 8388608
net.core.rmem_default = 8388608
net.core.wmem_max = 8388608
net.core.wmem_default = 8388608
sudo sysctl -p
```

# windwos下测试代理是否正常

# socks5：域名在【curl本地（Windows）解析】，再走隧道
curl --socks5 127.0.0.1:53227 https://www.baidu.com

# socks5h：域名交给【代理服务端（Linux虚拟机）】远端解析（推荐你这个场景！）
curl.exe -x socks5h://127.0.0.1:60380 https://www.baidu.com

# http代理
curl -v -x http://127.0.0.1:46121  https://www.baidu.com

# https代理
curl -v -x https://127.0.0.1:55310 https://www.baidu.com --proxy-insecure

# 麒麟系统放开端口限制

```bash
# 清空 filter 表
sudo iptables -F
sudo iptables -X
# 设置默认策略
sudo iptables -P INPUT ACCEPT
sudo iptables -P FORWARD ACCEPT
sudo iptables -P OUTPUT ACCEPT
# 永久生效
sudo netfilter-persistent save
$ run-parts: executing /usr/share/netfilter-persistent/plugins.d/15-ip4tables save
$ run-parts: executing /usr/share/netfilter-persistent/plugins.d/25-ip6tables save

# 查看实时防火墙设置
sudo iptables -L -n -v

$ Chain INPUT (policy ACCEPT 2571 packets, 255K bytes)
$  pkts bytes target     prot opt in     out     source               destination         

$ Chain FORWARD (policy ACCEPT 0 packets, 0 bytes)
$  pkts bytes target     prot opt in     out     source               destination         

$ Chain OUTPUT (policy ACCEPT 2845 packets, 4977K bytes)
$  pkts bytes target     prot opt in     out     source               destination   

# 查看V4限制
sudo cat /etc/iptables/rules.v4

# 查看标志位
sudo systemctl disable --now ufw
$ Synchronizing state of ufw.service with SysV service script with /lib/systemd/systemd-sysv-install.
$ Executing: /lib/systemd/systemd-sysv-install disable ufw
$ Removed /etc/systemd/system/multi-user.target.wants/ufw.service.
```

# 每次重启后 docker 进程都会重新构建iptables，最终解决方案，等 Docker 启动完成之后，再加载你的 INPUT 放行规则。

```bash
sudo touch /etc/systemd/system/host-udp-firewall.service
sudo pluma /etc/systemd/system/host-udp-firewall.service

# host-udp-firewall.service 服务内容
[Unit]
Description=Apply host UDP firewall after docker
After=docker.service
Wants=docker.service

[Service]
Type=oneshot
ExecStart=/bin/bash -c "iptables -I INPUT -s 172.26.0.0/16 -p udp -j ACCEPT; iptables -I INPUT -s 172.26.0.0/16 -p tcp --dport 18686 -j ACCEPT"

[Install]
WantedBy=multi-user.target


# 设置服务开机启动
sudo systemctl daemon-reload
sudo systemctl enable host-udp-firewall.service

```



