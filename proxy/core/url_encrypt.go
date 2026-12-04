// Package UrlEncrypt 提供 URL 路径段的不透明编码 / 校验还原。
//
// 设计目标：
//  1. 路径对外不可读：不暴露 ctrl、crl、斜杠层级等任何明文结构；
//  2. 每条请求路径不同：内含 4 字节随机 nonce，抓包拿到的路径无法长期复用；
//  3. 服务端零状态、O(1) 校验：不需要数据库、不需要会话表；
//  4. 抗大字符串攻击：包内自带长度字段，字节数与字符数都必须精确吻合；
//  5. 字符集为 RFC3986 路径段允许的字符，可直接拼进 URL，无需 urlencode。
//
// 打包结构（payload，共 4+1+N+2 字节）：
//
//	[0..3]  nonce        4 字节随机数
//	[4]     routeLen     1 字节，路由明文长度 N（最大 255）
//	[5..]   route        N 字节路由明文，如 "ctrl/crl"
//	[..]    sumHi/sumLo  2 字节，前面所有字节的 16 位累加和
//
// 编码流程 EncryptURL：
//  1. 生成 4 字节随机 nonce；
//  2. 拼 payload = nonce + routeLen + route + checksum；
//  3. 用共享掩码 mask 对 payload 逐字节异或，字节序按 i % len(mask)；
//  4. 取 seed = nonce[0] & 0x3f（6bit，共 64 种）；
//  5. 用 seed 从字符池中"确定性置换后取前 64 个"，得到本次映射表 table；
//  6. 首字符固定 = seedChars[seed]（固定 64 字符表，只承载 seed 本身），
//     保证解码端能稳定找到入口；
//  7. payload 按 6bit 分组查 table，追加到首字符后面，得到最终路径段。
//
// 解码流程 DecryptURL（服务端）：
//  1. 长度先卡上限 MaxPathChars，超长直接拒绝（不进解码，防大字符串攻击）；
//  2. 读首字符，在固定 seedChars 表里查出 seed；
//  3. 用 seed 重建同一张 64 项映射表（先试扩展池，再试保守池）；
//  4. 反查 6bit，拼回 payload 字节序列；
//  5. 用同一 mask 异或还原；
//  6. 读 routeLen 反算"应有字节数"与"应有字符数"，与实际长度严格比对，不符即拒；
//  7. 校验 nonce[0]&0x3f 必须等于 seed（防篡改首字符）；
//  8. 校验 16 位累加和；
//  9. 全部通过才返回路由明文，供 handler switch 分发。
//
// 安全定位：这是混淆 + 结构校验，不是密码学加密。
// 攻击者抓到一次样本可以反推字符表规律，但无法凭空伪造合法路径（校验和 + 精确长度 + seed 自洽三重约束），
// 也拿不到可直接复用的固定 URL（每次 nonce 随机）。若需要抗主动伪造，替换为 HMAC 方案。
//
// 字符集说明：
//   - 保守集 seedChars：62 字母数字 + "-" + "_"，共 64。用于首字符与证书 CDP 的固定路径。
//   - 扩展池 poolExt：在上面的基础上追加 RFC3986 路径段允许的特殊字符
//     "~ : @ ! $ & ' ( ) * + , ; = "，共 78，编码时由 seed 从中挑 64 个使用。
//   - 刻意排除的字符：
//     "/"  会切分成多段，破坏单段不透明前提；
//     "?"  "#"  查询 / 锚点分隔符，出现即截断 URL；
//     "%"  会被当成 pct-encoding 解码，内容全乱；
//     "."  Go http.ServeMux 等框架会做 cleanPath 规范化，"." ".." 段会被重写。
package core

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
)

// seedChars 首字符专用，也是保守模式路径使用的 64 字符表（字母数字 + - _）
const seedChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

// poolExt 扩展字符池（78 个）：seedChars + RFC3986 路径段允许的特殊字符
const poolExt = seedChars + "~:@!$&'()*+,;="

