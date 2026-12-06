package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type WechatAccount struct {
	ID         string `json:"id"`
	AppID      string `json:"app_id"`
	Name       string `json:"name"`
	VersionID  string `json:"-"`
	Credential []byte `json:"-"`
}

type WechatAccountInput struct {
	AppID     string `json:"app_id"`
	AppSecret string `json:"app_secret"`
}

type wechatAccountTx interface {
	ListWechatAccounts(context.Context, string) ([]WechatAccount, error)
	WechatAccount(context.Context, string, string) (WechatAccount, error)
	SaveWechatAccount(context.Context, string, WechatAccount) error
	RenameWechatAccount(context.Context, string, string, string) (WechatAccount, error)
}

var wechatBindingAppID = regexp.MustCompile(`^wx[0-9a-f]{16}$`)
var wechatBindingSecret = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

func (s *PluginService) withWechatEmployee(ctx context.Context, w, employee, actor string, fn func(PluginTx, wechatAccountTx) error) error {
	if !ValidWorkspaceSubject(employee) {
		return Fail("wechat_employee_required", 400, "请选择员工")
	}
	return s.Store.WithWorkspace(ctx, w, func(t PluginTx) error {
		if err := AuthorizeEmployee(ctx, t, actor, employee); err != nil {
			return err
		}
		if err := t.AgentExists(ctx, employee); err != nil {
			return err
		}
		store, ok := t.(wechatAccountTx)
		if !ok {
			return Fail("wechat_accounts_unavailable", 503, "公众号账号暂不可用")
		}
		return fn(t, store)
	})
}

func (s *PluginService) ListWechatAccounts(ctx context.Context, w, employee, actor string) ([]WechatAccount, error) {
	var out []WechatAccount
	err := s.withWechatEmployee(ctx, w, employee, actor, func(_ PluginTx, t wechatAccountTx) error {
		var err error
		out, err = t.ListWechatAccounts(ctx, employee)
		return err
	})
	return out, err
}

func (s *PluginService) CreateWechatAccount(ctx context.Context, w, employee, actor string, in WechatAccountInput) (WechatAccount, error) {
	in.AppID = strings.ToLower(strings.TrimSpace(in.AppID))
	if !wechatBindingAppID.MatchString(in.AppID) || !wechatBindingSecret.MatchString(in.AppSecret) {
		return WechatAccount{}, Fail("invalid_wechat_account", 400, "请填写有效的公众号 AppID 和 AppSecret")
	}
	plugin := CatalogID("plugin", WechatDraftKey)
	var p Plugin
	err := s.withWechatEmployee(ctx, w, employee, actor, func(t PluginTx, _ wechatAccountTx) error {
		var err error
		p, err = t.Get(ctx, plugin)
		if err == nil && !p.Enabled {
			return Fail("plugin_unavailable", 409, "公众号插件已停用")
		}
		return err
	})
	if err != nil {
		return WechatAccount{}, err
	}
	raw, err := json.Marshal(map[string]string{"app_id": in.AppID, "app_secret": in.AppSecret})
	if err != nil {
		return WechatAccount{}, err
	}
	name, err := s.verifyWechatName(ctx, p, string(raw), in.AppID)
	if err != nil {
		return WechatAccount{}, err
	}
	out := WechatAccount{ID: NewID(), AppID: in.AppID, Name: name, VersionID: p.VersionID}
	out.Credential, err = s.encryptAccount(w, PluginAccount{ID: out.ID, PluginID: plugin}, string(raw))
	if err != nil {
		return WechatAccount{}, err
	}
	err = s.withWechatEmployee(ctx, w, employee, actor, func(t PluginTx, store wechatAccountTx) error {
		current, e := t.Get(ctx, plugin)
		if e != nil {
			return e
		}
		if !current.Enabled || current.VersionID != p.VersionID {
			return Fail("plugin_version_conflict", 409, "公众号插件已变更，请重试")
		}
		return store.SaveWechatAccount(ctx, employee, out)
	})
	return out, err
}

func (s *PluginService) verifyWechatName(ctx context.Context, p Plugin, credential, fallback string) (string, error) {
	if verifier, ok := s.Probe.(interface {
		VerifyWechatAccount(context.Context, string) (string, error)
	}); ok {
		nickname, err := verifier.VerifyWechatAccount(ctx, credential)
		if err != nil {
			return "", err
		}
		if label := safeWechatName(nickname); label != "" {
			return label, nil
		}
		return fallback, nil
	}
	_, err := s.probeAccount(ctx, p, credential)
	return fallback, err
}

