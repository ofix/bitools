package main

import (
	"crypto/rand"
	"fmt"
	"proxy/core"
	"strings"
)

const seedChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
const allowedInExt = seedChars + "~:@!$&'()*+,;="

func mustOk(err error) {
	if err != nil {
		panic(err)
	}
}

func assert(cond bool, msg string) {
	if !cond {
		panic(msg)
	}
}

func TestRoundTrip() {
	routes := []string{
		"ctrl/crl",
		"a",
		"ctrl/cert",
		"api/v1/ctrl/info",
		"中文路由/测试",
		strings.Repeat("x", 100),
		strings.Repeat("y", 255),
	}

	for _, route := range routes {
		for i := 0; i < 200; i++ {
			seg, err := core.EncryptURL(route)
			mustOk(err)
			got, ok := core.DecryptURL(seg)
			assert(ok, fmt.Sprintf("DecryptURL failed route=%q seg=%q", route, seg))
			assert(got == route, fmt.Sprintf("mismatch want=%q got=%q seg=%q", route, got, seg))
		}
	}
	fmt.Println("✅ TestRoundTrip pass")
}

func TestRouteTooLong() {
	_, err := core.EncryptURL(strings.Repeat("z", 256))
	assert(err != nil, "should reject route len 256")

	_, err = core.EncryptURL("")
	assert(err != nil, "should reject empty route")
	fmt.Println("✅ TestRouteTooLong pass")
}

func TestPathsAreDifferent() {
	seen := make(map[string]struct{})
	for i := 0; i < 2000; i++ {
		seg, err := core.EncryptURL("ctrl/crl")
		mustOk(err)
		_, dup := seen[seg]
		assert(!dup, fmt.Sprintf("duplicate seg %q at %d", seg, i))
		seen[seg] = struct{}{}
	}
	fmt.Println("✅ TestPathsAreDifferent pass")
}

func TestCharsetSafe() {
	for i := 0; i < 500; i++ {
		seg, err := core.EncryptURL("ctrl/crl")
		mustOk(err)
		for _, c := range seg {
			assert(strings.ContainsRune(allowedInExt, c), fmt.Sprintf("illegal char %q in %q", c, seg))
			switch c {
			case '/', '?', '#', '%', '.':
				panic(fmt.Sprintf("forbidden char %q in %q", c, seg))
			}
		}
		assert(len(seg) <= core.MaxPathChars, fmt.Sprintf("too long %d", len(seg)))
	}
	fmt.Println("✅ TestCharsetSafe pass")
}

func TestStaticPathStable() {
	p1 := core.EncryptURLStatic("ctrl/crl")
	p2 := core.EncryptURLStatic("ctrl/crl")
	assert(p1 == p2, "static path unstable")

	got, ok := core.DecryptURL(p1)
	assert(ok && got == "ctrl/crl", "static decode fail")

	for _, c := range p1 {
		assert(strings.ContainsRune(seedChars, c), fmt.Sprintf("static path bad char %q", c))
	}

	pOther := core.EncryptURLStatic("ctrl/cert")
	assert(pOther != p1, "different route same static path")
	fmt.Printf("✅ TestStaticPathStable pass, static crl path = %s\n", p1)
}

func TestDecodeRejectsGarbage() {
	cases := []string{
		"",
		"/",
		"a",
		"AAAA",
		strings.Repeat("A", core.MaxPathChars+1),
		"中文路径",
		"abc/def",
		"!!!!!!",
	}
	for _, c := range cases {
		route, ok := core.DecryptURL(c)
		assert(!ok, fmt.Sprintf("should reject %q -> %q", c, route))
	}
	fmt.Println("✅ TestDecodeRejectsGarbage pass")
}

func TestTamperEveryChar() {
	route := "ctrl/crl"
	seg, err := core.EncryptURL(route)
	mustOk(err)

	for i := 0; i < len(seg); i++ {
		for _, repl := range []byte{'A', 'x', '0', '-', '+', '~'} {
			if seg[i] == repl {
				continue
			}
			tampered := seg[:i] + string(repl) + seg[i+1:]
			_, ok := core.DecryptURL(tampered)
			assert(!ok, fmt.Sprintf("tamper accepted pos=%d repl=%q seg=%q", i, repl, tampered))
		}
	}
	fmt.Println("✅ TestTamperEveryChar pass")
}

func TestTruncateAndAppend() {
	seg, _ := core.EncryptURL("ctrl/crl")
	for i := 1; i < len(seg); i++ {
		_, ok := core.DecryptURL(seg[:i])
		assert(!ok, fmt.Sprintf("truncated accept %q", seg[:i]))
	}
	for _, c := range allowedInExt {
		_, ok := core.DecryptURL(seg + string(c))
		assert(!ok, fmt.Sprintf("append accept %q", c))
	}
	fmt.Println("✅ TestTruncateAndAppend pass")
}

func TestSeedTamper() {
	seg, _ := core.EncryptURL("ctrl/crl")
	for i := 0; i < len(seedChars); i++ {
		c := seedChars[i]
		if seg[0] == c {
			continue
		}
		_, ok := core.DecryptURL(string(c) + seg[1:])
		assert(!ok, fmt.Sprintf("seed tamper accept %q", c))
	}
	fmt.Println("✅ TestSeedTamper pass")
}

func TestRandomFuzzNoPanic() {
	accepted := 0
	total := 200000
	for i := 0; i < total; i++ {
		n := 1 + i%60
		buf := make([]byte, n)
		_, err := rand.Read(buf)
		mustOk(err)
		var sb strings.Builder
		for _, b := range buf {
			sb.WriteByte(allowedInExt[int(b)%len(allowedInExt)])
		}
		if _, ok := core.DecryptURL(sb.String()); ok {
			accepted++
		}
	}
	rate := float64(accepted) * 100 / float64(total)
	fmt.Printf("fuzz: accepted %d / %d, rate %.4f%%\n", accepted, total, rate)
	assert(rate <= 0.01, "false accept rate too high")
	fmt.Println("✅ TestRandomFuzzNoPanic pass")
}

func TestShowSamples() {
	for _, r := range []string{"ctrl/crl", "ctrl/cert", "api/v1/ctrl/info"} {
		seg, err := core.EncryptURL(r)
		mustOk(err)
		back, ok := core.DecryptURL(seg)
		fmt.Printf("route=%-18q seg=%s ok=%v dec=%q\n", r, seg, ok, back)
	}
	static := core.EncryptURLStatic("ctrl/crl")
	fmt.Printf("static CDP path = %s\n", static)
	fmt.Println("✅ TestShowSamples pass")
}

func TestUrlCrypt() {
	fmt.Println("=== Start all test ===")
	TestRoundTrip()
	TestRouteTooLong()
	TestPathsAreDifferent()
	TestCharsetSafe()
	TestStaticPathStable()
	TestDecodeRejectsGarbage()
	TestTamperEveryChar()
	TestTruncateAndAppend()
	TestSeedTamper()
	TestRandomFuzzNoPanic()
	TestShowSamples()
	fmt.Println("\n=== All test passed ===")
}