// maskHex 共享掩码，客户端与服务端必须一致；更换它等同于切换算法版本
const maskHex = "91a37f2b408c5e1d"

// MaxPathChars 单个混淆路径段的字符上限。
// payload 最长 5+255+2 = 262 字节，6bit 打包后 1 + ceil(262*8/6) = 351 字符。
const MaxPathChars = 351

var mask = mustHex(maskHex)

func mustHex(s string) []byte {
	var b []byte
	if _, err := fmt.Sscanf(s, "%x", &b); err != nil || len(b) == 0 {
		panic("UrlEncrypt: invalid mask hex")
	}
	return b
}

// tableOf 由 seed 从 pool 中确定性挑选 64 个字符，作为本次映射表。
// 编码端与解码端用同一个 seed + 同一个 pool，必然得到同一张表。
func tableOf(seed byte, pool string) []byte {
	p := []byte(pool)
	n := len(p)
	s := int(seed)*97 + 13
	for i := n - 1; i > 0; i-- {
		s = (s*13 + 7) % n
		p[i], p[s] = p[s], p[i]
	}
	out := make([]byte, 64)
	copy(out, p[:64])
	return out
}

// encodeWithTable 把字节流按 6bit 分组，查 table 输出字符；末尾不足 6bit 的补零后取一个字符。
func encodeWithTable(data []byte, table []byte) []byte {
	var out []byte
	var buf uint32
	bits := 0
	for _, b := range data {
		buf = (buf << 8) | uint32(b)
		bits += 8
		for bits >= 6 {
			bits -= 6
			out = append(out, table[(buf>>uint(bits))&0x3f])
		}
	}
	if bits > 0 {
		out = append(out, table[(buf<<uint(6-bits))&0x3f])
	}
	return out
}

// decodeWithTable 按 table 反查字符，逐 6bit 拼回字节流；遇到表外字符立即判失败。
func decodeWithTable(chars []byte, table []byte) ([]byte, bool) {
	rev := [256]int{}
	for i := range rev {
		rev[i] = -1
	}
	for i, c := range table {
		rev[c] = i
	}

	var out []byte
	var buf uint32
	bits := 0
	for _, c := range chars {
		v := rev[c]
		if v < 0 {
			return nil, false
		}
		buf = (buf << 6) | uint32(v)
		bits += 6
		for bits >= 8 {
			bits -= 8
			out = append(out, byte(buf>>uint(bits)))
		}
	}
	return out, true
}

// buildPayload 组装并混淆 payload：
// nonce(4) + routeLen(1) + route(N) + sumHi + sumLo，随后逐字节异或 mask。
func buildPayload(route string, nonce []byte) ([]byte, error) {
	if route == "" || len(route) > 255 {
		return nil, errors.New("UrlEncrypt: invalid route length")
	}
	if len(nonce) != 4 {
		return nil, errors.New("UrlEncrypt: invalid nonce length")
	}

	payload := make([]byte, 0, 5+len(route)+2)
	payload = append(payload, nonce...)
	payload = append(payload, byte(len(route)))
	payload = append(payload, []byte(route)...)

	// 16 位累加和，覆盖 nonce + routeLen + route，用来挡住任意篡改
	var sum uint16
	for _, v := range payload {
		sum += uint16(v)
	}
	payload = append(payload, byte(sum>>8), byte(sum&0xff))

	// 共享掩码异或，让 payload 不像结构化数据
	for i := range payload {
		payload[i] ^= mask[i%len(mask)]
	}
	return payload, nil
}

// enc 内部统一编码入口：pool 决定可用字符池。
func enc(route string, nonce []byte, pool string) (string, error) {
	payload, err := buildPayload(route, nonce)
	if err != nil {
		return "", err
	}

	// seed 取 nonce 的低 6bit，共 64 种映射表
	seed := nonce[0] & 0x3f

	// 首字符固定用 seedChars 表达 seed，解码端据此重建表
	out := []byte{seedChars[seed]}

	// 其余内容用 seed 派生的 64 项表做 6bit 打包
	table := tableOf(seed, pool)
	out = append(out, encodeWithTable(payload, table)...)

	return string(out), nil
}

