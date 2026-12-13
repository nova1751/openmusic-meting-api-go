package music

import "slices"

var qualities = map[string][]string{
	"netease": {"higher", "hires", "jyeffect", "sky", "jymaster", "dolby"},
	"tencent": {"atmos", "master"},
	"qishui":  {"studio", "atmos"},
	"kugou":   {"hires", "atmos", "master", "viper_atmos", "viper_tape", "viper_clear", "viper_hifi", "acappella", "multitrack"},
}

func KnownPlatform(platform string) bool {
	_, ok := qualities[platform]
	return ok
}

func Supports(platform, operation string) bool {
	switch operation {
	case "song", "playlist", "search", "search_playlist", "fm", "url", "lrc", "pic":
		return KnownPlatform(platform)
	case "album", "artist", "dj", "dj_detail", "djprogram", "dj_hot", "search_dj":
		return platform == "netease"
	default:
		return false
	}
}

func ValidQuality(platform, quality string) bool {
	switch quality {
	case "", "standard", "128", "exhigh", "320", "lossless", "flac":
		return true
	default:
		return slices.Contains(qualities[platform], quality)
	}
}

// KnownQuality reports whether quality is recognized by at least one platform.
func KnownQuality(quality string) bool {
	if quality == "" {
		return false
	}
	for platform := range qualities {
		if ValidQuality(platform, quality) {
			return true
		}
	}
	return false
}

func NormalizeQuality(quality string) string {
	switch quality {
	case "", "128":
		return "standard"
	case "320":
		return "exhigh"
	case "flac":
		return "lossless"
	default:
		return quality
	}
}

// QualityRank returns a relative tier order for capping client-requested quality.
func QualityRank(quality string) int {
	switch NormalizeQuality(quality) {
	case "standard":
		return 1
	case "higher":
		return 2
	case "exhigh":
		return 3
	case "lossless":
		return 4
	case "hires":
		return 5
	case "jyeffect":
		return 6
	case "sky", "atmos", "viper_atmos", "viper_tape", "viper_clear", "viper_hifi", "acappella", "multitrack":
		return 7
	case "jymaster", "master", "studio":
		return 8
	case "dolby":
		return 9
	default:
		return 0
	}
}

// QualityWithinCap reports whether requested quality is at or below capQuality.
func QualityWithinCap(requested, capQuality string) bool {
	reqRank := QualityRank(requested)
	capRank := QualityRank(capQuality)
	return reqRank > 0 && capRank > 0 && reqRank <= capRank
}

func RequiredMembership(neteaseQuality string) Membership {
	switch NormalizeQuality(neteaseQuality) {
	case "dolby", "jymaster", "sky":
		return SVIP
	case "jyeffect", "hires", "lossless", "exhigh":
		return VIP
	default:
		return Free
	}
}

// RequiredMembershipForPlatform reflects the highest requested quality, not
// whether the provider will actually grant access to an individual track.
func RequiredMembershipForPlatform(platform, quality string) Membership {
	switch NormalizeQuality(quality) {
	case "atmos", "master", "studio", "viper_atmos", "viper_tape", "viper_clear", "viper_hifi", "acappella", "multitrack":
		return SVIP
	case "lossless":
		if platform == "qishui" {
			return SVIP
		}
	}
	return RequiredMembership(quality)
}

func NeteaseQualityName(quality string) string {
	if name := neteaseNames[quality]; name != "" {
		return name
	}
	return quality
}

var neteaseNames = map[string]string{
	"standard": "标准", "higher": "较高", "exhigh": "极高", "lossless": "无损",
	"hires": "高解析度无损", "jyeffect": "高清臻音", "sky": "沉浸环绕声",
	"jymaster": "超清母带", "dolby": "杜比全景声",
}
