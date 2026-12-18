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
```batch
set http_proxy=socks5h://127.0.0.1:52203
set https_proxy=socks5h://127.0.0.1:52203
set NO_PROXY=127.0.0.1,localhost,172.26.0.0/16

npm config set https-proxy http://127.0.0.1:52203
npm config set proxy http://127.0.0.1:52203
npm config set strict-ssl false
#npm config set registry https://registry.npmmirror.com
npm config set registry https://mirrors.cloud.tencent.com/npm/
npm config get registry

set ELECTRON_MIRROR_TIMEOUT=600000
set ELECTRON_MIRROR_TIMEOUT_BETWEEN_CONNECTIONS=1200000
set ELECTRON_MIRROR=https://mirrors.huaweicloud.com/electron/
set NODE_OPTIONS=--openssl-legacy-provider

#socks5h代理下载（成功）
curl -L --socks5-hostname 127.0.0.1:52203 https://mirrors.huaweicloud.com/electron/v33.4.11/electron-v33.4.11-win32-x64.zip -v --ssl-no-revoke -o electron.zip -C -

#socks5h代理测速（成功）
curl -L --socks5-hostname 127.0.0.1:52203 "https://mirrors.cloud.tencent.com/electron/v33.4.11/electron-v33.4.11-win32-x64.zip" --ssl-no-revoke -o NUL --max-time 20 -w "tencent: %{speed_download} B/s\n"
curl -L --socks5-hostname 127.0.0.1:52203 "https://mirrors.huaweicloud.com/electron/v33.4.11/electron-v33.4.11-win32-x64.zip" --ssl-no-revoke -o NUL --max-time 20 -w "huawei: %{speed_download} B/s\n"
```

# windows 下 SSH 代理设置
```bash
# windwos下路径 C:\Users\ofix\.ssh
Host github.com
  HostName github.com
  User git
  # Git for Windows 自带 connect.exe，优先用这个，不用额外装 socat
  ProxyCommand "C:\Program Files\Git\mingw64\bin\connect.exe" -S 127.0.0.1:52203 %h %p
```

# windows 下局域网DNS代理设置
```bash
# 以下是局域网DNS代理服务器设置
sudo systemctl stop systemd-resolved
sudo systemctl disable systemd-resolved
sudo systemctl mask systemd-resolved

sudo mv /etc/resolv.conf /etc/resolv.backup
echo "nameserver 127.0.0.1" | sudo tee /etc/resolv.conf

sudo apt install dnsmasq
sudo vim /etc/resolv.dnsmasq.conf
   nameserver 114.114.114.114
   nameserver 8.8.8.8

sudo systemctl start dnsmasq
sudo systemctl enable dnsmasq
sudo systemctl status dnsmasq

# windows 下只需要修改IPv4网络中的DNS地址为局域网DNS代理服务所在IP即可
```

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


# 使用 PowerShell 批量删除CA垃圾证书
由于你的 CA 证书 CN 是 httpd-root-ca，我们可以直接通过名称匹配来批量删除。
操作步骤：
按 Win + X，选择 Windows PowerShell (管理员) 或 终端 (管理员)。
先查找（确认要删除的目标）：
运行以下命令，列出所有 CN 包含 httpd-root-ca 的根证书：
```powershell
Get-ChildItem -Path Cert:\LocalMachine\Root | Where-Object { $_.Subject -like "*httpd-root-ca*" } | Format-Table Thumbprint, Subject, NotBefore
```
```shell
# 输出如下

Thumbprint                               Subject                        NotBefore
----------                               -------                        ---------
F7DD02873758231DD0356BE03B8517B2DE8C9A64 CN=httpd-root-ca, O=bitools-CA 2026/12/4 16:34:27
D620FE5E7ABDD0D3629F7B2E0F514019A1807CDF CN=httpd-root-ca, O=bitools-CA 2026/12/4 16:18:16
B52515D0603F7A8CD5FA5E409EE1E0AC09556F53 CN=httpd-root-ca, O=bitools-CA 2026/12/3 11:26:40
5B7DB7DCF3A5FF1476D1E18A32625620E13B177C CN=httpd-root-ca, O=bitools-CA 2026/12/4 17:10:30
470F75B52CECA37E2833AA24E6B108F00F00BAE1 CN=httpd-root-ca, O=bitools-CA 2026/12/7 10:38:01
30E2F97AD0757CD7349208B2AF37A7EB70B66398 CN=httpd-root-ca, O=bitools-CA 2026/12/3 15:40:20
1B7D64622CCC29F2091D6746E61F5A55C81348F7 CN=httpd-root-ca, O=bitools-CA 2026/12/7 10:53:34

```

运行以下命令，强制删除所有匹配的证书：
```powershell
# 删除 LocalMachine 下的所有同名证书, 可能很慢，或者一次只能删除一条
Get-ChildItem -Path Cert:\LocalMachine\Root | Where-Object { $_.Subject -like "*httpd-root-ca*" } | Remove-Item -Force
# 删除 CurrentUser 下的素有同名证书，可能很慢，或者一次只能删除一条
Get-ChildItem -Path Cert:\CurrentUser\Root | Where-Object { $_.Subject -like "*httpd-root-ca*" } | Remove-Item -Force

# 强制批量删除 LocalMachine 下的所有同名证书
Get-ChildItem -Path Cert:\LocalMachine\Root | Where-Object { $_.Subject -like "*httpd-root-ca*" } | Remove-Item -Force -Confirm:$false -ErrorAction SilentlyContinue

# 强制批量删除 CurrentUser 下的所有同名证书
Get-ChildItem -Path Cert:\CurrentUser\Root | Where-Object { $_.Subject -like "*httpd-root-ca*" } | Remove-Item -Force -Confirm:$false -ErrorAction SilentlyContinue
```
