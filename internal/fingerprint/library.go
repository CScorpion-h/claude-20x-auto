package fingerprint

import (
	"fmt"
	"strings"
)

type chromeVer struct {
	Major  int
	Weight int
	TLS    string
}

type osPreset struct {
	ID       string
	Platform string // Windows / macOS
	UAOS     string // UA 中的 OS token
	SecPlat  string // sec-ch-ua-platform 带引号
	Weight   int
}

type localePreset struct {
	ID     string
	Accept string
	Weight int
}

// 近期桌面 Chrome 主版本（偏新版本加权），TLS 映射到 bogdanfinn 最近可用档。
var chromeMajors = []chromeVer{
	{Major: 146, Weight: 18, TLS: "chrome_146"},
	{Major: 145, Weight: 14, TLS: "chrome_144"},
	{Major: 144, Weight: 14, TLS: "chrome_144"},
	{Major: 143, Weight: 10, TLS: "chrome_133"},
	{Major: 142, Weight: 8, TLS: "chrome_133"},
	{Major: 141, Weight: 6, TLS: "chrome_133"},
	{Major: 140, Weight: 5, TLS: "chrome_133"},
	{Major: 139, Weight: 4, TLS: "chrome_133"},
	{Major: 138, Weight: 4, TLS: "chrome_133"},
	{Major: 136, Weight: 3, TLS: "chrome_133"},
	{Major: 133, Weight: 3, TLS: "chrome_133"},
	{Major: 131, Weight: 3, TLS: "chrome_131"},
	{Major: 130, Weight: 2, TLS: "chrome_124"},
	{Major: 128, Weight: 2, TLS: "chrome_124"},
	{Major: 126, Weight: 2, TLS: "chrome_124"},
	{Major: 124, Weight: 1, TLS: "chrome_124"},
	{Major: 120, Weight: 1, TLS: "chrome_120"},
}

var osPresets = []osPreset{
	{ID: "win10", Platform: "Windows", UAOS: "Windows NT 10.0; Win64; x64", SecPlat: `"Windows"`, Weight: 45},
	{ID: "win11", Platform: "Windows", UAOS: "Windows NT 10.0; Win64; x64", SecPlat: `"Windows"`, Weight: 35},
	{ID: "mac14", Platform: "macOS", UAOS: "Macintosh; Intel Mac OS X 10_15_7", SecPlat: `"macOS"`, Weight: 12},
	{ID: "mac15", Platform: "macOS", UAOS: "Macintosh; Intel Mac OS X 14_6_1", SecPlat: `"macOS"`, Weight: 5},
	{ID: "mac13", Platform: "macOS", UAOS: "Macintosh; Intel Mac OS X 13_6_7", SecPlat: `"macOS"`, Weight: 3},
}

