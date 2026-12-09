package service

import (
	"net/netip"
	"strings"
)

const WechatDraftKey = "wechat-official-drafts"
const WechatDraftEndpoint = "https://api.weixin.qq.com/cgi-bin/draft/add"
const WechatDraftHeader = "X-Kiko-Wechat-Account"
const WechatDraftTool = "wechat_create_draft"

func IsWechatDraftPlugin(id string) bool { return id == CatalogID("plugin", WechatDraftKey) }

func WechatDraftTools() ([]MCPTool, error) {
	tool, _, err := platformMCPContract(WechatDraftTool, false)
	if err != nil {
		return nil, err
	}
	return []MCPTool{tool}, nil
}

type WechatDraftInput struct {
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	CoverPath  string   `json:"cover_path"`
	ImagePaths []string `json:"image_paths,omitempty"`
}
type WechatDraftImage struct {
	Name string
	Data []byte
}
type WechatDraftResult struct {
	Status  string `json:"status"`
	MediaID string `json:"media_id"`
}

func NormalizeWechatEgressIP(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	addr, err := netip.ParseAddr(value)
	if err != nil || !addr.Is4() || !addr.IsGlobalUnicast() || addr.IsPrivate() ||
		netip.MustParsePrefix("100.64.0.0/10").Contains(addr) || netip.MustParsePrefix("198.18.0.0/15").Contains(addr) ||
		netip.MustParsePrefix("240.0.0.0/4").Contains(addr) || netip.MustParsePrefix("0.0.0.0/8").Contains(addr) {
		return "", Fail("invalid_wechat_egress_ip", 400, "请输入公网出口 IPv4，不能填写域名、端口或内网地址")
	}
	return addr.String(), nil
}

type WechatDraftSettings struct {
	Version  int64  `json:"version"`
	EgressIP string `json:"egress_ip"`
}
type WechatDraftSettingsPatch struct {
	Version  *int64  `json:"expected_version"`
	EgressIP *string `json:"egress_ip"`
}