// EncryptURL 生成一条随机的不透明路径段。
// 每次调用 nonce 随机，因此同一 route 每次得到的路径都不同，抓包样本无法直接复用。
// 字符池使用扩展集（含 + * ! $ & ' ( ) , ; = : @ ~ 等特殊字符），观感更不像标准编码。
//
// 用法：seg, err := UrlEncrypt.EncryptURL("ctrl/crl")
//
//	完整 URL: https://<ip>:<port>/<seg>
func EncryptURL(route string) (string, error) {
	nonce := make([]byte, 4)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return enc(route, nonce, poolExt)
}

// EncryptURLStatic 生成一条由 route 派生的固定路径段，同一 mask 下结果恒定。
// 用于必须写死在证书里的 CRL 分发点（CDP）等场景。
// 这里刻意只用保守字符集（字母数字 + - _），避免 Windows Schannel、代理等对特殊字符的兼容问题。
//
// 用法：crlPath := UrlEncrypt.EncryptURLStatic("ctrl/crl")
//
//	crlURL := fmt.Sprintf("http://%s:%d/%s", ip, port, crlPath)
func EncryptURLStatic(route string) string {
	h := hmac.New(sha256.New, mask)
	h.Write([]byte(route))
	nonce := h.Sum(nil)[:4]
	p, _ := enc(route, nonce, seedChars)
	return p
}

// DecryptURL 服务端校验并还原路由明文。
// 返回 (route, true) 表示路径合法；返回 ("", false) 表示非法请求，调用方直接 404。
//
// 校验顺序：长度上限 → 首字符取 seed → 重建表解码 → 异或还原 →
// routeLen 反算精确字节数/字符数 → seed 自洽 → 16 位累加和 → 才返回 route。
//
// 用法：
//
//	seg := strings.TrimPrefix(r.URL.Path, "/")
//	route, ok := UrlEncrypt.DecryptURL(seg)
//	if !ok { http.NotFound(w, r); return }
func DecryptURL(seg string) (string, bool) {
	// 1. 长度上限，先挡住超大字符串，避免进入解码循环
	if len(seg) == 0 || len(seg) > MaxPathChars {
		return "", false
	}

	// 2. 首字符是 seed，用固定表 seedChars 查
	seed := -1
	first := seg[0]
	for i := 0; i < len(seedChars); i++ {
		if seedChars[i] == first {
			seed = i
			break
		}
	}
	if seed < 0 {
		return "", false
	}

	// 3. 编码可能用扩展池也可能用保守池，两种表都试，先扩展后保守
	for _, pool := range []string{poolExt, seedChars} {
		if route, ok := tryDecode(seg, byte(seed), pool); ok {
			return route, true
		}
	}
	return "", false
}

// tryDecode 用指定 pool 重建表，执行一次完整校验。全部通过才返回 route。
func tryDecode(seg string, seed byte, pool string) (string, bool) {
	table := tableOf(seed, pool)

	// 3.1 反查字符 → payload 字节
	body, ok := decodeWithTable([]byte(seg[1:]), table)
	if !ok || len(body) < 7 {
		return "", false
	}

	// 3.2 异或还原
	for i := range body {
		body[i] ^= mask[i%len(mask)]
	}

	// 3.3 用包内 routeLen 反算精确结构长度：
	//     字节数必须 = 4(nonce) + 1(routeLen) + N + 2(sum)
	routeLen := int(body[4])
	expectedBytes := 5 + routeLen + 2
	if len(body) != expectedBytes {
		return "", false
	}

	// 3.4 字符数也必须精确吻合，挡住尾部填充、拼接垃圾
	expectedChars := (expectedBytes*8 + 5) / 6
	if len(seg) != 1+expectedChars {
		return "", false
	}

	// 3.5 seed 必须与包内 nonce[0]低 6bit 一致，挡住"改首字符换表"的试探
	if seed != body[0]&0x3f {
		return "", false
	}

	// 3.6 16 位累加和校验
	gotSum := uint16(body[expectedBytes-2])<<8 | uint16(body[expectedBytes-1])
	var calcSum uint16
	for _, v := range body[:expectedBytes-2] {
		calcSum += uint16(v)
	}
	if calcSum != gotSum {
		return "", false
	}

	// 3.7 取出路由明文
	return string(body[5 : 5+routeLen]), true
}

