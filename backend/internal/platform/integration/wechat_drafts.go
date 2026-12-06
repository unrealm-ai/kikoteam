package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

const wechatHost = "https://api.weixin.qq.com"

var wechatAppID = regexp.MustCompile(`^wx[0-9a-fA-F]{16}$`)
var wechatSecret = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

type wechatReply struct {
	Code         int    `json:"errcode"`
	NickName     string `json:"nick_name"`
	Nickname     string `json:"nickname"`
	NickNameInfo struct {
		NickName string `json:"nick_name"`
	} `json:"nick_name_info"`
	Token   string `json:"access_token"`
	MediaID string `json:"media_id"`
	URL     string `json:"url"`
	Count   *int   `json:"total_count"`
}

type wechatDraftClient struct{ http *http.Client }

func wechatError(code int) error {
	switch code {
	case 40164:
		return service.Fail("wechat_ip_not_whitelisted", 422, "公众号未放行 KIKO 的实际出口 IP，请检查微信白名单和服务器出口")
	case 40001, 40013, 40125, 41002, 41004:
		return service.Fail("wechat_credential_invalid", 422, "公众号 AppID 或 AppSecret 无效，请核对")
	case 48001, 50001:
		return service.Fail("wechat_draft_permission_missing", 422, "当前公众号没有这项草稿或素材接口权限")
	default:
		return service.Fail("wechat_request_rejected", 422, "微信拒绝了该请求，请检查账号、稿件和接口配额")
	}
}

func (c wechatDraftClient) request(ctx context.Context, path, query, kind string, body io.Reader) (wechatReply, error) {
	var out wechatReply
	endpoint := wechatHost + path
	if query != "" {
		endpoint += "?" + query
	}
	method := http.MethodPost
	if body == nil {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return out, mcpProtocolError()
	}
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return out, service.Fail("wechat_outcome_unknown", 502, "未收到微信回执；如果正在创建草稿，请先核对草稿箱，不要重试")
	}
	defer res.Body.Close() //nolint:errcheck // read-only cleanup
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out) != nil {
		return out, service.Fail("wechat_outcome_unknown", 502, "未收到有效微信回执；如果正在创建草稿，请先核对草稿箱，不要重试")
	}
	if out.Code != 0 {
		return out, wechatError(out.Code)
	}
	return out, nil
}
func (c wechatDraftClient) token(ctx context.Context, raw string) (string, error) {
	var in struct {
		ID     string `json:"app_id"`
		Secret string `json:"app_secret"`
	}
	if json.Unmarshal([]byte(raw), &in) != nil || !wechatAppID.MatchString(in.ID) || !wechatSecret.MatchString(in.Secret) {
		return "", service.Fail("wechat_credential_invalid", 422, "请填写 wx 开头的公众号 AppID 和 32 位 AppSecret")
	}
	data, err := json.Marshal(map[string]any{"grant_type": "client_credential", "appid": in.ID, "secret": in.Secret, "force_refresh": false})
	if err != nil {
		return "", err
	}
	out, err := c.request(ctx, "/cgi-bin/stable_token", "", "application/json", bytes.NewReader(data))
	if err == nil && out.Token == "" {
		err = mcpProtocolError()
	}
	return out.Token, err
}
func (p *MCPProber) checkWechatSetup(ctx context.Context) error {
	if p.WechatSettings == nil {
		return service.Fail("wechat_setup_missing", 503, "平台尚未配置公众号出口 IP")
	}
	out, err := p.WechatSettings(ctx)
	if err != nil {
		return service.Fail("wechat_setup_unavailable", 503, "暂时无法读取公众号出口 IP 配置")
	}
	if out.EgressIP == "" {
		return service.Fail("wechat_setup_missing", 503, "请先由平台管理员配置公众号出口 IP")
	}
	return nil
}
func (p *MCPProber) verifyWechatDrafts(ctx context.Context, secret string) error {
	_, err := p.verifyWechatAccount(ctx, secret, false)
	return err
}