func (s *PluginService) RenameWechatAccount(ctx context.Context, w, employee, actor, id, name string) (WechatAccount, error) {
	name = strings.TrimSpace(name)
	if !ValidWorkspaceSubject(id) || name == "" || utf8.RuneCountInString(name) > 100 || safeWechatName(name) != name {
		return WechatAccount{}, Fail("invalid_wechat_account", 400, "公众号名称须为 1–100 字")
	}
	var out WechatAccount
	err := s.withWechatEmployee(ctx, w, employee, actor, func(_ PluginTx, t wechatAccountTx) error {
		var e error
		out, e = t.RenameWechatAccount(ctx, employee, id, name)
		return e
	})
	return out, err
}

func (s *PluginService) runtimeWechatAccount(ctx context.Context, w, actor, employee, id string) (RuntimePlugin, error) {
	var out RuntimePlugin
	plugin := CatalogID("plugin", WechatDraftKey)
	err := s.Store.WithWorkspace(ctx, w, func(t PluginTx) error {
		if e := authorizeRuntime(ctx, t, actor, employee, func() error { return pluginAuthorize(ctx, t, actor, false) }); e != nil {
			return e
		}
		store, ok := t.(wechatAccountTx)
		if !ok {
			return Fail("plugin_unavailable", 403, "公众号账号不可用")
		}
		p, e := t.Get(ctx, plugin)
		if e != nil {
			return e
		}
		if !p.Enabled {
			return Fail("plugin_unavailable", 403, "公众号插件已停用")
		}
		a, e := store.WechatAccount(ctx, employee, id)
		if e != nil {
			return e
		}
		p, e = t.GetVersion(ctx, plugin, a.VersionID)
		if e != nil {
			return e
		}
		if p.Endpoint != WechatDraftEndpoint || p.AuthType != "api_key" || p.HeaderName != WechatDraftHeader {
			return Fail("plugin_unavailable", 403, "公众号插件定义无效")
		}
		secret, e := s.accountSecret(w, PluginAccount{ID: id, PluginID: plugin, Credential: a.Credential}, nil)
		if e != nil {
			return e
		}
		tools, e := WechatDraftTools()
		if e != nil {
			return e
		}
		for i := range tools {
			tools[i].Description += fmt.Sprintf(" 此工具固定使用对应 AppID %s 的公众号（账号显示名 %q）。", a.AppID, a.Name)
		}
		out = RuntimePlugin{PluginID: plugin, VersionID: a.VersionID, AccountID: a.ID, AccountVersion: 1, Source: "agent", Endpoint: p.Endpoint, Headers: map[string]string{WechatDraftHeader: secret}, Tools: tools}
		return nil
	})
	return out, err
}

func validateWechatBindings(p CapabilityPackage) error {
	if len(p.WechatBindingIDs) == 0 {
		return nil
	}
	if len(p.WechatBindingIDs) > 10 {
		return Fail("wechat_binding_invalid", 400, "一个能力包最多绑定 10 个公众号")
	}
	if p.AgentID == "" || p.AssistantToolSet != "" {
		return Fail("wechat_binding_invalid", 400, "此能力包不能绑定公众号")
	}
	for _, plugin := range p.Plugins {
		if IsWechatDraftPlugin(plugin.PluginID) {
			return Fail("wechat_binding_invalid", 400, "请先移除旧版公众号连接，再选择新账号")
		}
	}
	used := map[string]bool{}
	for _, id := range p.WechatBindingIDs {
		if !ValidWorkspaceSubject(id) {
			return Fail("wechat_binding_invalid", 400, "公众号账号标识无效")
		}
		if used[strings.ToLower(id)] {
			return Fail("wechat_binding_duplicate", 400, "同一能力包不能重复绑定同一个公众号")
		}
		used[strings.ToLower(id)] = true
	}
	return nil
}

func (s *RuntimeService) addRuntimeWechat(ctx context.Context, w, actor, employee string, packs []CapabilityPackage, out RuntimeResources) (RuntimeResources, error) {
	seen := map[string]bool{}
	for _, p := range out.Plugins {
		seen[p.AccountID] = true
	}
	for _, p := range packs {
		for _, id := range p.WechatBindingIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			binding, err := s.Plugins.runtimeWechatAccount(ctx, w, actor, employee, id)
			if err != nil {
				if !runtimeUnavailable(err) {
					return out, err
				}
				continue
			}
			out.Plugins = append(out.Plugins, binding)
		}
	}
	return out, nil
}

func safeWechatName(raw string) string {
	runes := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, raw)))
	if len(runes) > 100 {
		runes = runes[:100]
	}
	return string(runes)
}