var locales = []localePreset{
	{ID: "en-US", Accept: "en-US,en;q=0.9", Weight: 28},
	{ID: "en-GB", Accept: "en-GB,en;q=0.9", Weight: 10},
	{ID: "en-AU", Accept: "en-AU,en;q=0.9,en-US;q=0.8", Weight: 4},
	{ID: "en-CA", Accept: "en-CA,en;q=0.9,en-US;q=0.8", Weight: 3},
	{ID: "zh-TW", Accept: "zh-TW,zh;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 10},
	{ID: "zh-CN", Accept: "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 12},
	{ID: "zh-HK", Accept: "zh-HK,zh;q=0.9,en;q=0.8", Weight: 3},
	{ID: "de-DE", Accept: "de-DE,de;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 5},
	{ID: "fr-FR", Accept: "fr-FR,fr;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 4},
	{ID: "es-ES", Accept: "es-ES,es;q=0.9,en;q=0.8", Weight: 3},
	{ID: "es-MX", Accept: "es-MX,es;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 2},
	{ID: "pt-BR", Accept: "pt-BR,pt;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 3},
	{ID: "ja-JP", Accept: "ja,en-US;q=0.9,en;q=0.8", Weight: 4},
	{ID: "ko-KR", Accept: "ko-KR,ko;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 3},
	{ID: "nl-NL", Accept: "nl-NL,nl;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 2},
	{ID: "it-IT", Accept: "it-IT,it;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 2},
	{ID: "pl-PL", Accept: "pl-PL,pl;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 1},
	{ID: "sv-SE", Accept: "sv-SE,sv;q=0.9,en-US;q=0.8,en;q=0.7", Weight: 1},
}

// Chrome GREASE brand 名随版本变化，保持常见真实形态。
var greaseBrands = []string{
	`"Not;A=Brand";v="8"`,
	`"Not)A;Brand";v="8"`,
	`"Not(A:Brand";v="8"`,
	`"Not_A Brand";v="8"`,
	`"Not/A)Brand";v="8"`,
	`"Not=A?Brand";v="24"`,
	`"Not)A;Brand";v="24"`,
	`"Not/A)Brand";v="99"`,
}

func buildRandomProfileLocked() Profile {
	cv := pickWeightedChrome(chromeMajors)
	os := pickWeightedOS(osPresets)
	loc := pickWeightedLocale(locales)
	full := randomChromeFull(cv.Major)
	secUA := buildSecChUA(cv.Major, greaseBrands[rng.Intn(len(greaseBrands))])
	ua := fmt.Sprintf(
		"Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s Safari/537.36",
		os.UAOS, full,
	)
	id := fmt.Sprintf("chrome%d-%s-%s", cv.Major, os.ID, loc.ID)
	name := fmt.Sprintf("Chrome %d %s %s", cv.Major, os.Platform, loc.ID)
	return Profile{
		ID:              id,
		Name:            name,
		UserAgent:       ua,
		SecChUA:         secUA,
		SecChUAMobile:   "?0",
		SecChUAPlatform: os.SecPlat,
		AcceptLanguage:  maybeShuffleAccept(loc.Accept),
		Platform:        os.Platform,
		OSVersion:       os.ID,
		ChromeMajor:     cv.Major,
		ChromeFull:      full,
		ClientSHA:       DefaultClientSHA,
		ClientBuild:     DefaultClientBuild,
		ClientVersion:   DefaultClientVersion,
		ClientPlatform:  DefaultClientPlatform,
		TLSProfile:      cv.TLS,
	}
}

func randomChromeFull(major int) string {
	// 真实 Chrome 常见：MAJOR.0.BUILD.PATCH
	builds := []int{0, 6478, 6668, 6788, 6834, 6943, 6998, 7020, 7030, 7090, 7151, 7204, 7339, 7390, 7499, 7525}
	build := builds[rng.Intn(len(builds))]
	if major >= 140 {
		build = 6000 + rng.Intn(1600)
	}
	patch := rng.Intn(220)
	// 约 35% 使用 MAJOR.0.0.0（HAR 常见简化形态）
	if rng.Float64() < 0.35 {
		return fmt.Sprintf("%d.0.0.0", major)
	}
	return fmt.Sprintf("%d.0.%d.%d", major, build, patch)
}

func buildSecChUA(major int, grease string) string {
	chrome := fmt.Sprintf(`"Google Chrome";v="%d"`, major)
	chromium := fmt.Sprintf(`"Chromium";v="%d"`, major)
	// 品牌顺序随机，模拟 Chrome 的 GREASE 轮换
	parts := []string{grease, chromium, chrome}
	rng.Shuffle(len(parts), func(i, j int) { parts[i], parts[j] = parts[j], parts[i] })
	return strings.Join(parts, ", ")
}

func maybeShuffleAccept(accept string) string {
	// 小概率在 en 后追加地区变体，增加离散度但不破坏主语言
	if rng.Float64() < 0.2 && !strings.Contains(accept, "en;q=") {
		return accept + ",en;q=0.6"
	}
	return accept
}

func pickWeightedChrome(items []chromeVer) chromeVer {
	total := 0
	for _, it := range items {
		total += it.Weight
	}
	n := rng.Intn(total)
	for _, it := range items {
		n -= it.Weight
		if n < 0 {
			return it
		}
	}
	return items[0]
}

func pickWeightedOS(items []osPreset) osPreset {
	total := 0
	for _, it := range items {
		total += it.Weight
	}
	n := rng.Intn(total)
	for _, it := range items {
		n -= it.Weight
		if n < 0 {
			return it
		}
	}
	return items[0]
}

func pickWeightedLocale(items []localePreset) localePreset {
	total := 0
	for _, it := range items {
		total += it.Weight
	}
	n := rng.Intn(total)
	for _, it := range items {
		n -= it.Weight
		if n < 0 {
			return it
		}
	}
	return items[0]
}