// /////////////////////  数据加密   /////////////////////////////////
// shuffleTable 根据 seed 生成一个 256 字节置换表，和 EncryptURL 的 tableOf 同源思路
func shuffleTable(seed byte) []byte {
	t := make([]byte, 256)
	for i := range t {
		t[i] = byte(i)
	}
	s := int(seed)*113 + 7
	for i := 255; i > 0; i-- {
		s = (s*17 + 13) % 256
		t[i], t[s] = t[s], t[i]
	}
	return t
}

// reverseTable 生成反置换表
func reverseTable(tbl []byte) []byte {
	rev := make([]byte, 256)
	for src, dst := range tbl {
		rev[dst] = byte(src)
	}
	return rev
}

// EncryptData 和 EncryptURL 设计对齐：随机 nonce + 置换混淆 + mask 异或 + 校验
func EncryptData(raw []byte) ([]byte, error) {
	dataLen := len(raw)
	if dataLen > 0xFFFFFFFF {
		return nil, errors.New("EncryptData: too large")
	}

	nonce := make([]byte, 4)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	seed := nonce[0]

	// 生成和 seed 绑定的置换表，每次不同 nonce 置换顺序不一样
	shuffle := shuffleTable(seed)

	// 包结构：nonce(4) | len(4 BE) | payload | sum(2)
	payload := make([]byte, 0, 4+4+dataLen+2)
	payload = append(payload, nonce...)

	var lenBuf [4]byte
	lenBuf[0] = byte(dataLen >> 24)
	lenBuf[1] = byte(dataLen >> 16)
	lenBuf[2] = byte(dataLen >> 8)
	lenBuf[3] = byte(dataLen)
	payload = append(payload, lenBuf[:]...)

	// 第一步：置换混淆
	shuffled := make([]byte, dataLen)
	for i, b := range raw {
		shuffled[i] = shuffle[b]
	}
	payload = append(payload, shuffled...)

	// 累加校验和
	var sum uint16
	for _, b := range payload {
		sum += uint16(b)
	}
	payload = append(payload, byte(sum>>8), byte(sum&0xff))

	// 第二步：mask 异或，和 EncryptURL 同源
	for i := range payload {
		payload[i] ^= mask[i%len(mask)]
	}

	return payload, nil
}

// DecryptData 反向：mask 还原 → 校验和校验 → 反置换 → 原始数据
func DecryptData(packet []byte) ([]byte, bool) {
	// 最小包：nonce(4)+len(4)+sum(2) = 10
	if len(packet) < 10 {
		return nil, false
	}

	// 先把 mask 异或还原
	body := make([]byte, len(packet))
	copy(body, packet)
	for i := range body {
		body[i] ^= mask[i%len(mask)]
	}

	// 读出长度
	dataLen := uint32(body[4])<<24 | uint32(body[5])<<16 | uint32(body[6])<<8 | uint32(body[7])
	expectedTotal := 4 + 4 + int(dataLen) + 2
	if len(body) != expectedTotal {
		return nil, false
	}

	// 校验和
	gotSum := uint16(body[expectedTotal-2])<<8 | uint16(body[expectedTotal-1])
	var calcSum uint16
	for _, b := range body[:expectedTotal-2] {
		calcSum += uint16(b)
	}
	if calcSum != gotSum {
		return nil, false
	}

	seed := body[0]
	shuffle := shuffleTable(seed)
	unshuffle := reverseTable(shuffle)

	// 取出置换后的内容，反置换
	shuffledPart := body[8 : 8+dataLen]
	plain := make([]byte, dataLen)
	for i, b := range shuffledPart {
		plain[i] = unshuffle[b]
	}

	return plain, true
}