// VerifyWechatAccount first verifies draft access. The read-only profile is
// optional: not all verified official accounts expose profile metadata.
func (p *MCPProber) VerifyWechatAccount(ctx context.Context, secret string) (string, error) {
	return p.verifyWechatAccount(ctx, secret, true)
}
func (p *MCPProber) verifyWechatAccount(ctx context.Context, secret string, profile bool) (string, error) {
	if err := p.checkWechatSetup(ctx); err != nil {
		return "", err
	}
	client := p.client()
	defer client.CloseIdleConnections()
	c := wechatDraftClient{client}
	token, err := c.token(ctx, secret)
	if err != nil {
		return "", err
	}
	q := wxTokenQuery(token, nil)
	out, err := c.request(ctx, "/cgi-bin/draft/count", q, "", nil)
	if err != nil {
		return "", err
	}
	if out.Count == nil {
		return "", mcpProtocolError()
	}
	if !profile {
		return "", nil
	}
	lookup, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err = c.request(lookup, "/cgi-bin/account/getaccountbasicinfo", q, "", nil)
	if err != nil {
		return "", nil
	}
	for _, name := range []string{out.NickName, out.Nickname, out.NickNameInfo.NickName} {
		if label := strings.TrimSpace(name); label != "" {
			return label, nil
		}
	}
	return "", nil
}
func wxTokenQuery(token string, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	q.Set("access_token", token)
	return q.Encode()
}
func (c wechatDraftClient) upload(ctx context.Context, token string, image service.WechatDraftImage, cover bool) (string, error) {
	var data bytes.Buffer
	form := multipart.NewWriter(&data)
	part, err := form.CreateFormFile("media", image.Name)
	if err != nil {
		return "", err
	}
	if _, err = part.Write(image.Data); err != nil {
		return "", err
	}
	if err = form.Close(); err != nil {
		return "", err
	}
	path, q := "/cgi-bin/media/uploadimg", url.Values{}
	if cover {
		path = "/cgi-bin/material/add_material"
		q.Set("type", "image")
	}
	out, err := c.request(ctx, path, wxTokenQuery(token, q), form.FormDataContentType(), &data)
	if err != nil {
		return "", err
	}
	if cover && out.MediaID != "" {
		return out.MediaID, nil
	}
	if !cover {
		asset, parseErr := url.Parse(out.URL)
		if parseErr == nil && (asset.Scheme == "https" || asset.Scheme == "http") && asset.User == nil &&
			(asset.Host == "mmbiz.qpic.cn" || asset.Host == "mmbiz.qlogo.cn") {
			asset.Scheme = "https"
			return asset.String(), nil
		}
	}
	return "", mcpProtocolError()
}
func (p *MCPProber) CreateWechatDraft(ctx context.Context, plugin service.RuntimePlugin, in service.WechatDraftInput, images []service.WechatDraftImage) (service.WechatDraftResult, error) {
	var result service.WechatDraftResult
	if !service.IsWechatDraftPlugin(plugin.PluginID) || plugin.Endpoint != service.WechatDraftEndpoint || len(images) == 0 {
		return result, mcpProtocolError()
	}
	if err := p.checkWechatSetup(ctx); err != nil {
		return result, err
	}
	client := p.client()
	defer client.CloseIdleConnections()
	c := wechatDraftClient{client}
	token, err := c.token(ctx, plugin.Headers[service.WechatDraftHeader])
	if err != nil {
		return result, err
	}
	return c.draft(ctx, token, in, images)
}
func (c wechatDraftClient) draft(ctx context.Context, token string, in service.WechatDraftInput, images []service.WechatDraftImage) (service.WechatDraftResult, error) {
	var result service.WechatDraftResult
	cover, err := c.upload(ctx, token, images[0], true)
	if err != nil {
		return result, err
	}
	body := "<p>" + strings.ReplaceAll(html.EscapeString(in.Body), "\n", "</p><p>") + "</p>"
	for _, image := range images[1:] {
		src, err := c.upload(ctx, token, image, false)
		if err != nil {
			return result, err
		}
		body += `<p><img src="` + html.EscapeString(src) + `"></p>`
	}
	if len([]rune(body)) > 20000 {
		return result, service.Fail("wechat_content_too_long", 422, "正文排版后超过公众号长度限制，请缩短正文")
	}
	data, err := json.Marshal(map[string]any{"articles": []map[string]string{{"article_type": "news", "title": in.Title, "content": body, "thumb_media_id": cover}}})
	if err != nil {
		return result, err
	}
	out, err := c.request(ctx, "/cgi-bin/draft/add", wxTokenQuery(token, nil), "application/json", bytes.NewReader(data))
	if err != nil {
		return result, err
	}
	if out.MediaID == "" {
		return result, service.Fail("wechat_outcome_unknown", 502, "微信没有返回草稿 ID，请先核对草稿箱，不要重试")
	}
	return service.WechatDraftResult{Status: "draft_created", MediaID: out.MediaID}, nil
}
